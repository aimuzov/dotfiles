package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func main() {
	if len(os.Args) != 2 || update(filepath.Join(os.Args[1], ".claude", "settings.json")) != nil {
		fmt.Fprintln(os.Stderr, "Cannot safely update Claude Code attribution")
		os.Exit(1)
	}
}

func update(path string) error {
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("unsafe settings directory")
	}
	original, err := os.Lstat(path)
	settings := map[string]json.RawMessage{}
	if err == nil {
		if !original.Mode().IsRegular() || original.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return errors.New("unsafe settings file")
		}
		data, err := os.ReadFile(path)
		// Reject duplicate keys and invalid Unicode before decoding into maps.
		if err != nil || !jsontext.Value(data).IsValid() || json.Unmarshal(data, &settings) != nil || settings == nil {
			return errors.New("invalid settings")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	attribution := map[string]json.RawMessage{}
	if raw, ok := settings["attribution"]; ok {
		if json.Unmarshal(raw, &attribution) != nil || attribution == nil {
			return errors.New("invalid attribution")
		}
		if string(attribution["commit"]) == `""` && string(attribution["pr"]) == `""` {
			return nil
		}
	}
	attribution["commit"] = json.RawMessage(`""`)
	attribution["pr"] = json.RawMessage(`""`)
	settings["attribution"], err = json.Marshal(attribution)
	if err != nil {
		return err
	}
	output, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return replace(path, original, append(output, '\n'))
}

func replace(path string, original os.FileInfo, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil && original != nil {
		err = tmp.Chown(-1, int(original.Sys().(*syscall.Stat_t).Gid))
		if err == nil {
			err = tmp.Chmod(original.Mode())
		}
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if original == nil {
		return os.Link(tmp.Name(), path)
	}
	// Orca may replace the file or edit it in place while we prepare the update.
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(original, current) || original.Sys().(*syscall.Stat_t).Ctimespec != current.Sys().(*syscall.Stat_t).Ctimespec {
		return errors.New("settings changed during update")
	}
	return os.Rename(tmp.Name(), path)
}
