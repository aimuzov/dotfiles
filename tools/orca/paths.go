package main

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"
)

var (
	errBotPath  = errors.New("недопустимый путь, ссылка или режим файла Orca")
	journalName = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])(-(0[1-9]|[12][0-9]|3[01]))?\.md$`)
	skillName   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	// Some ordinary-looking names have special meaning to chezmoi.
	reservedName  = regexp.MustCompile(`^(after|before|create|dot|empty|encrypted|exact|executable|external|literal|modify|once|onchange|private|readonly|remove|run|symlink)_`)
	sensitiveName = regexp.MustCompile(`(^|[._-])(cache|credentials?|keys?|tokens?|sessions?|secrets?|passwords?|auth|env|id_rsa|id_ed25519|node_modules|venv|bot|agents|claude|memory|soul|keychain|cookies?|history|sqlite|pem|p12|pfx|kdbx)([._-]|$)`)
)

func skillPart(name string) bool {
	lower := strings.ToLower(name)
	return skillName.MatchString(name) && !reservedName.MatchString(lower) && !sensitiveName.MatchString(lower) &&
		!strings.HasSuffix(lower, ".tmpl") && !strings.HasSuffix(lower, ".age")
}

func botDir(parts []string) bool {
	if !botSlug.MatchString(parts[0]) {
		return false
	}
	if len(parts) == 1 {
		return true
	}
	switch parts[1] {
	case "memory":
		return len(parts) == 2 || len(parts) == 3 && parts[2] == "journal"
	case "skills":
		for _, name := range parts[2:] {
			if !skillPart(name) {
				return false
			}
		}
		return true
	}
	return false
}

func allowedFile(rel string) bool {
	if !fs.ValidPath(rel) {
		return false
	}
	parts := strings.Split(rel, "/")
	n := len(parts)
	if n < 2 || !botDir(parts[:n-1]) {
		return false
	}
	name := parts[n-1]
	if n == 2 {
		return name == guide || name == "SOUL.md" || name == "MEMORY.md"
	}
	if n < 4 {
		return false
	}
	if parts[1] == "memory" {
		return journalName.MatchString(name)
	}
	if !skillPart(name) {
		return false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".txt", ".rst", ".sh", ".bash", ".zsh", ".fish", ".go", ".py", ".js", ".ts", ".mjs", ".cjs", ".rb", ".json", ".yaml", ".yml", ".toml", ".csv", ".sql", ".html", ".css", ".xml":
		return true
	case "":
		return n > 4 && parts[3] == "scripts"
	}
	return false
}

func publicFile(rel string) bool {
	_, tail, ok := strings.Cut(rel, "/")
	return ok && (tail == "SOUL.md" || strings.HasPrefix(tail, "skills/")) && allowedFile(rel)
}

func encoded(rel string, mode os.FileMode) (string, error) {
	return sourcePath(rel, mode, !publicFile(rel))
}

func legacyPath(rel string, mode os.FileMode) (string, error) {
	return sourcePath(rel, mode, true)
}

func sourcePath(rel string, mode os.FileMode, encrypted bool) (string, error) {
	if !allowedFile(rel) || (path.Base(rel) == guide && strings.Count(rel, "/") == 1 && mode != 0600) {
		return "", errBotPath
	}
	dir, name := path.Split(rel)
	prefix := ""
	if encrypted {
		prefix = "encrypted_"
		name += ".age"
	}
	switch mode {
	case 0644:
	case 0600:
		prefix += "private_"
	case 0755:
		prefix += "executable_"
	case 0700:
		prefix += "private_executable_"
	default:
		return "", errBotPath
	}
	return dir + prefix + name, nil
}

func decoded(file string) (string, os.FileMode, error) {
	dir, name := path.Split(file)
	name, encrypted := strings.CutPrefix(name, "encrypted_")
	if encrypted {
		name = strings.TrimSuffix(name, ".age")
	}
	mode := os.FileMode(0644)
	if rest, ok := strings.CutPrefix(name, "private_"); ok {
		mode = 0600
		name = rest
	}
	if rest, ok := strings.CutPrefix(name, "executable_"); ok {
		if mode == 0600 {
			mode = 0700
		} else {
			mode = 0755
		}
		name = rest
	}
	rel := dir + name
	if !encrypted && !publicFile(rel) {
		return "", 0, errBotPath
	}
	if canonical, err := sourcePath(rel, mode, encrypted); err != nil || canonical != file {
		return "", 0, errBotPath
	}
	return rel, mode, nil
}

func inventory(dir string, sourceTree bool, bots localBots) (map[string]string, error) {
	result := make(map[string]string)
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil || !info.IsDir() {
		return nil, errBotPath
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errBotPath
	}
	defer root.Close()
	seen := map[string]bool{}
	err = fs.WalkDir(root.FS(), ".", func(file string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return errBotPath
		}
		if file == "." {
			return nil
		}
		parts := strings.Split(file, "/")
		if !sourceTree && len(parts) == 1 {
			if bots[file] == nil {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				return errBotPath
			}
		}
		if !sourceTree && len(parts) == 2 && parts[1] == guide {
			return nil
		}
		if d.IsDir() {
			if botDir(parts) {
				return nil
			}
			if sourceTree || allowedFile(file) {
				return errBotPath
			}
			return fs.SkipDir
		}
		rel := file
		if sourceTree {
			var err error
			rel, _, err = decoded(file)
			if err != nil {
				return err
			}
		} else if !allowedFile(file) {
			if botDir(parts) && (d.Type()&os.ModeSymlink != 0 || len(parts) <= 3) {
				return errBotPath
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return errBotPath
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Nlink != 1 || seen[strings.ToLower(rel)] {
			return errBotPath
		}
		if !sourceTree {
			if _, err := encoded(rel, info.Mode()); err != nil {
				return err
			}
		}
		seen[strings.ToLower(rel)] = true
		result[rel] = file
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
