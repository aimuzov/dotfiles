package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestApply(t *testing.T) {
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
