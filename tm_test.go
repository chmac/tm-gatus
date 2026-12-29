package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestParseDestinations(t *testing.T) {
	dests, err := parseDestinations(fixture(t, "destinations.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dests) != 2 {
		t.Fatalf("got %d destinations, want 2", len(dests))
	}
	if dests[0].Name != "ub" || dests[0].mounted() {
		t.Errorf("ub: got %+v, want disconnected", dests[0])
	}
	if dests[1].Name != "tb" || dests[1].MountPoint != "/Volumes/tb" {
		t.Errorf("tb: got %+v, want mounted at /Volumes/tb", dests[1])
	}
}

func TestParseDestinationsNone(t *testing.T) {
	dests, err := parseDestinations(fixture(t, "destinations_none.xml"))
	if err != nil || len(dests) != 0 {
		t.Fatalf("got %v, %v; want no destinations and no error", dests, err)
	}
}

func TestParseBackups(t *testing.T) {
	infos, err := parseBackups(fixture(t, "timemachine.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 {
		t.Fatalf("got %d destinations, want 2", len(infos))
	}
	// Only SnapshotDates count; AttemptDates (later) must be ignored.
	want := time.Date(2026, 11, 4, 7, 44, 29, 0, time.UTC)
	if got := infos[0].Snapshots[len(infos[0].Snapshots)-1]; !got.Equal(want) || infos[0].Name != "ub" {
		t.Errorf("ub: latest snapshot %v (%s), want %v", got, infos[0].Name, want)
	}
	if len(infos[1].Snapshots) != 2 || infos[1].Name != "tb" {
		t.Errorf("tb: got %+v", infos[1])
	}
}

func TestParseMalformed(t *testing.T) {
	cases := map[string]string{
		"truncated xml":       "",
		"not a plist":         "tmutil: something went wrong\n",
		"bad date":            `<plist><dict><key>Destinations</key><array><dict><key>SnapshotDates</key><array><date>yesterday</date></array></dict></array></dict></plist>`,
		"snapshot not a date": `<plist><dict><key>Destinations</key><array><dict><key>SnapshotDates</key><array><string>x</string></array></dict></array></dict></plist>`,
		"destinations wrong":  `<plist><dict><key>Destinations</key><string>x</string></dict></plist>`,
		"root not a dict":     `<plist><array/></plist>`,
	}
	for name, in := range cases {
		if _, err := parseBackups(strings.NewReader(in)); err == nil {
			t.Errorf("%s: parseBackups returned no error", name)
		}
		if _, err := parseDestinations(strings.NewReader(in)); err == nil && name != "bad date" && name != "snapshot not a date" {
			t.Errorf("%s: parseDestinations returned no error", name)
		}
	}
	if _, err := parseBackups(fixture(t, "malformed.xml")); err == nil {
		t.Error("truncated fixture: no error")
	}
}
