package main

import (
	"bytes"
	"errors"
	"os"
	"syscall"
)

const localHook = ".git/hooks/pre-commit"
const receipt = ".git/orca-hook.sha256"

func installHook() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	binary, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	return installBinary(binary)
}

// Only replace a byte-for-byte match for a previous installation.
func installBinary(binary []byte) error {
	if err := noLinks(localHook); err != nil {
		return err
	}
	dir, err := os.Open(".git")
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	old, err := readRegular(localHook)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if exists && !bytes.Equal(old, binary) {
		known, err := readRegular(receipt)
		if err != nil || string(known) != fileDigest(old) {
			return errors.New("локальный pre-commit не принадлежит orca-config")
		}
		if err := publish(localHook+".orca-backup", old, 0755, true); err != nil {
			return err
		}
		current, err := readRegular(localHook)
		if err != nil || !bytes.Equal(current, old) {
			return errors.New("pre-commit изменился во время установки")
		}
	}
	if err := publish(localHook, binary, 0755, exists); err != nil {
		return err
	}
	return publish(receipt, []byte(fileDigest(binary)), 0600, true)
}
