// Transfer selected settings between chezmoi and the active Orca desktop profile.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

const config = "tools/orca/settings.json"

// Only scalar preferences can leave the profile. Never export the settings document.
const portable = `
	agentDefaultSurface agentPermissionDefault appFontFamily
	codexSharedServerWarning codexTerminalServerIsolation compactWorktreeCards
	editorAutoSave editorEndOfLine editorFontFamily editorFormatOnSave
	editorInsertFinalNewline editorMinimapEnabled editorWordWrap
	nativeChatInlineVisuals nativeChatQueueFollowUps nativeChatScrollToLatestOnSend nativeChatTurnDiffSummary
	terminalCursorBlink terminalCursorStyle terminalFontFamily terminalFontSize
	terminalFontWeight terminalFontWeightBold terminalLigatures terminalLineHeight
	terminalScrollbackRows terminalThemeDark terminalThemeLight terminalUseSeparateLightTheme
	theme uiLanguage
`

func settingsCommand(export bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	root := filepath.Join(home, "Library/Application Support/Orca")
	data, err := os.ReadFile(config)
	if err != nil {
		return err
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return err
	}
	if !export {
		return apply(root, settings)
	}
	state, err := readProfile(root, settings, true)
	if err != nil {
		return err
	}
	data, err = json.MarshalIndent(state.current, "", "  ")
	if err != nil {
		return err
	}
	if err := exportKeybindings(home); err != nil {
		return err
	}
	return writeSource(config, append(data, '\n'))
}

