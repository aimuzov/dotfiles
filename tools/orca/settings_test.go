package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func queryDB(t *testing.T, db, sql string) string {
	t.Helper()
	out, err := exec.Command("/usr/bin/sqlite3", "-batch", "-bail", "-init", "/dev/null", db, sql).CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFixture(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func testProfile(t *testing.T) (root, db string) {
	t.Helper()
	root = t.TempDir()
	db = filepath.Join(root, "profiles", "local-default", "profile-state.db")
	writeFixture(t, filepath.Join(root, "orca-profile-index.json"),
		`{"schemaVersion":1,"activeProfileId":"local-default","profiles":[{"id":"local-default","kind":"local","extra":{"kind":"another"}}],"extra":[{"id":1}]}`)
	writeFixture(t, db+".authority", "sqlite\n")
	if err := os.MkdirAll(filepath.Join(root, ".profile-state-access", "participants"), 0700); err != nil {
		t.Fatal(err)
	}

	// Orca v1.4.306, schema v3. Another domain advanced the global revision after settings.
	const settings = `{"theme":"system","codexTerminalServerIsolation":true,"other":{"keep":"🌊"}}`
	const ui = `{"sidebarWidth":252}`
	queryDB(t, db, fmt.Sprintf(`
		PRAGMA user_version=3;
		CREATE TABLE profile_state_meta (key TEXT PRIMARY KEY NOT NULL, value TEXT NOT NULL);
		CREATE TABLE profile_state_documents (
			domain TEXT PRIMARY KEY NOT NULL, payload TEXT NOT NULL, domain_version INTEGER NOT NULL,
			revision INTEGER NOT NULL, updated_at INTEGER NOT NULL, content_hash TEXT NOT NULL);
		CREATE TABLE profile_state_automation_runs_meta (
			domain TEXT PRIMARY KEY NOT NULL, presence TEXT NOT NULL, domain_version INTEGER NOT NULL,
			revision INTEGER NOT NULL, updated_at INTEGER NOT NULL, content_hash TEXT NOT NULL);
		CREATE TABLE profile_state_automation_runs (
			run_id TEXT PRIMARY KEY NOT NULL, ordinal INTEGER NOT NULL, payload TEXT NOT NULL,
			content_hash TEXT NOT NULL, revision INTEGER NOT NULL, updated_at INTEGER NOT NULL);
		INSERT INTO profile_state_meta VALUES ('profile_id','local-default'), ('revision','8');
		INSERT INTO profile_state_documents VALUES
			('settings','%s',1,6,100,'%x'), ('ui','%s',1,8,200,'%x');
		INSERT INTO profile_state_automation_runs_meta VALUES ('automationRuns','absent',1,1,100,'');
	`, settings, sha256.Sum256([]byte(settings)), ui, sha256.Sum256([]byte(ui))))
	return root, db
}

func testBackups(t *testing.T, root string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "chezmoi-backups", "*.db"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestApply(t *testing.T) {
	root, db := testProfile(t)
	want := map[string]any{"theme": "dark", "codexTerminalServerIsolation": false}
	const other = "SELECT * FROM profile_state_documents WHERE domain = 'ui'"
	before, ui := queryDB(t, db, ".dump"), queryDB(t, db, other)
	if err := apply(root, want); err != nil {
		t.Fatal(err)
	}
	const state = `SELECT json_extract(payload,'$.theme'), json_type(payload,'$.codexTerminalServerIsolation'),
		json_extract(payload,'$.other.keep'), revision, (SELECT value FROM profile_state_meta WHERE key='revision')
		FROM profile_state_documents WHERE domain='settings'`
	if got := queryDB(t, db, state); got != "dark|false|🌊|9|9" {
		t.Fatalf("settings and revisions: %s", got)
	}
	const row = " FROM profile_state_documents WHERE domain='settings'"
	hash := sha256.Sum256([]byte(queryDB(t, db, "SELECT payload"+row)))
	if queryDB(t, db, "SELECT content_hash"+row) != fmt.Sprintf("%x", hash) {
		t.Fatal("settings hash does not match stored payload")
	}
	if queryDB(t, db, other) != ui {
		t.Fatal("unrelated domain changed")
	}
	after := queryDB(t, db, ".dump")
	if err := apply(root, want); err != nil {
		t.Fatal(err)
	}
	if queryDB(t, db, ".dump") != after {
		t.Fatal("second apply changed profile")
	}
	if backups := testBackups(t, root); len(backups) != 1 || queryDB(t, backups[0], ".dump") != before {
		t.Fatalf("expected one backup of original profile, got %v", backups)
	}
}

func TestApplyGuards(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"wrong hash", "UPDATE profile_state_documents SET content_hash=lower(hex(zeroblob(32))) WHERE domain='settings'"},
		{"newer schema", "PRAGMA user_version=4"},
		{"busy", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, db := testProfile(t)
			if tc.sql != "" {
				queryDB(t, db, tc.sql)
			} else {
				const token = "00000000-0000-4000-8000-000000000001"
				owner := filepath.Join(root, ".profile-state-access", "participants", token, token+".owner")
				writeFixture(t, owner, fmt.Sprintf(
					`{"pid":%d,"token":"%s","host":"test-mac","platform":"darwin","pidNamespace":null}`, os.Getpid(), token))
			}
			before := queryDB(t, db, ".dump")
			if err := apply(root, map[string]any{"theme": "dark"}); tc.sql != "" && err == nil {
				t.Error("unsafe profile was accepted")
			}
			if queryDB(t, db, ".dump") != before || len(testBackups(t, root)) > 0 {
				t.Fatal("profile written or backed up despite failed precondition")
			}
		})
	}
}

