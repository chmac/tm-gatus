// tm-gatus checks macOS Time Machine health and reports it to Gatus external
// endpoints. It is stateless and strictly read-only.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

var version = "dev" // set with -ldflags "-X main.version=..."

var httpTimeout = 10 * time.Second

const execTimeout = 30 * time.Second

// sources are the inputs to the checks; tests replace them with fixtures.
type sources struct {
	destinations func(context.Context) ([]destination, error)
	backups      func(context.Context) ([]backupInfo, error)
	now          func() time.Time
}

type check struct {
	title, endpoint string
	res             result
	err             error // could not determine the result
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, sources{realDestinations, realBackups, time.Now}))
}

// run returns the exit code: 0 healthy, 1 a check failed, 2 a check could not
// be evaluated or reported (config, execution or reporting error; wins over 1).
func run(args []string, stdout, stderr io.Writer, src sources) int {
	fs := flag.NewFlagSet("tm-gatus", flag.ContinueOnError)
	fs.SetOutput(stderr)
	home, _ := os.UserHomeDir()
	cfgPath := fs.String("config", filepath.Join(home, ".config", "tm-gatus", "config.json"), "path to the JSON config file")
	dry := fs.Bool("dry-run", false, "run the checks and print results without contacting Gatus")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, "tm-gatus", version)
		return 0
	}

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "tm-gatus: config %s: %v\n", *cfgPath, err)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()

	// The two checks are independent: one failing to run doesn't affect the other.
	disk := check{title: "Disk availability", endpoint: cfg.Disk.Endpoint}
	if dests, err := src.destinations(ctx); err != nil {
		disk.err = err
	} else {
		disk.res = checkDisk(dests)
	}
	backup := check{title: "Backup freshness", endpoint: cfg.Backup.Endpoint}
	if infos, err := src.backups(ctx); err != nil {
		backup.err = err
	} else {
		backup.res = checkFreshness(infos, src.now(), cfg.Backup.maxAge, cfg.Backup.MaxAge)
	}

	code := 0
	client := &http.Client{Timeout: httpTimeout}
	for _, c := range []check{disk, backup} {
		if c.err != nil {
			fmt.Fprintf(stderr, "%s: ERROR: %v\n", c.title, c.err)
			code = 2
			continue
		}
		printResult(stdout, c)
		if !c.res.OK && code < 1 {
			code = 1
		}
		if *dry {
			continue
		}
		if err := report(context.Background(), client, cfg, c.endpoint, c.res); err != nil {
			fmt.Fprintf(stderr, "%s: ERROR: %v\n", c.title, err)
			code = 2
		}
	}
	return code
}

func printResult(w io.Writer, c check) {
	status := "OK"
	if !c.res.OK {
		status = "FAIL"
	}
	fmt.Fprintf(w, "%s: %s\n", c.title, status)
	for _, l := range c.res.Lines {
		fmt.Fprintf(w, "  %s\n", l)
	}
}