func writeSource(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".orca-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Orca migrates old shortcuts on first launch only if no override file exists.
func exportKeybindings(home string) error {
	data, err := os.ReadFile(filepath.Join(home, ".orca/keybindings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	type bindings map[string]any
	var keys struct {
		Version     int      `json:"version"`
		Keybindings bindings `json:"keybindings,omitempty"`
		Platforms   struct {
			Darwin bindings `json:"darwin"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(data, &keys); err != nil || keys.Version != 1 {
		return errors.New("unsupported ~/.orca/keybindings.json")
	}
	for _, section := range []bindings{keys.Keybindings, keys.Platforms.Darwin} {
		for _, shortcut := range section {
			switch value := shortcut.(type) {
			case nil, string:
			case bool:
				if value {
					return errors.New("invalid shortcut")
				}
			case []any:
				for _, item := range value {
					if _, ok := item.(string); !ok {
						return errors.New("invalid shortcut list")
					}
				}
			default:
				return errors.New("unsupported shortcut value")
			}
		}
	}
	const path = "home/dot_orca/keybindings.json"
	if len(keys.Keybindings) == 0 && len(keys.Platforms.Darwin) == 0 {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	if keys.Platforms.Darwin == nil {
		keys.Platforms.Darwin = bindings{}
	}
	data, err = json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return writeSource(path, append(data, '\n'))
}

var uninitialized = errors.New("open Orca once, quit it, then run chezmoi apply again")
var cloudLinked = errors.New("cannot apply settings to a cloud-linked Orca profile")
var profileID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

func decodeIndexObject(data []byte, fields map[string]any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return errors.New("expected Orca index object")
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return errors.New("invalid Orca index key")
		}
		var ignored json.RawMessage
		var target any = &ignored
		for name, field := range fields {
			if strings.EqualFold(name, key) {
				if key != name || field == nil {
					return errors.New("ambiguous Orca index key")
				}
				target = field
				fields[name] = nil
				break
			}
		}
		if err := decoder.Decode(target); err != nil {
			return err
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return errors.New("invalid Orca index object")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("unexpected data after Orca index object")
	}
	for _, field := range fields {
		if field != nil {
			return errors.New("missing Orca index key")
		}
	}
	return nil
}

func profileDB(root string, export bool) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "orca-profile-index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", uninitialized
	}
	if err != nil {
		return "", err
	}
	var version int
	var id string
	var profiles []json.RawMessage
	if err := decodeIndexObject(data, map[string]any{
		"schemaVersion": &version, "activeProfileId": &id, "profiles": &profiles,
	}); err != nil {
		return "", err
	}
	if version != 1 || !profileID.MatchString(id) {
		return "", errors.New("expected Orca index version 1 and a valid active profile ID")
	}
	kinds := make(map[string]string, len(profiles))
	for _, entry := range profiles {
		var entryID, kind string
		if err := decodeIndexObject(entry, map[string]any{"id": &entryID, "kind": &kind}); err != nil {
			return "", err
		}
		if !profileID.MatchString(entryID) || (kind != "local" && kind != "cloud-linked") {
			return "", errors.New("invalid Orca profile ID or unsupported profile kind")
		}
		if _, exists := kinds[entryID]; exists {
			return "", errors.New("duplicate Orca profile ID")
		}
		kinds[entryID] = kind
	}
	switch kinds[id] {
	case "":
		return "", errors.New("active Orca profile missing from index")
	case "cloud-linked":
		if !export {
			return "", cloudLinked
		}
	}
	db := filepath.Join(root, "profiles", id, "profile-state.db")
	for _, path := range []string{filepath.Dir(db), db, db + ".authority"} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", uninitialized
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlink %s", path)
		}
	}
	marker, err := os.ReadFile(db + ".authority")
	if err != nil || strings.TrimSpace(string(marker)) != "sqlite" {
		return "", errors.New("unexpected profile storage marker")
	}
	return db, nil
}

// Even mode=ro can create WAL sidecars. Keep SQLite away from the original
// during export, including committed WAL frames and rebuilding shared memory.
func copySnapshot(db, dest string) error {
	var before [2]os.FileInfo
	for i, suffix := range []string{"", "-wal"} {
		info, err := os.Lstat(db + suffix)
		if i == 1 && errors.Is(err, os.ErrNotExist) {
			// macOS SQLite may require an existing WAL for a read-only open.
			if err := os.WriteFile(dest+suffix, nil, 0600); err != nil {
				return err
			}
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("expected a regular Orca database or WAL file")
		}
		before[i] = info
		src, err := os.Open(db + suffix)
		if err != nil {
			return err
		}
		defer src.Close()
		dst, err := os.OpenFile(dest+suffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		closeErr := dst.Close()
		if err != nil || closeErr != nil {
			return errors.New("cannot copy Orca database for export")
		}
	}
	for i, suffix := range []string{"", "-wal"} {
		info, err := os.Lstat(db + suffix)
		old := before[i]
		if old == nil && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || old == nil || !os.SameFile(old, info) || old.Size() != info.Size() || !old.ModTime().Equal(info.ModTime()) {
			return errors.New("Orca database changed during export, retry")
		}
	}
	return nil
}

func sqlite(db, sql string, readOnly bool) ([]byte, error) {
	uri := url.URL{Scheme: "file", Path: db, RawQuery: "mode=rw"}
	if readOnly {
		dir, err := os.MkdirTemp("", "orca-export-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		uri.Path = filepath.Join(dir, "profile-state.db")
		uri.RawQuery = "mode=ro"
		if err := copySnapshot(db, uri.Path); err != nil {
			return nil, err
		}
	}
	args := []string{"-batch", "-bail", "-init", "/dev/null", "-json"}
	if readOnly {
		args = append(args, "-readonly")
	}
	cmd := exec.Command("/usr/bin/sqlite3", append(args, uri.String())...)
	cmd.Stdin = strings.NewReader("PRAGMA trusted_schema=OFF;\n" + sql)
	// Diagnostics may include fragments of the private settings document.
	return cmd.Output()
}

type profile struct {
	Schema, Version, Revision, Global int64
	ID, Payload, Hash, Merged         string
	db                                string
	current                           map[string]any
}

func digest(data string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
}

func readProfile(root string, settings map[string]any, export bool) (*profile, error) {
	db, err := profileDB(root, export)
	if err != nil {
		return nil, err
	}
	patch, err := json.Marshal(settings)
	if err != nil || len(settings) == 0 {
		return nil, errors.New("expected a non-empty settings object")
	}
	// Let SQLite replace individual values without re-encoding other numbers or keys.
	data, err := sqlite(db, fmt.Sprintf(`
PRAGMA query_only=ON;
SELECT (SELECT user_version FROM pragma_user_version) AS schema,
       (SELECT value FROM profile_state_meta WHERE key='profile_id') AS id,
       CAST((SELECT value FROM profile_state_meta WHERE key='revision') AS INTEGER) AS global,
       domain_version AS version, revision, content_hash AS hash, payload,
       json_patch(payload, CAST(X'%x' AS TEXT)) AS merged
FROM profile_state_documents WHERE domain='settings';`, patch), export)
	if err != nil {
		return nil, fmt.Errorf("cannot read profile schema or settings: %w", err)
	}
	if len(data) == 0 {
		return nil, uninitialized
	}
	var rows []profile
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) != 1 {
		return nil, errors.New("invalid settings row")
	}
	p := &rows[0]
	p.db = db
	if p.Schema != 3 || p.Version != 1 || p.ID != filepath.Base(filepath.Dir(db)) ||
		p.Revision < 1 || p.Revision > p.Global || p.Global >= 1<<53-1 || p.Hash != digest(p.Payload) {
		return nil, errors.New("incompatible or damaged profile, leaving it untouched")
	}
	// Missing optional flags on older profiles default to on. New profiles
	// explicitly seed nativeChatQueueFollowUps to false.
	saved := map[string]any{
		"nativeChatQueueFollowUps": true, "nativeChatInlineVisuals": true, "editorWordWrap": true,
		"codexSharedServerWarning": true, "codexTerminalServerIsolation": true,
	}
	if err := json.Unmarshal([]byte(p.Payload), &saved); err != nil {
		return nil, err
	}
	p.current = make(map[string]any, len(settings))
	allowed := strings.Fields(portable)
	for key, value := range settings {
		if !slices.Contains(allowed, key) {
			return nil, fmt.Errorf("unsupported setting %q", key)
		}
		switch value.(type) {
		case string, float64, bool:
		default:
			return nil, fmt.Errorf("expected a scalar for %q", key)
		}
		if reflect.TypeOf(value) != reflect.TypeOf(saved[key]) {
			return nil, fmt.Errorf("missing or incompatible setting %q", key)
		}
		p.current[key] = saved[key]
	}
	return p, nil
}

// Orca v1.4.306 publishes a non-empty maintenance directory before checking
// participants. New Orca processes check it after registering themselves.
func reserve(root string) (func(), error) {
	access := filepath.Join(root, ".profile-state-access")
	dir, err := os.MkdirTemp(access, "chezmoi-")
	if err != nil {
		return nil, err
	}
	host, err := os.Hostname()
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	var b [16]byte
	rand.Read(b[:])
	token := fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	entry := token + ".owner"
	owner, err := json.Marshal(map[string]any{
		"token": token, "pid": os.Getpid(), "host": host, "platform": "darwin", "pidNamespace": nil,
	})
	release := func() {
		os.Remove(filepath.Join(dir, entry))
		os.Remove(dir)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, entry), owner, 0600)
	}
	target := filepath.Join(access, "maintenance")
	if err == nil {
		err = os.Rename(dir, target)
	}
	if err != nil {
		release()
		return nil, err
	}
	dir = target
	return release, nil
}

func apply(root string, settings map[string]any) error {
	p, err := readProfile(root, settings, false)
	if errors.Is(err, cloudLinked) {
		fmt.Fprintln(os.Stderr, "Orca: skipping settings for unsupported cloud-linked profile")
		return nil
	}
	if errors.Is(err, uninitialized) {
		fmt.Fprintln(os.Stderr, "Orca:", err)
		return nil
	}
	if err != nil {
		return err
	}
	if reflect.DeepEqual(p.current, settings) {
		return nil
	}
	release, err := reserve(root)
	if err != nil {
		return err
	}
	defer release()
	participants := filepath.Join(root, ".profile-state-access/participants")
	active, err := os.ReadDir(participants)
	if err != nil {
		return err
	}
	if len(active) != 0 {
		fmt.Fprintf(os.Stderr, "Orca: settings pending. Quit Orca and orcad, then retry chezmoi apply. If already closed, check for stale owners in %s\n", participants)
		return nil
	}
	if db, err := profileDB(root, false); err != nil || db != p.db {
		return errors.New("profile changed during apply")
	}
	return p.write(root)
}

func (p *profile) write(root string) error {
	dir := filepath.Join(root, "chezmoi-backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("expected a private backup directory")
	}
	backup := filepath.Join(dir, p.ID+"-"+rand.Text()+".db")
	// VACUUM INTO includes committed WAL data. Abort the transaction if
	// either row has changed since the snapshot or no longer exists.
	sql := fmt.Sprintf(`
VACUUM INTO '%s';
BEGIN IMMEDIATE;
CREATE TEMP TABLE updated(n INTEGER CHECK(n=1));
UPDATE profile_state_documents
SET payload=CAST(X'%x' AS TEXT), content_hash='%s', revision=%d, updated_at=%d
WHERE domain='settings' AND domain_version=1 AND revision=%d AND content_hash='%s';
INSERT INTO updated VALUES(changes());
UPDATE profile_state_meta SET value='%d' WHERE key='revision' AND value='%d';
INSERT INTO updated VALUES(changes());
COMMIT;`, strings.ReplaceAll(backup, "'", "''"), p.Merged, digest(p.Merged),
		p.Global+1, time.Now().UnixMilli(), p.Revision, p.Hash, p.Global+1, p.Global)
	if _, err := sqlite(p.db, sql, false); err != nil {
		return fmt.Errorf("backup or transactional update failed: %w", err)
	}
	fmt.Fprintln(os.Stderr, "Orca: saved previous profile to", backup)
	return nil
}
