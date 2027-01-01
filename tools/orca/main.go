package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func main() {
	if err := dispatch(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "orca-config:", err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	if filepath.Base(args[0]) == "pre-commit" {
		return checkStaged()
	}
	usage := errors.New("usage: orca-config {status|sync|restore|pre-commit|install-hook|export|apply}")
	if len(args) < 2 {
		return usage
	}
	if len(args) == 2 {
		switch args[1] {
		case "pre-commit":
			return checkStaged()
		case "install-hook":
			return installHook()
		case "apply", "export":
			old := syscall.Umask(0077)
			defer syscall.Umask(old)
			return settingsCommand(args[1] == "export")
		case "-h", "--help":
			fmt.Println(usage)
			return nil
		}
	}
	o := options{action: args[1]}
	f := flag.NewFlagSet("orca-config "+o.action, flag.ContinueOnError)
	switch o.action {
	case "sync":
		f.BoolVar(&o.migrate, "migrate", false, "convert matching encrypted SOUL and skill copies only")
		f.BoolVar(&o.auto, "auto", false, "prepare an Orca commit")
		f.StringVar(&o.approved, "approved", "", "plan token after Thinks review")
	case "restore":
		f.StringVar(&o.create, "create", "", "restore one missing relative path")
	case "status":
	default:
		return usage
	}
	if err := f.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || (o.approved != "" && !o.auto) || (o.migrate && o.auto) {
		return usage
	}
	if o.create != "" {
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil || !allowedFile(o.create) {
			fmt.Fprintln(os.Stderr, "Восстановление требует терминала и допустимого пути")
			return errors.New("восстановление отменено")
		}
		fmt.Fprintln(tty, "Создать", o.create, "? Введите CREATE для подтверждения")
		var reply string
		_, err = fmt.Fscanln(tty, &reply)
		tty.Close()
		if err != nil || reply != "CREATE" {
			return errors.New("восстановление отменено")
		}
	}
	return run(o)
}
