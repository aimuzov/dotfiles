package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitBinding(t *testing.T) {
	if commitToken("A", "X") == commitToken("A", "Y") || commitToken("A", "X") == commitToken("B", "X") {
		t.Fatal("token must bind head and tree")
	}
	result := "A\nX\nG" + orcaSigner + "\n" + orcaMessage
	if !validCommitResult(result, "A", "X") {
		t.Fatal("valid signature rejected")
	}
	for _, bad := range []string{strings.Replace(result, "G", "B", 1), strings.Replace(result, orcaSigner, "0", 1), result + " extra", strings.Replace(result, "A", "B", 1), strings.Replace(result, "X", "Y", 1)} {
		if validCommitResult(bad, "A", "X") {
			t.Fatal("invalid commit accepted")
		}
	}
}

func TestCommitPreview(t *testing.T) {
	home := isolateBotGit(t)
	git := commitIndex("").git
	repo, err := git(nil, "rev-parse", "--show-toplevel")
	if err != nil {
		t.Skip("requires local Git checkout")
	}
	key := identityPath(home)
	mustOK(t, os.MkdirAll(filepath.Dir(key), 0700))
	mustOK(t, ageCommand("age-keygen", "-o", key).Run())
	t.Chdir(t.TempDir())
	run := func(args ...string) string {
		t.Helper()
		out, err := git(nil, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	run("clone", "--shared", "--no-checkout", repo, ".")
	run("read-tree", "HEAD")
	run("config", "core.hooksPath", ".git/hooks")
	write := func(name string, b []byte, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, b, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("unrelated", []byte("ordinary staged file"), 0644)
	run("add", "unrelated")
	before := run("ls-files", "--stage")
	head := run("rev-parse", "HEAD")
	name := source + "/master/skills/test-commit/SKILL.md"
	data := []byte("synthetic public fixture\n")
	private := source + "/master/encrypted_MEMORY.md.age"
	cipher, err := encrypt(key, []byte("synthetic private fixture\n"))
	mustOK(t, err)
	write(private, cipher, 0644)
	write(name, data, 0644)
	files := map[string][]byte{name: data, private: cipher}
	reject := func(approval, reason string) {
		t.Helper()
		if err := commitPlan(files, approval); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected %q, got %v", reason, err)
		}
	}
	reject("", "pre-commit")
	write(".git/hooks/pre-commit", []byte("exit 1\n"), 0700)
	for file, blob := range map[string][]byte{
		source + "/master/MEMORY.md":     data,
		source + "/master/unexpected.md": data,
		private:                          data,
		name:                             []byte("AGE-SECRET-KEY-invalid-preview"),
	} {
		write(file, blob, 0644)
		if err := commitPlan(map[string][]byte{file: blob}, ""); err == nil {
			t.Fatalf("accepted %s", file)
		}
		oid, err := git(blob, "hash-object", "--stdin")
		mustOK(t, err)
		if _, err := git(nil, "cat-file", "-e", oid); err == nil {
			t.Fatalf("wrote rejected blob for %s", file)
		}
	}
	write(private, cipher, 0644)
	write(name, data, 0644)
	if err := commitPlan(files, ""); err != nil {
		t.Fatal(err)
	}
	reject("stale", "устарел")
	write(name, bytes.Repeat([]byte("X"), 5), 0644)
	reject("", "изменился")
	write(name, data, 0644)
	write(".git/index.lock", []byte("held"), 0600)
	reject("", "занят")
	if err := os.Remove(".git/index.lock"); err != nil {
		t.Fatal(err)
	}
	if run("ls-files", "--stage") != before || run("rev-parse", "HEAD") != head {
		t.Fatal("index or HEAD changed")
	}
	run("add", name)
	reject("", "конфликт")
}
