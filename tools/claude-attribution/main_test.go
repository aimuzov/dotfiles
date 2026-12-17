package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".claude", "settings.json")
	for _, tc := range []struct {
		input, want string
		mode        os.FileMode
	}{
		{"", `{"attribution":{"commit":"","pr":""}}`, 0600},
		{`{"hooks":{"Stop":[{"command":"Orca"}]},"n":18446744073709551617,"attribution":{"pr":"old","commit":null,"future":[true,null]}}`, `{"hooks":{"Stop":[{"command":"Orca"}]},"n":18446744073709551617,"attribution":{"pr":"","commit":"","future":[true,null]}}`, 0640},
		{`{"a":1.123456789012345678}`, `{"a":1.123456789012345678,"attribution":{"commit":"","pr":""}}`, 0664},
	} {
		if tc.input != "" {
			write(t, path, tc.input)
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
		}
		if err := update(path); err != nil {
			t.Fatal(err)
		}
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if before.Mode().Perm() != tc.mode {
			t.Fatal(before.Mode())
		}
		var got, want any
		decode := func(data []byte, v *any) {
			d := json.NewDecoder(bytes.NewReader(data))
			d.UseNumber()
			if err := d.Decode(v); err != nil {
				t.Fatal(err)
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		decode(data, &got)
		decode([]byte(tc.want), &want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %s", data)
		}
		if err := update(path); err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(path)
		if err != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
			t.Fatal("rewrote unchanged settings")
		}
	}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRejectInvalidSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, raw := range []string{"", "{", "[]", "null", `{"attribution":null}`, `{"attribution":false}`, `{"hooks":{"x":1,"x":2}}`, `{"x":NaN}`, "{\"x\":\"\xff\"}"} {
		write(t, path, raw)
		if err := update(path); err == nil {
			t.Fatalf("accepted %q", raw)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != raw {
			t.Fatal("changed invalid settings")
		}
	}
}

func TestConcurrentWriter(t *testing.T) {
	for _, exists := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if exists {
			write(t, path, "{}")
		}
		original, _ := os.Lstat(path)
		write(t, path, `{"hooks":"Orca"}`)
		if err := replace(path, original, []byte("{}")); err == nil {
			t.Fatal("missed concurrent change")
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != `{"hooks":"Orca"}` {
			t.Fatal("lost concurrent change")
		}
	}
}

func TestRejectSymlinks(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(real, "settings.json")
	write(t, file, "{}")
	link := filepath.Join(root, ".claude")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "settings.json")
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{alias, filepath.Join(link, "settings.json")} {
		if err := update(path); err == nil {
			t.Fatal("followed symlink")
		}
	}
}
