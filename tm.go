package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Both data sources are undocumented Apple interfaces; see README.
const (
	tmPrefsPath = "/Library/Preferences/com.apple.TimeMachine.plist"
	noDestsText = "No destinations configured"
)

// destination is a configured Time Machine destination from
// `tmutil destinationinfo -X`. MountPoint is only present while it is mounted.
type destination struct {
	ID, Name, MountPoint string
}

func (d destination) mounted() bool { return d.MountPoint != "" }

// backupInfo holds the completed backups (SnapshotDates) of one destination
// from the Time Machine preferences. AttemptDates is deliberately ignored.
type backupInfo struct {
	ID, Name  string
	Snapshots []time.Time
}

func realDestinations(ctx context.Context) ([]destination, error) {
	out, err := exec.CommandContext(ctx, "tmutil", "destinationinfo", "-X").Output()
	var stderr string
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		stderr = strings.TrimSpace(string(ee.Stderr))
	}
	if strings.Contains(stderr, noDestsText) || bytes.Contains(out, []byte(noDestsText)) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("tmutil destinationinfo: %w %s", err, stderr)
	}
	return parseDestinations(bytes.NewReader(out))
}

func realBackups(ctx context.Context) ([]backupInfo, error) {
	if _, err := os.Stat(tmPrefsPath); errors.Is(err, os.ErrNotExist) {
		return nil, nil // Time Machine never configured
	}
	out, err := exec.CommandContext(ctx, "plutil", "-convert", "xml1", "-o", "-", tmPrefsPath).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("plutil %s: %w %s", tmPrefsPath, err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("plutil %s: %w", tmPrefsPath, err)
	}
	return parseBackups(bytes.NewReader(out))
}

func parseDestinations(r io.Reader) ([]destination, error) {
	items, err := destinationList(r, "Destinations")
	if err != nil {
		return nil, err
	}
	var dests []destination
	for _, m := range items {
		dests = append(dests, destination{
			ID:         str(m, "ID"),
			Name:       str(m, "Name"),
			MountPoint: str(m, "MountPoint"),
		})
	}
	return dests, nil
}

func parseBackups(r io.Reader) ([]backupInfo, error) {
	items, err := destinationList(r, "Destinations")
	if err != nil {
		return nil, err
	}
	var infos []backupInfo
	for _, m := range items {
		bi := backupInfo{ID: str(m, "DestinationID"), Name: str(m, "LastKnownVolumeName")}
		dates, _ := m["SnapshotDates"].([]any)
		for _, v := range dates {
			t, ok := v.(time.Time)
			if !ok {
				return nil, fmt.Errorf("destination %q: SnapshotDates contains a non-date value", bi.Name)
			}
			bi.Snapshots = append(bi.Snapshots, t)
		}
		infos = append(infos, bi)
	}
	return infos, nil
}

// destinationList returns the dicts under the given top-level array key.
// A missing key means none are configured.
func destinationList(r io.Reader, key string) ([]map[string]any, error) {
	root, err := parsePlist(r)
	if err != nil {
		return nil, err
	}
	top, ok := root.(map[string]any)
	if !ok {
		return nil, errors.New("plist: root is not a dict")
	}
	raw, present := top[key]
	if !present {
		return nil, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("plist: %s is not an array", key)
	}
	var out []map[string]any
	for _, v := range arr {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("plist: %s entry is not a dict", key)
		}
		out = append(out, m)
	}
	return out, nil
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}
