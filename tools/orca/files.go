package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func noLinks(path string) error {
	for ; path != "." && path != "/"; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("недопустимый путь или ссылка")
		}
	}
	return nil
}

func readRegular(path string) ([]byte, error) {
	if err := noLinks(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 || st.Size() > 16<<20 {
		return nil, errors.New("небезопасный или слишком большой файл")
	}
	return io.ReadAll(io.LimitReader(f, 17<<20))
}

// A hard link publishes a complete file only if no destination exists.
func publish(path string, data []byte, mode os.FileMode, replace bool) error {
	if err := noLinks(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".orca-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if replace {
		return os.Rename(tmp.Name(), path)
	}
	return os.Link(tmp.Name(), path)
}
