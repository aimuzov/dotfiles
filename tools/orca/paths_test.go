package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBotPathRoundTrip(t *testing.T) {
	for mode, prefix := range map[os.FileMode]string{0644: "", 0600: "private_", 0755: "executable_", 0700: "private_executable_"} {
		const name = "master/skills/demo/scripts/run.sh"
		file, err := encoded(name, mode)
		if err != nil || file != "master/skills/demo/scripts/"+prefix+"run.sh" {
			t.Fatalf("encoded %o: %q, %v", mode, file, err)
		}
		rel, got, err := decoded(file)
		if err != nil || rel != name || got != mode {
			t.Errorf("decoded %q: %q %o %v", file, rel, got, err)
		}
		legacy, err := legacyPath(name, mode)
		if err != nil || legacy != "master/skills/demo/scripts/encrypted_"+prefix+"run.sh.age" {
			t.Fatalf("legacy %o: %q, %v", mode, legacy, err)
		}
		if rel, got, err := decoded(legacy); err != nil || rel != name || got != mode {
			t.Errorf("decoded legacy %q: %q %o %v", legacy, rel, got, err)
		}
	}
	if _, err := encoded("master/SOUL.md", 0666); err == nil {
		t.Fatal("unrepresentable mode")
	}
	for _, rel := range []string{"master/../SOUL.md", "other_unsafe/MEMORY.md", "master/AGENTS.md", "master/memory/session.md", "master/memory/journal/2026-13.md", "master/skills/.internal/SKILL.md", "master/skills/demo/credentials.json", "master/skills/demo/.env", "master/skills/demo/id_ed25519", "master/skills/demo/private_x.sh", "master/skills/demo/run_script.sh", "master/skills/demo/sessions/log.md", "master/skills/demo/node_modules/x.js"} {
		if _, err := encoded(rel, 0644); err == nil {
			t.Errorf("allowed %s", rel)
		}
	}
}

func TestBotStoragePolicy(t *testing.T) {
	for rel, want := range map[string]string{
		"master/SOUL.md":                                  "master/SOUL.md",
		"alesha-vepenov/skills/demo/SKILL.md":             "alesha-vepenov/skills/demo/SKILL.md",
		"macbook-manager/MEMORY.md":                       "macbook-manager/encrypted_MEMORY.md.age",
		"telegram-assistant/memory/journal/2027-01-02.md": "telegram-assistant/memory/journal/encrypted_2027-01-02.md.age",
	} {
		if file, err := encoded(rel, 0644); err != nil || file != want {
			t.Errorf("encoded %q: %q %v", rel, file, err)
		}
		if file, mode, err := decoded(want); err != nil || file != rel || mode != 0644 {
			t.Errorf("decoded %q: %q %o %v", want, file, mode, err)
		}
	}
	for _, file := range []string{
		"master/profile.json", "master/encrypted_profile.json.age", "master/bot.json",
		"master/MEMORY.md", "master/private_MEMORY.md", "master/memory/journal/2027-01.md",
		"master/memory/journal/executable_2027-01.md", "master/memory/SOUL.md",
		"master/encrypted_SOUL.md", "master/SOUL.md.age", "master/private_encrypted_SOUL.md.age",
		"master/skills/demo/MEMORY.md", "master/skills/demo/memory/log.md",
		"master/skills/run_trap/SKILL.md", "master/skills/demo/a.tmpl/SKILL.md",
		"master/skills/demo/.env", "master/skills/demo/credentials.json", "other_unsafe/SOUL.md",
	} {
		if _, _, err := decoded(file); err == nil || publicFile(file) {
			t.Errorf("allowed %q", file)
		}
	}
}

func TestBotInventory(t *testing.T) {
	dir := t.TempDir()
	const journal = "master/memory/journal/2027-01.md"
	const skill = "master/skills/demo/SKILL.md"
	for _, file := range []string{journal, skill, "master/SOUL.md", "master/AGENTS.md", "master/bot.json", "master/skills/demo/key.pem", "master/skills/demo/data.bin"} {
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "master/.agents")); err != nil {
		t.Fatal(err)
	}
	files, err := inventory(dir, false, localBots{"master": []byte("fixture")})
	if err != nil || len(files) != 3 || files[journal] != journal || files[skill] != skill || files["master/SOUL.md"] == "" {
		t.Fatalf("files %v, %v", files, err)
	}
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		dst := filepath.Join(dir, "master/MEMORY.md")
		if err := link(filepath.Join(dir, journal), dst); err != nil {
			t.Fatal(err)
		}
		if _, err := inventory(dir, false, localBots{"master": []byte("fixture")}); err == nil {
			t.Fatal("allowed linked file")
		}
		if err := os.Remove(dst); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "master/skills/external")); err != nil {
		t.Fatal(err)
	}
	if _, err := inventory(dir, false, localBots{"master": []byte("fixture")}); err == nil {
		t.Fatal("allowed linked directory")
	}
}

func TestBotSourceInventory(t *testing.T) {
	for _, extra := range []string{"encrypted_private_SOUL.md.age", "SOUL.md", "encrypted_bot.json.age", "encrypted_foo.age"} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "master"), 0755); err != nil {
			t.Fatal(err)
		}
		const good = "master/encrypted_SOUL.md.age"
		if err := os.WriteFile(filepath.Join(dir, good), nil, 0644); err != nil {
			t.Fatal(err)
		}
		files, err := inventory(dir, true, nil)
		if err != nil || files["master/SOUL.md"] != good {
			t.Fatalf("source %v %v", files, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "master", extra), nil, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := inventory(dir, true, nil); err == nil {
			t.Errorf("allowed %s", extra)
		}
	}
}
