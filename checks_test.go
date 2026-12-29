package main

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)

func TestCheckDisk(t *testing.T) {
	ub := destination{ID: "1", Name: "ub"}
	tb := destination{ID: "2", Name: "tb", MountPoint: "/Volumes/tb"}
	ta := destination{ID: "3", Name: "ta", MountPoint: "/Volumes/ta"}
	tests := []struct {
		name    string
		dests   []destination
		ok      bool
		wantErr string
	}{
		{"none configured", nil, false, "no Time Machine destinations configured"},
		{"all disconnected", []destination{ub, {ID: "9", Name: "xb"}}, false, "disconnected: ub, xb"},
		{"one connected", []destination{ub, tb}, true, ""},
		{"multiple connected", []destination{tb, ta}, true, ""},
		{"unnamed uses ID", []destination{{ID: "abc-123"}}, false, "abc-123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := checkDisk(tt.dests)
			if r.OK != tt.ok {
				t.Fatalf("OK = %v, want %v (%+v)", r.OK, tt.ok, r)
			}
			if !strings.Contains(r.Err, tt.wantErr) {
				t.Errorf("Err = %q, want it to contain %q", r.Err, tt.wantErr)
			}
			if tt.ok && r.Err != "" {
				t.Errorf("Err = %q on success", r.Err)
			}
		})
	}
}

func TestCheckDiskLines(t *testing.T) {
	r := checkDisk([]destination{{Name: "ub"}, {Name: "tb", MountPoint: "/Volumes/tb"}})
	got := strings.Join(r.Lines, "|")
	if got != "Connected: tb|Disconnected: ub" {
		t.Errorf("Lines = %q", got)
	}
}

func TestCheckFreshness(t *testing.T) {
	ago := func(d time.Duration) []time.Time { return []time.Time{now.Add(-d)} }
	tests := []struct {
		name    string
		infos   []backupInfo
		ok      bool
		wantErr string
	}{
		{"no destinations", nil, false, "no completed Time Machine backup"},
		{"destination without completed backups", []backupInfo{{Name: "tb"}}, false, "no completed Time Machine backup"},
		{"recent backup", []backupInfo{{Name: "tb", Snapshots: ago(time.Hour)}}, true, ""},
		{"exactly at max age", []backupInfo{{Name: "tb", Snapshots: ago(24 * time.Hour)}}, true, ""},
		{"outdated", []backupInfo{{Name: "tb", Snapshots: ago(49*time.Hour + 28*time.Minute)}}, false, "tb"},
		{"recent backup on another (disconnected) destination", []backupInfo{
			{Name: "tb", Snapshots: ago(90 * 24 * time.Hour)},
			{Name: "ub", Snapshots: ago(2 * time.Hour)},
		}, true, ""},
		{"newest taken across unordered dates", []backupInfo{
			{Name: "ub", Snapshots: []time.Time{now.Add(-100 * time.Hour), now.Add(-3 * time.Hour), now.Add(-200 * time.Hour)}},
		}, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := checkFreshness(tt.infos, now, 24*time.Hour, "24h")
			if r.OK != tt.ok {
				t.Fatalf("OK = %v, want %v (%+v)", r.OK, tt.ok, r)
			}
			if !strings.Contains(r.Err, tt.wantErr) {
				t.Errorf("Err = %q, want it to contain %q", r.Err, tt.wantErr)
			}
		})
	}
}

func TestCheckFreshnessMessage(t *testing.T) {
	infos := []backupInfo{{Name: "tb", Snapshots: []time.Time{now.Add(-(49*time.Hour + 28*time.Minute))}}}
	r := checkFreshness(infos, now, 24*time.Hour, "24h")
	for _, want := range []string{"tb", "49h 28m", "maximum age 24h"} {
		if !strings.Contains(r.Err, want) {
			t.Errorf("Err %q missing %q", r.Err, want)
		}
	}
	if !strings.Contains(strings.Join(r.Lines, "\n"), "Age: 49h 28m") {
		t.Errorf("Lines = %q", r.Lines)
	}
}
