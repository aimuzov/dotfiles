package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const source = "home/private_dot_orca/bots"

type options struct {
	action, create, approved string
	auto, migrate            bool
}

func run(o options) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	gitDir, err := exec.Command("git", "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return err
	}
	dir := strings.TrimSpace(string(gitDir))
	if dir != ".git" {
		return errors.New("запустите из корня основного клона")
	}
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("не удалось получить блокировку Git-каталога")
	}
	key := identityPath(home)
	live := filepath.Join(home, ".orca/bots")
	for _, p := range []string{key, live, source} {
		if err := noLinks(p); err != nil {
			return err
		}
	}
	info, err := os.Lstat(key)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("нужен обычный ключ chezmoi.key с правами 0600")
	}
	state := filepath.Join(dir, "orca-bots-state.json")
	baseline := map[string]string{}
	if data, err := readRegular(state); err == nil {
		if json.Unmarshal(data, &baseline) != nil || baseline == nil {
			return errors.New("повреждено состояние Orca")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	bots, err := discover(home)
	if err != nil {
		return err
	}
	current, err := inventory(live, false, bots)
	if err != nil {
		return err
	}
	for folder := range bots {
		rel := folder + "/" + guide
		current[rel] = rel
	}
	saved, err := inventory(source, true, nil)
	if err != nil {
		return err
	}
	if o.action == "sync" {
		if exec.Command("git", "diff", "--cached", "--quiet", "--", source).Run() != nil {
			return errors.New("в индексе уже есть изменения файлов ботов")
		}
		if o.auto {
			if err := checkCommitContext(); err != nil {
				return err
			}
		}
	}
	// A deleted source must not silently become a new export.
	tracked, err := exec.Command("git", "ls-files", "-z", "--", source).Output()
	if err != nil {
		return err
	}
	for _, name := range strings.Split(string(tracked), "\x00") {
		if name != "" {
			if _, err := os.Lstat(name); err != nil {
				return errors.New("отсутствует файл источника Git")
			}
		}
	}
	if o.action == "sync" {
		for rel := range baseline {
			if saved[rel] == "" {
				return errors.New("missing previous Orca backup")
			}
		}
	}
	if o.migrate {
		for rel := range saved {
			folder, _, _ := strings.Cut(rel, "/")
			if bots[folder] == nil {
				return errBotPath
			}
		}
		if err := migrateCopies(key, live, saved, baseline); err != nil {
			return err
		}
		return saveBaseline(state, baseline)
	}
	names := maps.Clone(current)
	maps.Copy(names, saved)
	changes := map[string][]byte{}
	files := map[string][]byte{}
	var conflict, created bool
	for _, rel := range slices.Sorted(maps.Keys(names)) {
		path := filepath.Join(live, rel)
		var plain, cipher []byte
		var mode os.FileMode
		enc := saved[rel]
		if enc != "" {
			_, mode, err = decoded(enc)
			if err != nil {
				return err
			}
			cipher, err = readRegular(filepath.Join(source, enc))
			if err != nil {
				return err
			}
			plain, err = unpack(key, enc, cipher)
			if err != nil {
				return err
			}
		}
		if current[rel] == "" {
			fmt.Println("missing-live", rel)
			if rel == o.create {
				folder, tail, _ := strings.Cut(rel, "/")
				if tail == guide || bots[folder] == nil {
					return errBotPath
				}
				if err := scan(plain); err != nil {
					return err
				}
				if err := publish(path, plain, mode, false); err != nil {
					return err
				}
				created = true
			}
			continue
		}
		if publicFile(rel) && strings.HasSuffix(enc, ".age") {
			fmt.Println("protected", rel)
			continue
		}
		data, perm, err := bots.snapshot(live, rel)
		if err != nil {
			return err
		}
		target, err := encoded(rel, perm)
		if err != nil {
			return err
		}
		same := enc != "" && bytes.Equal(data, plain) && enc == target
		label := "same"
		switch {
		case same:
		case enc == "" && baseline[rel] == "":
			label = "new"
		case enc == target && baseline[rel] == fileDigest(cipher):
			label = "changed"
		default:
			label = "conflict"
			conflict = true
		}
		fmt.Println(label, rel)
		if o.action != "sync" || label == "conflict" {
			continue
		}
		if (!same || o.auto) && !publicFile(rel) {
			if err := scan(data); err != nil {
				return err
			}
		}
		if !same {
			if o.approved != "" {
				return errors.New("план устарел, повторите подготовку")
			}
			updated := data
			if publicFile(rel) {
				err = scanPublic(data)
			} else {
				updated, err = encrypt(key, data)
			}
			if err != nil {
				return err
			}
			changes[rel] = cipher
			cipher = updated
		}
		files[filepath.Join(source, target)] = cipher
		baseline[rel] = fileDigest(cipher)
	}
	if o.create != "" && !created {
		return errors.New("для восстановления нужен отсутствующий файл из списка missing-live")
	}
	if o.action != "sync" {
		return nil
	}
	if conflict {
		return errors.New("конфликт, синхронизация отменена")
	}
	// Recheck snapshots after scanning, before publishing or handing anything to Git.
	fresh, err := discover(home)
	if err != nil {
		return err
	}
	if !maps.EqualFunc(bots, fresh, bytes.Equal) {
		return errors.New("bot profile changed during sync")
	}
	for name, cipher := range files {
		enc := strings.TrimPrefix(name, source+"/")
		rel, mode, err := decoded(enc)
		if err != nil {
			return err
		}

		data, perm, err := fresh.snapshot(live, rel)
		if err != nil {
			return err
		}
		check, err := unpack(key, enc, cipher)
		if err != nil || perm != mode || !bytes.Equal(check, data) {
			return errors.New("живой файл изменился")
		}
		old, changed := changes[rel]
		if !changed {
			old = cipher
		}
		if old != nil {
			now, e := readRegular(name)
			if e != nil || !bytes.Equal(now, old) {
				return errors.New("источник изменился")
			}
		}
		if changed {
			if err := publish(name, cipher, 0644, old != nil); err != nil {
				return err
			}
		}
	}
	if err := saveBaseline(state, baseline); err != nil {
		return err
	}
	if o.auto {
		return commitPlan(files, o.approved)
	}
	return nil
}

func saveBaseline(state string, baseline map[string]string) error {
	data, err := json.Marshal(baseline)
	if err != nil {
		return err
	}
	if old, err := readRegular(state); err == nil && bytes.Equal(data, old) {
		return nil
	}
	return publish(state, data, 0600, true)
}

func fileDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
