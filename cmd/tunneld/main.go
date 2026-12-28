package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

type app struct{ root string }

func main() {
	if err := run(os.Args[1:]); err != nil {
		var code checkResult
		if errors.As(err, &code) {
			os.Exit(int(code))
		}
		fmt.Fprintln(os.Stderr, "tunneld:", err)
		if len(os.Args) > 1 && os.Args[1] == "update" {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".config")
	} else if !filepath.IsAbs(dir) {
		return errors.New("XDG_CONFIG_HOME must be absolute")
	}
	a := app{filepath.Join(dir, "tunneld")}
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "version", "--version":
		fmt.Printf("tunneld %s (%s, %s)\n", version, commit, date)
		return nil
	case "update":
		return a.update(args[1:])
	case "restart", "logs":
		if len(args) != 2 || !identifier.MatchString(args[1]) {
			return errors.New(usage)
		}
		s, err := a.service(args[1])
		if err != nil {
			return err
		}
		if _, err := os.Stat(s.file); err != nil {
			return err
		}
		if args[0] == "logs" {
			return s.logs()
		}
		return s.restart()
	case "run":
		if len(args) == 2 && identifier.MatchString(args[1]) {
			return a.supervise(args[1])
		}
	case "status":
		if len(args) == 1 {
			return a.status()
		}
	case "help", "--help", "-h":
		fmt.Println(usage)
		return nil
	case "add":
		if len(args) < 2 {
			return errors.New(usage)
		}
		f := forward{Name: args[1]}
		flags := flag.NewFlagSet("add", flag.ContinueOnError)
		flags.StringVar(&f.Host, "host", "", "SSH host alias")
		flags.StringVar(&f.LocalSocket, "local-socket", "", "absolute local Unix listener path")
		flags.StringVar(&f.RemoteSocket, "remote-socket", "", "absolute remote Unix destination path")
		flags.IntVar(&f.Local, "local", 0, "local listener port")
		flags.IntVar(&f.Remote, "reverse", 0, "remote listener port")
		var target int
		flags.IntVar(&target, "remote", 0, "remote destination for a local listener")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		} else if flags.NArg() != 0 {
			return errors.New(usage)
		}
		set := map[string]bool{}
		flags.Visit(func(opt *flag.Flag) {
			set[opt.Name] = true
		})
		if set["local-socket"] {
			if set["local"] || set["remote"] || set["reverse"] || f.LocalSocket == "" || f.RemoteSocket == "" {
				return errors.New("use --local-socket and --remote-socket together without port flags")
			}
		} else if set["remote-socket"] {
			if !set["local"] || set["remote"] || set["reverse"] || f.RemoteSocket == "" {
				return errors.New("use --remote-socket with --local instead of --remote or --reverse")
			}
		} else if set["reverse"] {
			if set["remote"] {
				return errors.New("use --local for a reverse destination")
			}
			f.Reverse = true
			if !set["local"] {
				f.Local = f.Remote
			}
		} else if set["remote"] {
			f.Remote = target
		} else {
			f.Remote = f.Local
		}
		return a.edit(f, false)
	case "remove":
		if len(args) == 2 {
			return a.edit(forward{Name: args[1]}, true)
		}
	case "list":
		if len(args) != 1 {
			return errors.New(usage)
		}
		fs, err := a.read()
		if err != nil {
			return err
		}
		for _, f := range fs {
			fmt.Println(f)
		}
		return nil
	}
	return errors.New(usage)
}

const usage = `usage: tunneld add NAME --host HOST --local PORT [--remote PORT | --remote-socket PATH]
       tunneld add NAME --host HOST --reverse PORT [--local PORT]
       tunneld add NAME --host HOST --local-socket PATH --remote-socket PATH
       tunneld remove NAME | list | status | run HOST | logs HOST | restart HOST
       tunneld version | update [--check] [--version vX.Y.Z]`
