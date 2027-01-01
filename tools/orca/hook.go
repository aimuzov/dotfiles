package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// Check the exact bytes that Git receives, independent of any unstaged edits.
func validateBotBlob(name string, blob []byte) error {
	stored, ok := strings.CutPrefix(name, source+"/")
	if !ok {
		return errBotPath
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_, err = unpack(identityPath(home), stored, blob)
	return err
}

func checkStaged() error {
	// Disable rename detection so moves into bots are always additions.
	names, err := exec.Command("git", "diff", "--cached", "--no-renames", "--name-only",
		"--diff-filter=d", "-z", "--", ":(icase)"+source).Output()
	if err != nil {
		return err
	}
	for _, name := range strings.Split(string(names), "\x00") {
		if name == "" {
			continue
		}
		entry, err := exec.Command("git", "ls-files", "-s", "-z", "--", ":(literal)"+name).Output()
		if err != nil || !bytes.HasPrefix(entry, []byte("100644 ")) {
			return errors.New("Допустим только обычный файл с режимом 100644.")
		}
		blob, err := exec.Command("git", "cat-file", "blob", ":"+name).Output()
		if err != nil {
			return err
		}
		if err := validateBotBlob(name, blob); err != nil {
			return err
		}
	}
	return nil
}
