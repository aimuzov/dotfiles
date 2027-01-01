package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	orcaMessage = "chore(chezmoi): sync Orca bot files"
	orcaSigner  = "232B0FB88E7805FD"
)

type commitIndex string

func (idx commitIndex) git(input []byte, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if idx != "" {
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+string(idx))
	}
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: операция не выполнена", args[0])
	}
	return strings.TrimSpace(string(out)), nil
}

func checkCommitContext() error {
	if os.Getenv("GIT_INDEX_FILE") != "" || os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		return errors.New("требуется основной клон без переопределений Git")
	}
	for _, p := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-apply", "rebase-merge", "sequencer", "BISECT_LOG"} {
		if _, err := os.Lstat(filepath.Join(".git", p)); !os.IsNotExist(err) {
			return errors.New("завершите текущую операцию Git")
		}
	}
	hook, err := commitIndex("").git(nil, "rev-parse", "--git-path", "hooks/pre-commit")
	if err != nil {
		return err
	}
	for _, p := range []string{localHook, hook} {
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() || st.Mode()&0111 == 0 {
			return errors.New("нет исполняемого pre-commit")
		}
	}
	return nil
}

func commitToken(head, tree string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(head+"\x00"+tree+"\x00"+orcaMessage+"\x00"+orcaSigner)))
}

// Check the whole snapshot before hash-object writes any blobs. Do not let
// git add re-read paths or unrelated staged changes enter the commit.
func commitPlan(files map[string][]byte, approval string) error {
	if len(files) == 0 {
		fmt.Println("ORCA_NO_CHANGES")
		return nil
	}
	if err := checkCommitContext(); err != nil {
		return err
	}
	git := commitIndex("").git
	head, err := git(nil, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(".git", "orca-commit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	plan := commitIndex(filepath.Join(dir, "index"))
	if _, err := plan.git(nil, "read-tree", head); err != nil {
		return err
	}
	paths := make([]string, 0, len(files))
	for name, data := range files {
		if err := validateBotBlob(name, data); err != nil {
			return err
		}
		paths = append(paths, name)
	}
	sort.Strings(paths)
	update := []string{"update-index", "--add"}
	for _, p := range paths {
		oid, err := git(files[p], "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		update = append(update, "--cacheinfo", "100644,"+oid+","+p)
	}
	if _, err := plan.git(nil, update...); err != nil {
		return err
	}
	tree, err := plan.git(nil, "write-tree")
	if err != nil {
		return err
	}
	old, err := git(nil, "rev-parse", head+"^{tree}")
	if err != nil {
		return err
	}
	if tree == old {
		fmt.Println("ORCA_NO_CHANGES")
		return nil
	}
	token := commitToken(head, tree)
	// Hold the real index lock from the staged check through publication.
	// Git commits using the independent index based on HEAD above.
	const lock = ".git/index.lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("индекс Git занят")
	}
	published := false
	defer func() {
		if !published {
			os.Remove(lock)
		}
	}()
	raw, err := os.ReadFile(".git/index")
	if err == nil {
		_, err = f.Write(raw)
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.New("не удалось скопировать индекс")
	}
	if _, err := git(nil, append([]string{"--literal-pathspecs", "diff", "--cached", "--quiet", head, "--"}, paths...)...); err != nil {
		return errors.New("конфликт с индексом Git")
	}
	for _, p := range paths {
		data, err := readRegular(p)
		if err != nil || !bytes.Equal(data, files[p]) {
			return errors.New("файл источника изменился")
		}
	}
	if approval == "" {
		fmt.Printf("ORCA_MESSAGE=%s\nORCA_TOKEN=%s\n", orcaMessage, token)
		return nil
	}
	if approval != token {
		return errors.New("план устарел, повторите проверку Thinks")
	}
	if _, err := commitIndex(lock).git(nil, update...); err != nil {
		return err
	}
	if current, err := git(nil, "rev-parse", "HEAD"); err != nil || current != head {
		return errors.New("HEAD изменился")
	}
	if _, err := plan.git(nil, "-c", "gpg.format=openpgp", "commit", "--gpg-sign="+orcaSigner, "--cleanup=verbatim", "-m", orcaMessage); err != nil {
		return errors.New("коммит отклонён, проверьте hooks, GNUPGHOME и подпись")
	}
	if err := os.Rename(lock, ".git/index"); err != nil {
		return errors.New("коммит создан, проверьте индекс вручную")
	}
	published = true
	result, err := git(nil, "log", "-1", "--format=%P%n%T%n%G?%GP%n%B", "HEAD")
	if err != nil || !validCommitResult(result, head, tree) {
		return errors.New("коммит создан, но проверка подписи, дерева или сообщения не прошла")
	}
	fmt.Println("ORCA_COMMITTED")
	return nil
}

func validCommitResult(result, head, tree string) bool {
	parts := strings.SplitN(result, "\n", 4)
	return len(parts) == 4 && parts[0] == head && parts[1] == tree && (strings.HasPrefix(parts[2], "G") || strings.HasPrefix(parts[2], "U")) && strings.HasSuffix(parts[2], orcaSigner) && parts[3] == orcaMessage
}
