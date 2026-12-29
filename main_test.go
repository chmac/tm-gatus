package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeGatus struct {
	*httptest.Server
	mu    sync.Mutex
	posts map[string]string // endpoint -> raw query
}

// newFakeGatus records reports; statuses maps endpoint to a response status.
func newFakeGatus(t *testing.T, statuses map[string]int) *fakeGatus {
	g := &fakeGatus{posts: map[string]string{}}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/") // "", api, v1, endpoints, <name>, external
		g.mu.Lock()
		g.posts[parts[4]] = r.URL.RawQuery
		g.mu.Unlock()
		if s := statuses[parts[4]]; s != 0 {
			w.WriteHeader(s)
		}
	}))
	t.Cleanup(g.Close)
	return g
}

func writeConfig(t *testing.T, url string) string {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(strings.Replace(validConfig, "http://monitor:8080", url, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func healthy() sources {
	return sources{
		destinations: func(context.Context) ([]destination, error) {
			return []destination{{Name: "tb", MountPoint: "/Volumes/tb"}}, nil
		},
		backups: func(context.Context) ([]backupInfo, error) {
			return []backupInfo{{Name: "tb", Snapshots: []time.Time{now.Add(-time.Hour)}}}, nil
		},
		now: func() time.Time { return now },
	}
}

func TestRunHealthyReportsBoth(t *testing.T) {
	g := newFakeGatus(t, nil)
	var out, errb bytes.Buffer
	if code := run([]string{"--config", writeConfig(t, g.URL)}, &out, &errb, healthy()); code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errb.String())
	}
	if g.posts["backups_macbook-disk"] != "success=true" || g.posts["backups_macbook-freshness"] != "success=true" {
		t.Errorf("posts = %v", g.posts)
	}
}

func TestRunStaleBackupExitsOneAndIsReported(t *testing.T) {
	g := newFakeGatus(t, nil)
	src := healthy()
	src.backups = func(context.Context) ([]backupInfo, error) {
		return []backupInfo{{Name: "tb", Snapshots: []time.Time{now.Add(-49 * time.Hour)}}}, nil
	}
	var out, errb bytes.Buffer
	if code := run([]string{"--config", writeConfig(t, g.URL)}, &out, &errb, src); code != 1 {
		t.Fatalf("code = %d, stderr: %s", code, errb.String())
	}
	if g.posts["backups_macbook-disk"] != "success=true" {
		t.Errorf("disk report = %q", g.posts["backups_macbook-disk"])
	}
	if !strings.HasPrefix(g.posts["backups_macbook-freshness"], "error=") && !strings.Contains(g.posts["backups_macbook-freshness"], "success=false") {
		t.Errorf("freshness report = %q", g.posts["backups_macbook-freshness"])
	}
}

// With no destination mounted nothing is reported at all (not a failure, not
// even a freshness result); Gatus notices through its heartbeat timeout.
func TestRunNoMountedDestinationReportsNothing(t *testing.T) {
	cases := map[string][]destination{
		"all disconnected": {{Name: "ub"}, {Name: "tb"}},
		"none configured":  nil,
	}
	for name, dests := range cases {
		t.Run(name, func(t *testing.T) {
			g := newFakeGatus(t, nil)
			src := healthy()
			src.destinations = func(context.Context) ([]destination, error) { return dests, nil }
			// Even a stale backup must not be reported while nothing is mounted.
			src.backups = func(context.Context) ([]backupInfo, error) {
				return []backupInfo{{Name: "tb", Snapshots: []time.Time{now.Add(-1000 * time.Hour)}}}, nil
			}
			var out, errb bytes.Buffer
			if code := run([]string{"--config", writeConfig(t, g.URL)}, &out, &errb, src); code != 0 {
				t.Fatalf("code = %d, want 0; stderr: %s", code, errb.String())
			}
			if len(g.posts) != 0 {
				t.Errorf("reported to Gatus: %v", g.posts)
			}
			if !strings.Contains(out.String(), "nothing reported to Gatus") {
				t.Errorf("stdout:\n%s", out.String())
			}
		})
	}
}

func TestRunUnknownMountStateReportsNothing(t *testing.T) {
	g := newFakeGatus(t, nil)
	src := healthy()
	src.destinations = func(context.Context) ([]destination, error) { return nil, errors.New("tmutil failed") }
	var out, errb bytes.Buffer
	if code := run([]string{"--config", writeConfig(t, g.URL)}, &out, &errb, src); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if len(g.posts) != 0 {
		t.Errorf("reported to Gatus although mount state is unknown: %v", g.posts)
	}
}

func TestRunReportsIndependently(t *testing.T) {
	// The disk report is rejected; the freshness report must still be sent.
	g := newFakeGatus(t, map[string]int{"backups_macbook-disk": 500})
	var out, errb bytes.Buffer
	code := run([]string{"--config", writeConfig(t, g.URL)}, &out, &errb, healthy())
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if _, ok := g.posts["backups_macbook-freshness"]; !ok {
		t.Error("freshness was not reported after the disk report failed")
	}
	if strings.Contains(errb.String(), "secret") || !strings.Contains(errb.String(), "500") {
		t.Errorf("stderr: %s", errb.String())
	}
}

func TestRunCheckErrorIsNotReportedAndOtherStillIs(t *testing.T) {
	g := newFakeGatus(t, nil)
	src := healthy()
	src.backups = func(context.Context) ([]backupInfo, error) { return nil, errors.New("plist unreadable") }
	var out, errb bytes.Buffer
	if code := run([]string{"--config", writeConfig(t, g.URL)}, &out, &errb, src); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if _, ok := g.posts["backups_macbook-freshness"]; ok {
		t.Error("an undeterminable check must not be reported to Gatus")
	}
	if g.posts["backups_macbook-disk"] != "success=true" {
		t.Errorf("disk check should still be reported: %v", g.posts)
	}
}

func TestRunGatusUnreachable(t *testing.T) {
	g := newFakeGatus(t, nil)
	cfg := writeConfig(t, g.URL)
	g.Close()
	var out, errb bytes.Buffer
	if code := run([]string{"--config", cfg}, &out, &errb, healthy()); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if strings.Count(errb.String(), "ERROR") != 2 {
		t.Errorf("both reports should be attempted and fail:\n%s", errb.String())
	}
}

func TestRunDryRunMakesNoRequests(t *testing.T) {
	g := newFakeGatus(t, nil)
	var out, errb bytes.Buffer
	if code := run([]string{"--dry-run", "--config", writeConfig(t, g.URL)}, &out, &errb, healthy()); code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errb.String())
	}
	if len(g.posts) != 0 {
		t.Errorf("dry run made requests: %v", g.posts)
	}
	if !strings.Contains(out.String(), "Disk availability: OK\n  Connected: tb\n") {
		t.Errorf("stdout:\n%s", out.String())
	}
}

func TestRunConfigAndFlagErrors(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"--config", "/nonexistent.json"}, &out, &errb, healthy()); code != 2 {
		t.Errorf("missing config: code = %d", code)
	}
	if code := run([]string{"--bogus"}, &out, &errb, healthy()); code != 2 {
		t.Errorf("bad flag: code = %d", code)
	}
	if code := run([]string{"--help"}, &out, &errb, healthy()); code != 0 {
		t.Errorf("help: code = %d", code)
	}
	out.Reset()
	if code := run([]string{"--version"}, &out, &errb, healthy()); code != 0 || !strings.Contains(out.String(), "tm-gatus") {
		t.Errorf("version: code = %d, out = %q", code, out.String())
	}
}
