package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func botFixture(t *testing.T, home string, folders ...string) string {
	t.Helper()
	root, db := testProfile(t)
	target := filepath.Join(home, "Library/Application Support/Orca")
	mustOK(t, os.MkdirAll(filepath.Dir(target), 0700))
	mustOK(t, os.Rename(root, target))
	db = filepath.Join(target, "profiles/local-default/profile-state.db")
	var entries []map[string]string
	for _, folder := range folders {
		b := map[string]string{"id": "id-" + folder, "folder": folder, "hostId": "local", "name": "Demo", "agent": "codex", "avatar": "demo", "projectId": "project", "projectSecretGrants": "off-limits", "chatSessionId": "off-limits"}
		entries = append(entries, b)
		raw, err := json.Marshal(b)
		mustOK(t, err)
		writeFixture(t, filepath.Join(home, ".orca/bots", folder, "bot.json"), string(raw))
	}
	entries = append(entries, map[string]string{"hostId": "remote", "folder": "elsewhere"})
	raw, err := json.Marshal(entries)
	mustOK(t, err)
	repos, err := json.Marshal([]map[string]string{{"id": "repo", "path": filepath.Join(home, "Projects/demo"), "upstream": "off-limits"}})
	mustOK(t, err)
	for key, value := range map[string]string{"bots": string(raw), "projects": `[{"id":"project","displayName":"Example","sourceRepoIds":["repo"]}]`, "repos": string(repos)} {
		queryDB(t, db, fmt.Sprintf("INSERT INTO profile_state_documents VALUES('%s',CAST(X'%x' AS TEXT),1,1,1,'%s')", key, value, digest(value)))
	}
	return db
}

func TestDiscovery(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	mustOK(t, err)
	db := botFixture(t, home, "future-bot")
	live := filepath.Join(home, ".orca/bots")
	writeFixture(t, filepath.Join(live, "orphan/SOUL.md"), "unregistered")
	writeFixture(t, filepath.Join(live, "future-bot/SOUL.md"), "local")
	bots, err := discover(home)
	mustOK(t, err)
	data := bots["future-bot"]
	if len(bots) != 1 || bytes.Contains(data, []byte("off-limits")) || bytes.Contains(data, []byte(home)) || !bytes.Contains(data, []byte("Projects/demo")) {
		t.Fatal("unexpected portable settings")
	}
	files, err := inventory(live, false, bots)
	mustOK(t, err)
	if len(files) != 1 || files["future-bot/SOUL.md"] == "" {
		t.Fatal("unregistered data included")
	}
	path := filepath.Join(live, "future-bot/bot.json")
	mustOK(t, os.Rename(path, path+".saved"))
	mustOK(t, os.Symlink(path+".saved", path))
	if _, err := discover(home); err == nil {
		t.Fatal("followed link")
	}
	mustOK(t, os.Remove(path))
	writeFixture(t, path, `{"id":"wrong"}`)
	if _, err := discover(home); err == nil {
		t.Fatal("identity mismatch")
	}
	mustOK(t, os.Rename(path+".saved", path))
	queryDB(t, db, "DELETE FROM profile_state_documents WHERE domain='repos'")
	if _, err := discover(home); err == nil {
		t.Fatal("lost project association")
	}
}

func TestRestoreEncryptedMemory(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	mustOK(t, err)
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Chdir(home)
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(key, "")
		mustOK(t, os.Unsetenv(key))
	}
	mustOK(t, exec.Command("git", "init", "-q").Run())
	key := identityPath(home)
	mustOK(t, os.MkdirAll(filepath.Dir(key), 0700))
	mustOK(t, exec.Command("age-keygen", "-o", key).Run())
	botFixture(t, home, "future-bot")
	const rel = "future-bot/MEMORY.md"
	live := filepath.Join(home, ".orca/bots", rel)
	writeFixture(t, live, "fixture memory")
	mustOK(t, run(options{action: "sync"}))
	restore := options{action: "restore", create: rel}
	writeFixture(t, live, "local edit")
	if run(restore) == nil || string(readTest(t, live)) != "local edit" {
		t.Fatal("overwrote live memory")
	}
	mustOK(t, os.Remove(live))
	mustOK(t, run(restore))
	if !matches(live, []byte("fixture memory"), 0600) {
		t.Fatal("memory restore failed")
	}
	mustOK(t, os.Remove(filepath.Join(source, "future-bot/encrypted_private_MEMORY.md.age")))
	if run(options{action: "sync"}) == nil {
		t.Fatal("ignored missing backup")
	}
}
