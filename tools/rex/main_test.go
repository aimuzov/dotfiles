package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestApply(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	name := fmt.Sprintf("test.dotfiles.rex.%d", time.Now().UnixNano())
	defaults := func(args ...string) []byte {
		t.Helper()
		out, err := exec.Command("/usr/bin/defaults", args...).CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Cleanup(func() { defaults("delete", name) })
	defaults("write", name, "Workspace.lastFocusedSession", "-string", "keep")
	defaults("write", name, "RexSync.servers", "-dict", "local", "keep")
	raw, err := os.ReadFile("testdata/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := apply(name, raw); err != nil {
			t.Fatal(err)
		}
		if len(backups(t)) != 1 {
			t.Fatal("expected a single backup after repeat apply")
		}
		got, err := read(name)
		if err != nil {
			t.Fatal(err)
		}
		back, err := json.MarshalIndent(got, "", "  ")
		if err != nil || !bytes.Equal(back, bytes.TrimSpace(raw)) {
			t.Fatalf("round trip %d failed: %v", i, err)
		}
		if !bytes.Contains(defaults("read", name, "Workspace.lastFocusedSession"), []byte("keep")) || !bytes.Contains(defaults("read", name, "RexSync.servers"), []byte("keep")) {
			t.Fatal("unmanaged settings changed")
		}
	}
}

func TestValidationBeforeWrites(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"Workspace.appearance":"dark","Workspace.sshAgentChoice":"other"}`,
		`{"Workspace.terminalStartupCommand":"private"}`, `{"Workspace.terminalFontPointSize":"15"}`,
		`{"Workspace.customThemes":null}`, `{"Workspace.customThemes":[{"secret":"private"}]}`,
		`{"Workspace.terminalCursorBlinkIntervalMilliseconds":0.5}`, `{"Workspace.terminalFontName":"/Users/private"}`,
	} {
		if err := apply("test.dotfiles.rex.invalid", []byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestPreserveLocalPreferences(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	name := fmt.Sprintf("test.dotfiles.rex.%d", time.Now().UnixNano())
	defer exec.Command("/usr/bin/defaults", "delete", name).Run()
	for k, v := range map[string][]string{
		"Workspace.customThemes":           {"-data", fmt.Sprintf("%x", []byte(`[{"name":"mine"}]`))},
		"Workspace.darkThemeID":            {"-string", "mine"},
		"Workspace.terminalStartupCommand": {"-string", "custom"},
	} {
		if err := exec.Command("/usr/bin/defaults", append([]string{"write", name, k}, v...)...).Run(); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := apply(name, raw); err != nil {
			t.Fatal(err)
		}
		if len(backups(t)) != 1 {
			t.Fatal("expected a single backup after repeat apply")
		}
		got, err := read(name)
		if err != nil {
			t.Fatal(err)
		}
		themes, _ := json.Marshal(got["Workspace.customThemes"])
		if string(themes) != `[{"name":"mine"}]` || got["Workspace.darkThemeID"] != "mine" || got["Workspace.terminalStartupCommand"] != "custom" {
			t.Fatal("overwrote local preferences")
		}
	}
}

func backups(t *testing.T) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), "Library/Application Support/com.superlogical.rex/chezmoi-backups/*.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range matches {
		for file, mode := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
			info, err := os.Stat(file)
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("unsafe backup %s", file)
			}
		}
	}
	return matches
}

func TestReadFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, input := range []string{"", "<plist/>", "<plist><dict><key>Workspace.appearance</key><false/></dict></plist>", "<plist><dict><key>Workspace.customThemes</key><data>!</data></dict></plist>"} {
		err := applyWith("fake", []byte(`{"Workspace.appearance":"dark"}`), func(args ...string) ([]byte, error) {
			if args[0] != "export" {
				t.Fatal("write after read failure")
			}
			if input == "" {
				return nil, errors.New("read failed")
			}
			return []byte(input), nil
		})
		if err == nil || len(backups(t)) != 0 {
			t.Fatal("invalid input accepted")
		}
	}
}

func TestRollback(t *testing.T) {
	for _, failRestore := range []bool{false, true} {
		t.Run(fmt.Sprintf("restoreFailure=%t", failRestore), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			name := fmt.Sprintf("test.dotfiles.rex.%d", time.Now().UnixNano())
			defer exec.Command("/usr/bin/defaults", "delete", name).Run()
			if _, err := defaults("write", name, "unmanaged", "-string", "keep"); err != nil {
				t.Fatal(err)
			}
			if _, err := defaults("write", name, "Workspace.appearance", "-string", "light"); err != nil {
				t.Fatal(err)
			}
			before, err := defaults("export", name, "-")
			if err != nil {
				t.Fatal(err)
			}
			writes := 0
			failed := errors.New("third write")
			restore := errors.New("restore")
			err = applyWith(name, []byte(`{"Workspace.appearance":"dark","Workspace.interfaceStyle":"new","Workspace.tabStyle":"next"}`), func(args ...string) ([]byte, error) {
				if args[0] == "write" {
					writes++
					if writes == 3 {
						return nil, failed
					}
				}
				if writes == 4 && failRestore {
					return nil, restore
				}
				return defaults(args...)
			})
			if !errors.Is(err, failed) || errors.Is(err, restore) != failRestore {
				t.Fatalf("wrong failure: %v", err)
			}
			paths := backups(t)
			if len(paths) != 1 {
				t.Fatal("expected one backup")
			}
			saved, err := os.ReadFile(paths[0])
			if err != nil || !bytes.Equal(before, saved) {
				t.Fatal("backup differs")
			}
			if failRestore {
				if _, err := defaults("import", name, paths[0]); err != nil {
					t.Fatal(err)
				}
			}
			after, err := defaults("export", name, "-")
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("restore differs")
			}
		})
	}
}

func TestUnsafeBackupDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library/Application Support/com.superlogical.rex/chezmoi-backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	err := applyWith("fake", []byte(`{"Workspace.appearance":"dark"}`), func(args ...string) ([]byte, error) {
		if args[0] != "export" {
			t.Fatal("write without a private backup")
		}
		return []byte("<plist><dict/></plist>"), nil
	})
	if err == nil || len(backups(t)) != 0 {
		t.Fatal("accepted public backup directory")
	}
}