func TestApplyBeforeFirstLaunch(t *testing.T) {
	root := t.TempDir()
	if err := apply(root, map[string]any{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "orca-profile-index.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected profile index: %v", err)
	}
}

func TestCloudLinkedProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())
	const settings = `{"theme":"dark"}`
	writeFixture(t, config, settings)
	root := filepath.Join(home, "Library/Application Support/Orca")
	writeFixture(t, filepath.Join(root, "orca-profile-index.json"),
		`{"schemaVersion":1,"activeProfileId":"cloud-1","profiles":[{"id":"other","kind":"local"},{"id":"cloud-1","kind":"cloud-linked","cloud":{}}],"extra":true}`)
	writeFixture(t, filepath.Join(root, "profiles/cloud-1"), "not a directory")
	if err := settingsCommand(false); err != nil {
		t.Fatal(err)
	}
	if err := settingsCommand(true); err == nil {
		t.Fatal("export accepted a broken profile directory")
	}
	if data, err := os.ReadFile(config); err != nil || string(data) != settings {
		t.Fatal("export changed the source settings")
	}
	for _, name := range []string{".profile-state-access", "chezmoi-backups"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected %s: %v", name, err)
		}
	}
}

func TestInvalidProfileIndex(t *testing.T) {
	const local = `{"id":"active","kind":"local"}`
	const cloud = `{"id":"active","kind":"cloud-linked"}`
	for _, tc := range []struct{ name, index string }{
		{"broken JSON", `{`},
		{"trailing object", `{"schemaVersion":1,"activeProfileId":"active","profiles":[` + cloud + `]}{}`},
		{"version", `{"schemaVersion":2,"activeProfileId":"active","profiles":[` + cloud + `]}`},
		{"unsafe ID", `{"schemaVersion":1,"activeProfileId":"../x","profiles":[{"id":"../x","kind":"cloud-linked"}]}`},
		{"empty ID", `{"schemaVersion":1,"profiles":[{"kind":"cloud-linked"}]}`},
		{"no match", `{"schemaVersion":1,"activeProfileId":"other","profiles":[` + cloud + `]}`},
		{"unknown kind", `{"schemaVersion":1,"activeProfileId":"active","profiles":[{"id":"active","kind":"future"}]}`},
		{"duplicate local", `{"schemaVersion":1,"activeProfileId":"active","profiles":[` + local + "," + local + `]}`},
		{"duplicate cloud", `{"schemaVersion":1,"activeProfileId":"active","profiles":[` + cloud + "," + cloud + `]}`},
		{"conflicting kinds", `{"schemaVersion":1,"activeProfileId":"active","profiles":[` + cloud + "," + local + `]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, filepath.Join(root, "orca-profile-index.json"), tc.index)
			if err := apply(root, map[string]any{"theme": "dark"}); err == nil {
				t.Fatal("accepted invalid index")
			}
			if _, err := profileDB(root, true); err == nil {
				t.Fatal("export accepted invalid index")
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
				t.Fatal("invalid index caused filesystem changes")
			}
		})
	}
}

func profileSnapshot(t *testing.T, root string) map[string][sha256.Size]byte {
	t.Helper()
	files := make(map[string][sha256.Size]byte)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path] = [sha256.Size]byte{}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = sha256.Sum256(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestAmbiguousProfileKeys(t *testing.T) {
	const entry = `{"id":"local-default","kind":"local"}`
	const index = `{"schemaVersion":1,"activeProfileId":"local-default","profiles":[` + entry + `]}`
	for _, field := range []struct{ key, value, other string }{
		{"schemaVersion", "1", "2"},
		{"activeProfileId", `"local-default"`, `"other"`},
		{"profiles", "[" + entry + "]", "[]"},
		{"id", `"local-default"`, `"other"`},
		{"kind", `"local"`, `"cloud-linked"`},
	} {
		key := fmt.Sprintf("%q:", field.key)
		alias := fmt.Sprintf("%q:", strings.ToUpper(field.key[:1])+field.key[1:])
		original := key + field.value
		for name, replacement := range map[string]string{
			"alias":             alias + field.value,
			"alias first":       alias + field.other + "," + original,
			"alias last":        key + field.other + "," + alias + field.value,
			"reverse conflict":  original + "," + alias + field.other,
			"duplicate":         original + "," + original,
			"conflict":          key + field.other + "," + original,
			"conflict reversed": original + "," + key + field.other,
		} {
			t.Run(field.key+"/"+name, func(t *testing.T) {
				root, _ := testProfile(t)
				writeFixture(t, filepath.Join(root, "orca-profile-index.json"), strings.Replace(index, original, replacement, 1))
				before := profileSnapshot(t, root)
				if err := apply(root, map[string]any{"theme": "dark"}); err == nil {
					t.Error("accepted ambiguous profile index")
				}
				if _, err := profileDB(root, true); err == nil {
					t.Error("export accepted ambiguous profile index")
				}
				if !maps.Equal(before, profileSnapshot(t, root)) {
					t.Error("profile tree changed")
				}
			})
		}
	}
}

func TestExportReadsCommittedWAL(t *testing.T) {
	root, db := testProfile(t)
	writeFixture(t, filepath.Join(root, "orca-profile-index.json"),
		`{"schemaVersion":1,"activeProfileId":"local-default","profiles":[{"id":"local-default","kind":"cloud-linked"}]}`)
	queryDB(t, db, "PRAGMA journal_mode=WAL")
	cmd := exec.Command("/usr/bin/sqlite3", "-batch", "-bail", "-init", "/dev/null", db)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	const payload = `{"theme":"light"}`
	fmt.Fprintf(in, "UPDATE profile_state_documents SET payload='%s',content_hash='%s' WHERE domain='settings';\n.print ready\n", payload, digest(payload))
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatal("WAL writer failed")
	}
	before := profileSnapshot(t, root)
	p, err := readProfile(root, map[string]any{"theme": "dark"}, true)
	if err != nil || p.current["theme"] != "light" {
		t.Fatalf("missing committed WAL change: %v", err)
	}
	if !maps.Equal(before, profileSnapshot(t, root)) {
		t.Fatal("export changed database or sidecars")
	}
}

func TestExport(t *testing.T) {
	for _, kind := range []string{"local", "cloud-linked"} {
		t.Run(kind, func(t *testing.T) { testExport(t, kind) })
	}
}

func testExport(t *testing.T, kind string) {
	root, db := testProfile(t)
	writeFixture(t, filepath.Join(root, "orca-profile-index.json"), fmt.Sprintf(`{"schemaVersion":1,"activeProfileId":"local-default","profiles":[{"id":"other","kind":"local"},{"id":"local-default","kind":"%s"}]}`, kind))
	queryDB(t, db, "PRAGMA journal_mode=WAL")
	before := profileSnapshot(t, root)
	defer func() {
		if !maps.Equal(before, profileSnapshot(t, root)) {
			t.Error("export changed the profile tree")
		}
	}()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join(home, "Library/Application Support"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(home, "Library/Application Support/Orca")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, config, `{"theme":"dark"}`)
	if err := settingsCommand(true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config)
	var exported map[string]any
	if err != nil || json.Unmarshal(data, &exported) != nil || len(exported) != 1 || exported["theme"] != "system" {
		t.Fatal("export must contain only the requested keys")
	}
	const keyPath = "home/dot_orca/keybindings.json"
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatal("unexpected empty shortcuts file")
	}
	const keys = `{"version":1,"platforms":{"darwin":{"myShortcut":"Cmd+K"},"linux":{"foo":"F2"}},"extra":"private"}`
	writeFixture(t, filepath.Join(home, ".orca/keybindings.json"), keys)
	orca := filepath.Join(home, ".orca")
	for _, path := range []string{"bots/test/bot.json", "bots/test/MEMORY.md", "agent-hooks/test.sh", "claude-theme-sync.json"} {
		writeFixture(t, filepath.Join(orca, path), "private")
	}
	original := profileSnapshot(t, orca)
	if err := settingsCommand(true); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(original, profileSnapshot(t, orca)) {
		t.Fatal("export modified ~/.orca")
	}
	files := profileSnapshot(t, "home")
	delete(files, "home")
	delete(files, filepath.Dir(keyPath))
	delete(files, keyPath)
	if len(files) != 0 {
		t.Fatal("expected only shortcut overrides under home")
	}
	data, err = os.ReadFile(keyPath)
	if err != nil || !strings.Contains(string(data), "Cmd+K") || strings.Contains(string(data), "private") || strings.Contains(string(data), "linux") {
		t.Fatal("expected native shortcut overrides")
	}
	writeFixture(t, filepath.Join(home, ".orca/keybindings.json"), `{"version":1,"keybindings":{"foo":{"not":"a shortcut"}}}`)
	if err := settingsCommand(true); err == nil {
		t.Fatal("export must reject nested objects")
	}
	writeFixture(t, config, `{"workspaceDir":"private"}`)
	if err := settingsCommand(true); err == nil || !strings.Contains(err.Error(), "unsupported setting") {
		t.Fatal("export bypassed allowlist")
	}
}

func TestDeclineUnsafeSettings(t *testing.T) {
	root, db := testProfile(t)
	before := queryDB(t, db, ".dump")
	for _, invalid := range []map[string]any{
		{"theme": false}, {"theme": nil}, {"other": "anything"}, {"workspaceDir": "path"},
	} {
		if err := apply(root, invalid); err == nil {
			t.Fatalf("accepted %v", invalid)
		}
	}
	if queryDB(t, db, ".dump") != before || len(testBackups(t, root)) > 0 {
		t.Fatal("invalid input should not touch the database")
	}
}

func TestStaleRevisionRollsBack(t *testing.T) {
	root, db := testProfile(t)
	p, err := readProfile(root, map[string]any{"theme": "dark"}, false)
	if err != nil {
		t.Fatal(err)
	}
	queryDB(t, db, "UPDATE profile_state_meta SET value='10' WHERE key='revision'")
	before := queryDB(t, db, ".dump")
	if err := p.write(root); err == nil || queryDB(t, db, ".dump") != before {
		t.Fatal("a concurrent change must roll back the entire update")
	}
}
