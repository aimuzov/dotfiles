package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Gitleaks handles provider-specific credentials. These additional checks cover
// contact details, private locations and short credentials in prose.
var confidential = regexp.MustCompile(`(?i)([[:alnum:]_.+-]+@[[:alnum:].-]+\.[a-z]{2,}|(?:^|\s)@[a-z0-9_]{4,}|(?:\d{1,3}\.){3}\d{1,3}|(?:\+?\d[ ().-]*){10,}|/(?:Users|home)/[^/\s]+|(?:password|passwd|secret|token|api[_-]?key|authorization|пароль|токен|секрет|паспорт|снилс|телефон|адрес|дата рождения)["'\s]*[:=]|confidential|конфиденциально|-----BEGIN AGE ENCRYPTED FILE-----)`)

func scanPublic(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 || confidential.Match(data) {
		return errors.New("пустой файл или признаки конфиденциальных данных")
	}
	return scan(data)
}

func unpack(key, stored string, data []byte) ([]byte, error) {
	rel, mode, err := decoded(stored)
	if err != nil {
		return nil, err
	}
	old, err := legacyPath(rel, mode)
	if err != nil {
		return nil, err
	}
	if old == stored {
		return decrypt(key, data)
	}
	return data, scanPublic(data)
}

// Migration is separate from sync: it never refreshes journals or resolves
// disagreements between a live file and an encrypted copy.
func migrateCopies(key, live string, saved map[string]string, baseline map[string]string) error {
	var backup string
	for rel, old := range saved {
		if !publicFile(rel) || !strings.HasSuffix(old, ".age") {
			continue
		}
		_, mode, err := decoded(old)
		if err != nil {
			return err
		}
		target, err := encoded(rel, mode)
		if err != nil {
			return err
		}
		src := filepath.Join(source, old)
		dst := filepath.Join(source, target)
		cipher, err := readRegular(src)
		if err != nil {
			return err
		}
		data, err := decrypt(key, cipher)
		if err != nil {
			return err
		}
		original := filepath.Join(live, rel)
		if !matches(original, data, mode) || scanPublic(data) != nil {
			fmt.Println("protected", rel)
			continue
		}
		if backup == "" {
			backup, err = os.MkdirTemp(".git", "orca-migration-")
			if err != nil {
				return err
			}
			fmt.Println("backup", backup)
		}
		copyPath := filepath.Join(backup, old)
		if err := publish(copyPath, cipher, 0600, false); err != nil {
			return err
		}
		if !matches(copyPath, cipher, 0600) {
			return errors.New("не удалось проверить резерв")
		}
		if err := publish(dst, data, 0644, false); err != nil {
			return err
		}
		now, err := readRegular(src)
		if err != nil || !bytes.Equal(now, cipher) || !matches(dst, data, 0644) || !matches(original, data, mode) {
			return errors.New("файл изменился, обе копии сохранены")
		}
		if err := os.Remove(src); err != nil {
			return err
		}
		baseline[rel] = fileDigest(data)
		fmt.Println("migrated", rel)
	}
	return nil
}

func matches(p string, data []byte, mode os.FileMode) bool {
	b, err := readRegular(p)
	st, e := os.Lstat(p)
	return err == nil && e == nil && st.Mode().Perm() == mode && bytes.Equal(b, data)
}
