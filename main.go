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
	agent        func() (*agent, error) // launchd agent for install/disable
	stdin        io.Reader              // answers for init
	hide         func(bool)             // toggles terminal echo for init's token prompt (nil: don't)
}

type check struct {
	title, endpoint string
	res             result
	err             error // could not determine the result
}

func main() {
	src := sources{
		destinations: realDestinations,
		backups:      realBackups,
		now:          time.Now,
		agent:        newAgent,
		stdin:        os.Stdin,
		hide:         ttyHider(os.Stdin),
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, src))
}

const usage = `Usage:
  tm-gatus init [--config path] [--force] [--no-register] [--yes]
                                         create the config file if missing, then send an
                                         initial success to Gatus (safe to re-run)
  tm-gatus [--config path] [--dry-run]   run the checks and report to Gatus
  tm-gatus install [--config path]       install and enable the hourly launch agent
  tm-gatus disable                       disable and remove the launch agent
  tm-gatus --version

Flags:
`

// run returns the exit code: 0 healthy, 1 a check failed, 2 a check could not
// be evaluated or reported (config, execution or reporting error; wins over 1).
func run(args []string, stdout, stderr io.Writer, src sources) int {
	if len(args) > 0 && args[0] == "init" {
		return runInit(args[1:], src.stdin, src.hide, stdout, stderr)
	}
	if len(args) > 0 && (args[0] == "install" || args[0] == "disable") {
		a, err := src.agent()
		if err != nil {
			fmt.Fprintln(stderr, "tm-gatus:", err)
			return 2
		}
		if args[0] == "install" {
			return runInstall(args[1:], stdout, stderr, a)
		}
		return runDisable(stdout, stderr, a)
	}

	fs := flag.NewFlagSet("tm-gatus", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	cfgPath := fs.String("config", defaultConfigPath(), "path to the JSON config file")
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
		fmt.Fprintln(stderr, "tm-gatus:", configError(*cfgPath, err))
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

	// Nothing is reported while no destination is mounted (a laptop's backup
	// disk is often unplugged). Gatus notices the missing reports through the
	// endpoints' heartbeat timeout and remembers the last success itself.
	mounted := disk.err == nil && disk.res.OK

	code := 0
	client := &http.Client{Timeout: httpTimeout}
	for _, c := range []check{disk, backup} {
		if c.err != nil {
			fmt.Fprintf(stderr, "%s: ERROR: %v\n", c.title, c.err)
			code = 2
			continue
		}
		printResult(stdout, c)
		if !mounted {
			continue
		}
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
	switch {
	case disk.err != nil:
		fmt.Fprintln(stderr, "Nothing reported: could not tell whether a destination is mounted.")
	case !mounted:
		fmt.Fprintln(stdout, "\nNo destination is mounted: nothing reported to Gatus.")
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
