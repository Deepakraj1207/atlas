// Command atlas is the ATLAS terminal application.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/deepakraj1207/atlas/internal/app"
	"github.com/deepakraj1207/atlas/internal/selftest"
)

// Set at build time by release builds:
//
//	-ldflags "-X main.version=0.1.0 -X main.commit=1a2b3c4 -X main.date=2026-11-13"
//
// Other builds fall back to the Git details Go records (see versionLine).
var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	configPath := flag.String("config", "", "path to the settings file (default: per-user config folder)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	runSelftest := flag.Bool("selftest", false, "run read-only checks against this computer and print a report (changes nothing)")
	reportPath := flag.String("report", "", "with -selftest: write the report to this file instead of the screen")
	runAutopilot := flag.Bool("autopilot", false, "run your scheduled tasks in the background, with no window (started when you sign in, if you turn that on in Scheduled Tasks)")
	restoreProfile := flag.Bool("restore-profile", false, "go back to the Normal profile if Gaming or Quiet was left on, and exit (Windows runs it once at sign-in after a profile turned the notifications off)")
	runJob := flag.String("run", "", "run one maintenance job without the interface and exit: scan, updates or tidy (they only read; used by scheduled jobs)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "ATLAS — understand and manage the software on this computer.")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Usage: atlas [flags]")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println(versionLine(version, commit, date, buildSettings()))
		return
	}

	if *runSelftest {
		var out io.Writer = os.Stdout
		if *reportPath != "" {
			f, err := os.Create(*reportPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, "Couldn't create the report file:", err)
				os.Exit(1)
			}
			defer f.Close()
			out = f
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		res, err := selftest.Run(ctx, out, version)
		if err != nil {
			fmt.Fprintln(os.Stderr, "The self-test couldn't finish:", err)
			os.Exit(1)
		}
		if *reportPath != "" {
			fmt.Printf("Self-test finished: %d passed, %d warnings, %d failed. Report: %s\n", res.Passed, res.Warnings, res.Failed, *reportPath)
		}
		return
	}

	if *restoreProfile {
		if err := app.RestoreProfile(app.Options{ConfigPath: *configPath, Version: version}); err != nil {
			fmt.Fprintln(os.Stderr, "The profile couldn't be undone:", err)
			os.Exit(1)
		}
		return
	}

	if *runAutopilot {
		if err := app.RunAutopilot(app.Options{ConfigPath: *configPath, Version: version}); err != nil {
			fmt.Fprintln(os.Stderr, "Scheduled tasks couldn't run:", err)
			os.Exit(1)
		}
		return
	}

	if *runJob != "" {
		if err := app.RunJob(app.Options{ConfigPath: *configPath, Version: version}, *runJob, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "The job couldn't finish:", err)
			os.Exit(1)
		}
		return
	}

	if err := app.Run(app.Options{ConfigPath: *configPath, Version: version}); err != nil {
		fmt.Fprintln(os.Stderr, "ATLAS could not start:", err)
		os.Exit(1)
	}
}
