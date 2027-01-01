package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func identityPath(home string) string { return filepath.Join(home, ".config/age/chezmoi.key") }

// Git can run outside mise, where age is only an unconfigured shim.
func ageCommand(tool string, args ...string) *exec.Cmd {
	path, err := exec.LookPath(tool)
	if err != nil || filepath.Base(filepath.Dir(path)) == "shims" {
		return exec.Command("mise", append([]string{"x", "age@1.4.0", "--", tool}, args...)...)
	}
	return exec.Command(tool, args...)
}
func scan(data []byte) error {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || len(data) > 8<<20 || bytes.Contains(data, []byte("AGE-SECRET-KEY-")) || bytes.Contains(data, []byte("PRIVATE KEY-----")) {
		return errors.New("небезопасное содержимое")
	}
	args := []string{"stdin", "--redact", "--no-banner", "--ignore-gitleaks-allow"}
	cmd := exec.Command("gitleaks", args...)
	if cmd.Err != nil || filepath.Base(filepath.Dir(cmd.Path)) == "shims" {
		cmd = exec.Command("mise", append([]string{"x", "gitleaks@8.30.1", "--", "gitleaks"}, args...)...)
	}
	cmd.Stdin = bytes.NewReader(data)
	if cmd.Run() != nil {
		return errors.New("Gitleaks обнаружил секрет или не завершил проверку")
	}
	return nil
}
func decrypt(key string, cipher []byte) ([]byte, error) {
	// Refuse trailing cleartext before any existing blob reaches Git.
	body, ok := bytes.CutPrefix(cipher, []byte("-----BEGIN AGE ENCRYPTED FILE-----\n"))
	if !ok {
		return nil, errors.New("неверный заголовок age")
	}
	body, ok = bytes.CutSuffix(body, []byte("-----END AGE ENCRYPTED FILE-----\n"))
	if !ok {
		return nil, errors.New("неверное окончание age")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(string(body))
	if err != nil || !bytes.HasPrefix(raw, []byte("age-encryption.org/v1\n")) {
		return nil, errors.New("неверный формат age")
	}
	cmd := ageCommand("age", "-d", "-i", key)
	cmd.Stdin = bytes.NewReader(raw)
	data, err := cmd.Output()
	if err != nil {
		return nil, errors.New("не удалось расшифровать файл")
	}
	return data, nil
}
func encrypt(key string, data []byte) ([]byte, error) {
	pub, err := ageCommand("age-keygen", "-y", key).Output()
	if err != nil {
		return nil, errors.New("не удалось получить получателя age")
	}
	cmd := ageCommand("age", "-a", "-r", strings.TrimSpace(string(pub)))
	cmd.Stdin = bytes.NewReader(data)
	cipher, err := cmd.Output()
	if err != nil {
		return nil, errors.New("ошибка age")
	}
	return cipher, nil
}
