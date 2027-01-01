package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func readTest(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	mustOK(t, err)
	return b
}

func TestRoundTrip(t *testing.T) {
	for _, tool := range []string{"age", "age-keygen", "gitleaks"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("requires age and gitleaks")
		}
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	mustOK(t, err)
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(name, "")
		mustOK(t, os.Unsetenv(name))
	}
	mustOK(t, exec.Command("git", "init", "-q").Run())
	key := ".config/age/chezmoi.key"
	mustOK(t, os.MkdirAll(filepath.Dir(key), 0700))
	mustOK(t, exec.Command("age-keygen", "-o", key).Run())
	botFixture(t, dir, "master")
	const rel = "master/skills/demo/scripts/run.sh"
	live := ".orca/bots/" + rel
	mustOK(t, os.MkdirAll(filepath.Dir(live), 0700))
	write := func(s string) { mustOK(t, os.WriteFile(live, []byte(s), 0755)) }
	write("echo demo\n")
	mustOK(t, os.Chmod(live, 0755))
	sync := options{action: "sync"}
	restore := options{action: "restore", create: rel}
	mustOK(t, run(options{action: "status"}))
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("status wrote files")
	}
	mustOK(t, run(sync))
	enc := source + "/master/skills/demo/scripts/executable_run.sh"
	original := readTest(t, enc)
	profileCopy := readTest(t, source+"/master/encrypted_private_profile.json.age")
	plain, err := decrypt(key, profileCopy)
	mustOK(t, err)
	if !bytes.Contains(plain, []byte("Projects/demo")) || bytes.Contains(plain, []byte("off-limits")) {
		t.Fatal("profile projection")
	}
	if run(options{action: "restore", create: "master/profile.json"}) == nil {
		t.Fatal("wrote profile guide")
	}
	mustOK(t, run(sync))
	if !bytes.Equal(original, readTest(t, enc)) {
		t.Fatal("idempotence")
	}
	write("AGE-SECRET-KEY-invalid")
	if run(sync) == nil {
		t.Fatal("secret accepted")
	}
	if !bytes.Equal(original, readTest(t, enc)) {
		t.Fatal("overwrote backup")
	}
	write("echo changed\n")
	mustOK(t, run(sync))
	changed := readTest(t, enc)
	if bytes.Equal(original, changed) {
		t.Fatal("missed edit")
	}
	mustOK(t, os.WriteFile(enc, original, 0644))
	if run(sync) == nil || run(restore) == nil {
		t.Fatal("conflict accepted")
	}
	if string(readTest(t, live)) != "echo changed\n" {
		t.Fatal("live overwritten")
	}
	mustOK(t, os.WriteFile(enc, changed, 0644))
	mustOK(t, os.Remove(live))
	mustOK(t, run(sync))
	mustOK(t, run(options{action: "restore"}))
	if _, err := os.Stat(live); !os.IsNotExist(err) {
		t.Fatal("preview wrote data")
	}
	mustOK(t, run(restore))
	info, err := os.Stat(live)
	mustOK(t, err)
	if info.Mode().Perm() != 0755 || string(readTest(t, live)) != "echo changed\n" {
		t.Fatal("restore mismatch")
	}
	if run(restore) == nil {
		t.Fatal("restored twice")
	}
	mustOK(t, os.WriteFile(enc, []byte("damaged"), 0644))
	if run(sync) == nil {
		t.Fatal("corrupt backup accepted")
	}
	lock, err := os.Open(".git")
	mustOK(t, err)
	defer lock.Close()
	mustOK(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	if err := run(sync); err == nil || err.Error() != "не удалось получить блокировку Git-каталога" {
		t.Fatal("lock", err)
	}
}

func TestMigration(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	mustOK(t, err)
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(k, "")
		mustOK(t, os.Unsetenv(k))
	}
	mustOK(t, exec.Command("git", "init", "-q").Run())
	key := identityPath(dir)
	mustOK(t, os.MkdirAll(filepath.Dir(key), 0700))
	mustOK(t, exec.Command("age-keygen", "-o", key).Run())
	botFixture(t, dir, "master", "telegram-assistant", "macbook-manager", "alesha-vepenov")
	const skill = "master/skills/demo/scripts/run.sh"
	const soul = "master/SOUL.md"
	live := filepath.Join(dir, ".orca/bots")
	type fixture struct {
		value, original string
		mode            os.FileMode
		migrate         bool
	}
	cases := map[string]fixture{
		soul:                               {"demo", "demo", 0644, true},
		skill:                              {"echo test", "echo test", 0700, true},
		"master/MEMORY.md":                 {"new memory", "old memory", 0600, false},
		"master/memory/journal/2027-01.md": {"entry", "entry", 0644, false},
		"telegram-assistant/SOUL.md":       {"local", "previous", 0644, false},
		"macbook-manager/SOUL.md":          {"user@example.org", "user@example.org", 0644, false},
		"alesha-vepenov/SOUL.md":           {"password: test", "password: test", 0644, false},
	}
	originals := map[string][]byte{}
	for rel, c := range cases {
		old, err := legacyPath(rel, c.mode)
		mustOK(t, err)
		cipher, err := encrypt(key, []byte(c.original))
		mustOK(t, err)
		originals[rel] = cipher
		mustOK(t, publish(filepath.Join(source, old), cipher, 0644, false))
		mustOK(t, publish(filepath.Join(live, rel), []byte(c.value), c.mode, false))
	}
	for range 2 {
		mustOK(t, run(options{action: "sync", migrate: true}))
	}
	backups, err := filepath.Glob(".git/orca-migration-*")
	mustOK(t, err)
	if len(backups) != 1 {
		t.Fatal("not idempotent")
	}
	for rel, c := range cases {
		old, _ := legacyPath(rel, c.mode)
		p := filepath.Join(source, old)
		if c.migrate {
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Fatal("duplicate", rel)
			}
			p = filepath.Join(backups[0], old)
			target, _ := encoded(rel, c.mode)
			if string(readTest(t, filepath.Join(source, target))) != c.value {
				t.Fatal("bad plaintext", rel)
			}
		} else if publicFile(rel) {
			target, _ := encoded(rel, c.mode)
			if _, err := os.Lstat(filepath.Join(source, target)); !os.IsNotExist(err) {
				t.Fatal("disclosed", rel)
			}
		}
		if !bytes.Equal(readTest(t, p), originals[rel]) {
			t.Fatal("changed original", rel)
		}
		if !matches(filepath.Join(live, rel), []byte(c.value), c.mode) {
			t.Fatal("live changed", rel)
		}
	}
	for _, rel := range []string{skill, soul, "master/memory/journal/2027-01.md"} {
		p := filepath.Join(live, rel)
		mustOK(t, os.Remove(p))
		mustOK(t, run(options{action: "restore", create: rel}))
		if !matches(p, []byte(cases[rel].original), cases[rel].mode) {
			t.Fatal("restore", rel)
		}
	}
}
