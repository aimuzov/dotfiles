package main

import (
	"os"
	"testing"
)

func TestInstallHook(t *testing.T) {
	t.Chdir(t.TempDir())
	mustOK(t, os.Mkdir(".git", 0700))
	for _, version := range []string{"one", "two", "two"} {
		mustOK(t, installBinary([]byte(version)))
		info, err := os.Stat(localHook)
		mustOK(t, err)
		if info.Mode().Perm() != 0755 || string(readTest(t, localHook)) != version {
			t.Fatal("incorrect installation")
		}
	}
	if string(readTest(t, localHook+".orca-backup")) != "one" {
		t.Fatal("lost backup")
	}
	mustOK(t, os.WriteFile(localHook, []byte("foreign"), 0700))
	if installBinary([]byte("three")) == nil || string(readTest(t, localHook)) != "foreign" {
		t.Fatal("replaced another hook")
	}
	mustOK(t, os.Remove(localHook))
	mustOK(t, os.Symlink("other", localHook))
	if installBinary([]byte("three")) == nil {
		t.Fatal("accepted a symlink")
	}
}

func TestCLIRejectsMixedCommands(t *testing.T) {
	for _, args := range [][]string{{}, {"sync", "--approved=1"}, {"restore", "--auto"}, {"status", "--create=master/SOUL.md"}, {"apply", "--auto"}, {"pre-commit", "sync"}} {
		if dispatch(append([]string{"orca-config"}, args...)) == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
