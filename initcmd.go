package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
)

// prompter asks questions on a terminal (or any reader, for tests and piping).
type prompter struct {
	in   *bufio.Reader
	out  io.Writer
	hide func(on bool) // turns terminal echo off/on for secrets; nil when not a terminal
}

// ask re-asks until validate accepts the answer. An empty answer takes def.
func (p *prompter) ask(label, def string, validate func(string) error) (string, error) {
	for {
		if def != "" {
			fmt.Fprintf(p.out, "%s [%s]: ", label, def)
		} else {
			fmt.Fprintf(p.out, "%s: ", label)
		}
		line, err := p.in.ReadString('\n')
		line = strings.TrimSpace(line)
		if err != nil && line == "" {
			return "", errors.New("input ended before all questions were answered")
		}
		if line == "" {
			line = def
		}
		if verr := validate(line); verr != nil {
			fmt.Fprintf(p.out, "  %v\n", verr)
			continue
		}
		return line, nil
	}
}

// secret is ask without echoing what is typed. Echo is always restored,
// including on Ctrl-C.
func (p *prompter) secret(label string, validate func(string) error) (string, error) {
	if p.hide == nil {
		return p.ask(label, "", validate)
	}
	p.hide(true)
	done := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		select {
		case <-sig:
			p.hide(false)
			fmt.Fprintln(p.out)
			os.Exit(130)
		case <-done:
		}
	}()
	defer func() {
		close(done)
		signal.Stop(sig)
		p.hide(false)
		fmt.Fprintln(p.out)
	}()
	return p.ask(label, "", validate)
}

// ttyHider returns an echo toggle when f is a terminal, else nil.
func ttyHider(f *os.File) func(bool) {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	return func(on bool) {
		arg := "echo"
		if on {
			arg = "-echo"
		}
		c := exec.Command("stty", arg)
		c.Stdin = f
		_ = c.Run()
	}
}

// endpointDefaults suggests Gatus endpoint keys ("<group>_<name>") from the hostname.
func endpointDefaults(host string) (disk, backup string) {
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	host = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, host)
	if host == "" {
		host = "mac"
	}
	return "tm_" + host + "-connected", "tm_" + host + "-fresh"
}

func nonEmpty(s string) error {
	if s == "" {
		return errors.New("a value is required")
	}
	return nil
}

func validMaxAge(s string) error {
	_, err := checkMaxAge(s)
	return err
}

// runInit interactively creates the config file.
func runInit(args []string, in io.Reader, hide func(bool), stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tm-gatus init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", defaultConfigPath(), "where to write the config file")
	force := fs.Bool("force", false, "overwrite an existing config file")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if _, err := os.Stat(*path); err == nil && !*force {
		fmt.Fprintf(stderr, "tm-gatus: %s already exists (use --force to overwrite it)\n", *path)
		return 2
	}

	host, _ := os.Hostname()
	diskDef, backupDef := endpointDefaults(host)
	p := &prompter{in: bufio.NewReader(in), out: stdout, hide: hide}

	var c config
	var err error
	fmt.Fprintf(stdout, "Creating %s. Press Enter to accept a [default].\n\n", *path)
	if c.Gatus.URL, err = p.ask("Gatus base URL, without the /api path (e.g. http://monitor:8080)", "", func(s string) error {
		if s == "" {
			return errors.New("a value is required")
		}
		return checkURL(s)
	}); err == nil {
		c.Gatus.Token, err = p.secret("Gatus token (must be the token of both Gatus endpoints; input hidden)", nonEmpty)
	}
	if err == nil {
		c.Disk.Endpoint, err = p.ask("Disk availability endpoint", diskDef, nonEmpty)
	}
	if err == nil {
		c.Backup.Endpoint, err = p.ask("Backup freshness endpoint", backupDef, nonEmpty)
	}
	if err == nil {
		c.Backup.MaxAge, err = p.ask("Maximum backup age (e.g. 24h, 168h)", "24h", validMaxAge)
	}
	if err != nil {
		fmt.Fprintln(stderr, "tm-gatus: init:", err)
		return 2
	}

	data, err := json.MarshalIndent(&c, "", "  ")
	if err == nil {
		data = append(data, '\n')
		_, err = parseConfig(data) // never write a file we would then reject
	}
	if err == nil {
		err = writeConfigFile(*path, data, *force)
	}
	if err != nil {
		fmt.Fprintln(stderr, "tm-gatus: init:", err)
		return 2
	}
	fmt.Fprintf(stdout, "\nWrote %s\n\nNext steps:\n  tm-gatus --dry-run                 check what would be reported\n  tm-gatus install                   run it hourly\n", *path)
	return 0
}

// writeConfigFile writes the file readable by the owner only; it holds a token.
func writeConfigFile(path string, data []byte, force bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(path, 0o600) // --force keeps an existing file's old mode otherwise
}
