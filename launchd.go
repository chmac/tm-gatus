package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const agentLabel = "com.chmac.tm-gatus"

// agent manages the per-user launchd agent that runs tm-gatus hourly.
type agent struct {
	exe     string                     // absolute path of the tm-gatus binary
	home    string                     // user's home directory
	uid     int                        // for the gui/<uid> launchd domain
	launchd func(args ...string) error // runs launchctl
}

func newAgent() (*agent, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &agent{exe: exe, home: home, uid: os.Getuid(), launchd: launchctl}, nil
}

func launchctl(args ...string) error {
	out, err := exec.Command("launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (a *agent) plistPath() string {
	return filepath.Join(a.home, "Library", "LaunchAgents", agentLabel+".plist")
}

func (a *agent) logPath() string { return filepath.Join(a.home, "Library", "Logs", "tm-gatus.log") }

func (a *agent) target() string { return fmt.Sprintf("gui/%d/%s", a.uid, agentLabel) }

// plist renders the LaunchAgent definition. configPath is passed through only
// when it isn't the default.
func (a *agent) plist(configPath string) []byte {
	args := []string{a.exe}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + agentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, s := range args {
		b.WriteString("\t\t<string>" + xmlEscape(s) + "</string>\n")
	}
	b.WriteString(`	</array>
	<key>StartInterval</key>
	<integer>3600</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardOutPath</key>
	<string>` + xmlEscape(a.logPath()) + `</string>
	<key>StandardErrorPath</key>
	<string>` + xmlEscape(a.logPath()) + `</string>
</dict>
</plist>
`)
	return b.Bytes()
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// install writes the agent plist and (re)loads it. It runs once straight away
// (RunAtLoad), then hourly.
func (a *agent) install(configPath string, stdout io.Writer) error {
	if err := os.MkdirAll(filepath.Dir(a.plistPath()), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.logPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(a.plistPath(), a.plist(configPath), 0o644); err != nil {
		return err
	}
	_ = a.launchd("bootout", a.target()) // replace any loaded copy; fine if none
	if err := a.launchd("enable", a.target()); err != nil {
		return err
	}
	if err := a.launchd("bootstrap", fmt.Sprintf("gui/%d", a.uid), a.plistPath()); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Installed and enabled %s\n  agent: %s\n  runs:  now, then hourly\n  log:   %s\n", agentLabel, a.plistPath(), a.logPath())
	return nil
}

// disable unloads the agent and removes its plist. Safe to repeat.
func (a *agent) disable(stdout io.Writer) error {
	_ = a.launchd("bootout", a.target()) // not loaded is fine
	err := os.Remove(a.plistPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fmt.Fprintf(stdout, "Disabled and removed %s\n", agentLabel)
	return nil
}

func runInstall(args []string, stdout, stderr io.Writer, a *agent) int {
	fs := flag.NewFlagSet("tm-gatus install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "config file the agent should use (default ~/.config/tm-gatus/config.json)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	// Refuse to install an agent that would fail every hour.
	checked := *cfgPath
	if checked == "" {
		checked = defaultConfigPath()
	} else if abs, err := filepath.Abs(checked); err == nil {
		checked, *cfgPath = abs, abs
	}
	if _, err := loadConfig(checked); err != nil {
		fmt.Fprintln(stderr, "tm-gatus:", configError(checked, err))
		return 2
	}
	if err := a.install(*cfgPath, stdout); err != nil {
		fmt.Fprintln(stderr, "tm-gatus: install:", err)
		return 2
	}
	return 0
}

func runDisable(stdout, stderr io.Writer, a *agent) int {
	if err := a.disable(stdout); err != nil {
		fmt.Fprintln(stderr, "tm-gatus: disable:", err)
		return 2
	}
	return 0
}
