package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func isolateBotGit(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"age", "age-keygen", "gitleaks"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("requires age and age-keygen")
		}
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckStaged(t *testing.T) {
	t.Chdir(isolateBotGit(t))
	command := func(input, program string, args ...string) string {
		t.Helper()
		cmd := exec.Command(program, args...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", program, err)
		}
		return string(out)
	}
	command("", "git", "init", "-q")
	const folder = "home/private_dot_orca/bots/master/"
	const path = folder + "encrypted_MEMORY.md.age"
	const plain = "synthetic fixture\n"
	const secret = "AGE-SECRET-KEY-invalid"
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".config/age", 0700); err != nil {
		t.Fatal(err)
	}
	encryptFor := func(key string) string {
		t.Helper()
		command("", "age-keygen", "-o", key)
		recipient := strings.TrimSpace(command("", "age-keygen", "-y", key))
		return command(plain, "age", "-a", "-r", recipient)
	}
	valid := encryptFor(".config/age/chezmoi.key")
	other := encryptFor(".config/age/other.key")

	for _, tc := range []struct {
		name, file, mode, staged, working string
		accept                            bool
	}{
		{"encrypted index with unstaged plaintext", path, "100644", valid, plain, true},
		{"plaintext index with unstaged ciphertext", path, "100644", plain, valid, false},
		{"unrelated file", "unrelated.md", "100644", plain, plain, true},
		{"public root", folder + "SOUL.md", "100644", plain, secret, true},
		{"public skill", folder + "skills/demo/SKILL.md", "100644", plain, plain, true},
		{"legacy root", folder + "encrypted_SOUL.md.age", "100644", valid, valid, true},
		{"secret in root index", folder + "SOUL.md", "100644", secret, plain, false},
		{"contact in root index", folder + "SOUL.md", "100644", "demo@example.invalid", plain, false},
		{"secret in skill index", folder + "skills/demo/SKILL.md", "100644", secret, plain, false},
		{"plaintext memory", folder + "MEMORY.md", "100644", plain, valid, false},
		{"plaintext journal", folder + "memory/journal/2027-01.md", "100644", plain, valid, false},
		{"unknown public path", folder + "other/SOUL.md", "100644", plain, plain, false},
		{"public symlink", folder + "SOUL.md", "120000", plain, plain, false},
		{"excluded path", folder + "encrypted_bot.json.age", "100644", valid, valid, false},
		{"wrong recipient", path, "100644", other, valid, false},
		{"trailing plaintext", path, "100644", valid + plain, valid, false},
		{"executable", path, "100755", valid, valid, false},
		{"symlink", path, "120000", valid, valid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
			oid := strings.TrimSpace(command(tc.staged, "git", "hash-object", "-w", "--stdin"))
			command("", "git", "update-index", "--add", "--cacheinfo", tc.mode+","+oid+","+tc.file)
			if err := os.MkdirAll(filepath.Dir(tc.file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(tc.file, []byte(tc.working), 0600); err != nil {
				t.Fatal(err)
			}
			if err := checkStaged(); (err == nil) != tc.accept {
				t.Fatalf("checkStaged: %v, want accepted=%t", err, tc.accept)
			}
		})
	}
}
