package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testAgent(t *testing.T) (*agent, *[]string) {
	t.Helper()
	var calls []string
	return &agent{
		exe:  "/usr/local/bin/tm-gatus",
		home: t.TempDir(),
		uid:  501,
		launchd: func(args ...string) error {
			calls = append(calls, strings.Join(args, " "))
			return nil
		},
	}, &calls
}

func TestAgentPlistParses(t *testing.T) {
	a, _ := testAgent(t)
	a.exe = "/opt/a&b/tm-gatus" // must be XML-escaped
	v, err := parsePlist(bytes.NewReader(a.plist("/etc/tm <gatus>.json")))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	if m["Label"] != agentLabel || m["StartInterval"] != int64(3600) || m["RunAtLoad"] != true {
		t.Errorf("plist = %v", m)
	}
	args := m["ProgramArguments"].([]any)
	if len(args) != 3 || args[0] != "/opt/a&b/tm-gatus" || args[1] != "--config" || args[2] != "/etc/tm <gatus>.json" {
		t.Errorf("ProgramArguments = %v", args)
	}
	if m["StandardOutPath"] != filepath.Join(a.home, "Library", "Logs", "tm-gatus.log") {
		t.Errorf("StandardOutPath = %v", m["StandardOutPath"])
	}
}

func TestAgentPlistDefaultConfigOmitsFlag(t *testing.T) {
	a, _ := testAgent(t)
	v, _ := parsePlist(bytes.NewReader(a.plist("")))
	if args := v.(map[string]any)["ProgramArguments"].([]any); len(args) != 1 {
		t.Errorf("ProgramArguments = %v", args)
	}
}

func TestInstallAndDisable(t *testing.T) {
	a, calls := testAgent(t)
	cfg := writeConfig(t, "http://monitor:8080")
	var out, errb bytes.Buffer

	if code := runInstall([]string{"--config", cfg}, &out, &errb, a); code != 0 {
		t.Fatalf("install code = %d, stderr: %s", code, errb.String())
	}
	if _, err := os.Stat(a.plistPath()); err != nil {
		t.Fatalf("plist not written: %v", err)
	}
	want := []string{
		"bootout gui/501/" + agentLabel,
		"enable gui/501/" + agentLabel,
		"bootstrap gui/501 " + a.plistPath(),
	}
	if strings.Join(*calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("launchctl calls:\n%s\nwant:\n%s", strings.Join(*calls, "\n"), strings.Join(want, "\n"))
	}

	*calls = nil
	if code := runDisable(&out, &errb, a); code != 0 {
		t.Fatalf("disable code = %d, stderr: %s", code, errb.String())
	}
	if _, err := os.Stat(a.plistPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("plist should be removed, stat err = %v", err)
	}
	if len(*calls) != 1 || (*calls)[0] != "bootout gui/501/"+agentLabel {
		t.Errorf("calls = %v", *calls)
	}
	// Disabling twice is fine.
	if code := runDisable(&out, &errb, a); code != 0 {
		t.Errorf("second disable code = %d", code)
	}
}

func TestInstallRefusesBadConfig(t *testing.T) {
	a, calls := testAgent(t)
	var out, errb bytes.Buffer
	if code := runInstall([]string{"--config", "/nonexistent.json"}, &out, &errb, a); code != 2 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(errb.String(), "not found") || len(*calls) != 0 {
		t.Errorf("stderr = %q, calls = %v", errb.String(), *calls)
	}
	if _, err := os.Stat(a.plistPath()); err == nil {
		t.Error("plist written despite bad config")
	}
}

func TestInstallLaunchctlFailure(t *testing.T) {
	a, _ := testAgent(t)
	a.launchd = func(args ...string) error {
		if args[0] == "bootstrap" {
			return errors.New("no GUI session")
		}
		return nil
	}
	var out, errb bytes.Buffer
	if code := runInstall([]string{"--config", writeConfig(t, "http://monitor:8080")}, &out, &errb, a); code != 2 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(errb.String(), "no GUI session") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestRunDispatchesCommands(t *testing.T) {
	a, calls := testAgent(t)
	src := healthy()
	src.agent = func() (*agent, error) { return a, nil }
	var out, errb bytes.Buffer
	if code := run([]string{"disable"}, &out, &errb, src); code != 0 || len(*calls) != 1 {
		t.Errorf("code = %d, calls = %v", code, *calls)
	}
}

func TestMissingConfigMessageIsHelpful(t *testing.T) {
	var out, errb bytes.Buffer
	run([]string{"--config", "/nonexistent.json"}, &out, &errb, healthy())
	if got := errb.String(); strings.Count(got, "/nonexistent.json") != 1 || !strings.Contains(got, "config.example.json") {
		t.Errorf("stderr = %q", got)
	}
}
