package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func initPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "sub", "config.json")
}

func TestInitWritesValidConfig(t *testing.T) {
	path := initPath(t)
	var out, errb bytes.Buffer
	in := strings.NewReader("http://monitor:8080\nsecret-token\nbackups_x-disk\n\n48h\n")
	if code := runInit([]string{"--config", path}, in, nil, &out, &errb); code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errb.String())
	}
	c, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Gatus.Token != "secret-token" || c.Disk.Endpoint != "backups_x-disk" || c.Backup.MaxAge != "48h" {
		t.Errorf("config = %+v", c)
	}
	// A blank answer takes the hostname-derived default.
	if !strings.HasPrefix(c.Backup.Endpoint, "tm_") || !strings.HasSuffix(c.Backup.Endpoint, "-fresh") {
		t.Errorf("backup endpoint default = %q", c.Backup.Endpoint)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(path)); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, want 0700", fi.Mode().Perm())
	}
	if strings.Contains(out.String()+errb.String(), "secret-token") {
		t.Error("token was echoed")
	}
}

func TestInitReasksOnInvalidAnswers(t *testing.T) {
	path := initPath(t)
	var out, errb bytes.Buffer
	// bad URL, empty token, bad duration, negative duration; then good ones
	in := strings.NewReader("monitor\nhttp://m/api/v1/endpoints/x/external\nhttps://m.example\n\ntok\n\n\n1 day\n-1h\n24h\n")
	if code := runInit([]string{"--config", path}, in, nil, &out, &errb); code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errb.String())
	}
	for _, want := range []string{"must be an http(s) URL", "base URL only", "a value is required", "must be positive"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
	if c, err := loadConfig(path); err != nil || c.Gatus.URL != "https://m.example" || c.Backup.MaxAge != "24h" {
		t.Errorf("config = %+v, err = %v", c, err)
	}
}

func TestInitRefusesToOverwriteWithoutForce(t *testing.T) {
	path := initPath(t)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("keep me"), 0o644)
	var out, errb bytes.Buffer

	if code := runInit([]string{"--config", path}, strings.NewReader(""), nil, &out, &errb); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if b, _ := os.ReadFile(path); string(b) != "keep me" || !strings.Contains(errb.String(), "--force") {
		t.Errorf("file = %q, stderr = %q", b, errb.String())
	}

	in := strings.NewReader("http://monitor:8080\ntok\n\n\n\n")
	if code := runInit([]string{"--force", "--config", path}, in, nil, &out, &errb); code != 0 {
		t.Fatalf("force: code = %d, stderr: %s", code, errb.String())
	}
	if _, err := loadConfig(path); err != nil {
		t.Errorf("overwritten config invalid: %v", err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode after --force = %v, want 0600", fi.Mode().Perm())
	}
}

func TestInitInputEndsEarlyWritesNothing(t *testing.T) {
	path := initPath(t)
	var out, errb bytes.Buffer
	if code := runInit([]string{"--config", path}, strings.NewReader("http://monitor:8080\n"), nil, &out, &errb); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("config written from incomplete answers")
	}
	if !strings.Contains(errb.String(), "input ended") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestInitHidesAndRestoresEcho(t *testing.T) {
	var states []bool
	hide := func(on bool) { states = append(states, on) }
	var out, errb bytes.Buffer
	in := strings.NewReader("http://monitor:8080\ntok\n\n\n\n")
	if code := runInit([]string{"--config", initPath(t)}, in, hide, &out, &errb); code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errb.String())
	}
	if len(states) != 2 || !states[0] || states[1] {
		t.Errorf("echo toggles = %v, want [true false]", states)
	}
}

func TestRunDispatchesInit(t *testing.T) {
	src := healthy()
	src.stdin = strings.NewReader("http://monitor:8080\ntok\n\n\n\n")
	var out, errb bytes.Buffer
	if code := run([]string{"init", "--config", initPath(t)}, &out, &errb, src); code != 0 {
		t.Errorf("code = %d, stderr: %s", code, errb.String())
	}
}

func TestEndpointDefaults(t *testing.T) {
	for host, want := range map[string]string{
		"MacBook-Pro.local": "tm_macbook-pro-connected",
		"Callum's Mac":      "tm_callum-s-mac-connected",
		"":                  "tm_mac-connected",
	} {
		if got, _ := endpointDefaults(host); got != want {
			t.Errorf("endpointDefaults(%q) disk = %q, want %q", host, got, want)
		}
	}
}
