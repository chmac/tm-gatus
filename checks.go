package main

import (
	"fmt"
	"strings"
	"time"
)

// result is the outcome of one monitoring check. Lines are for humans,
// Err is the single-line message sent to Gatus on failure.
type result struct {
	OK    bool
	Lines []string
	Err   string
}

func checkDisk(dests []destination) result {
	if len(dests) == 0 {
		return result{Lines: []string{"No destinations configured"}, Err: "no Time Machine destinations configured"}
	}
	var connected, disconnected []string
	for _, d := range dests {
		if d.mounted() {
			connected = append(connected, label(d.Name, d.ID))
		} else {
			disconnected = append(disconnected, label(d.Name, d.ID))
		}
	}
	r := result{OK: len(connected) > 0}
	r.Lines = append(r.Lines, "Connected: "+orNone(connected))
	if len(disconnected) > 0 {
		r.Lines = append(r.Lines, "Disconnected: "+strings.Join(disconnected, ", "))
	}
	if !r.OK {
		r.Err = "no Time Machine destination is mounted (disconnected: " + strings.Join(disconnected, ", ") + ")"
	}
	return r
}

// checkFreshness looks at completed backups on all destinations, mounted or
// not. maxAgeText is the configured string, used for display.
func checkFreshness(infos []backupInfo, now time.Time, maxAge time.Duration, maxAgeText string) result {
	var latest time.Time
	var where string
	for _, bi := range infos {
		for _, t := range bi.Snapshots {
			if t.After(latest) {
				latest, where = t, label(bi.Name, bi.ID)
			}
		}
	}
	if latest.IsZero() {
		return result{Lines: []string{"No completed backups found"}, Err: "no completed Time Machine backup found"}
	}
	age := now.Sub(latest)
	when := latest.Local().Format("2006-01-02 15:04:05 MST")
	r := result{
		OK: age <= maxAge,
		Lines: []string{
			"Latest backup: " + when,
			"Destination: " + where,
			"Age: " + formatAge(age),
			"Maximum age: " + maxAgeText,
		},
	}
	if !r.OK {
		r.Err = fmt.Sprintf("latest backup on %s was %s (%s ago), maximum age %s", where, when, formatAge(age), maxAgeText)
	}
	return r
}

func formatAge(d time.Duration) string {
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}

func label(name, id string) string {
	if name != "" {
		return name
	}
	return id
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}
