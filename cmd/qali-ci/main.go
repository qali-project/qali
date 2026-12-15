// Command qali-ci runs an optional test command and publishes its report.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/publisher"
)

func main() {
	summary, status := run(os.Args[1:])
	if err := json.NewEncoder(os.Stdout).Encode(summary); err != nil && summary.TestExit == nil {
		os.Exit(1)
	}
	os.Exit(status)
}

func run(args []string) (publisher.Summary, int) {
	flags := flag.NewFlagSet("qali-ci", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	report := flags.String("report", "", "report path")
	cfg := publisher.Config{URL: os.Getenv("QALI_URL"), Token: secret.New([]byte(os.Getenv("QALI_TOKEN")))}
	flags.StringVar(&cfg.Name, "name", "CI", "run name")
	flags.StringVar(&cfg.Format, "format", "junit", "junit or json")
	flags.StringVar(&cfg.Key, "key", "", "unique publication key")
	s := publisher.Summary{Version: 1}
	if err := flags.Parse(args); err != nil || *report == "" || (cfg.Format != "json" && cfg.Format != "junit") {
		_, _ = io.WriteString(os.Stderr, "Usage: qali-ci -report FILE [-format junit|json] [-name NAME] [-key KEY] [-- COMMAND ARGS...]\n")
		s.Error = "usage"
		return s, 2
	}
	if err := os.Unsetenv("QALI_TOKEN"); err != nil {
		s.Error = "environment"
		return s, 1
	}
	var exit *int
	if command := flags.Args(); len(command) > 0 {
		cmd := exec.CommandContext(context.Background(), command[0], command[1:]...) //nolint:gosec // user supplied argv, never derived from report data
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		status := 0
		if err := cmd.Run(); err != nil {
			var failure *exec.ExitError
			if !errors.As(err, &failure) {
				s.Error = "command_start"
				return s, 127
			}
			status = failure.ExitCode()
			if status < 0 {
				status = 1
			}
		}
		exit = &status
	}
	file, err := os.Open(*report) //nolint:gosec // local path explicitly supplied by the CLI user
	if err != nil {
		s.Error = "report_open"
	} else {
		defer func() { _ = file.Close() }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		s = publisher.Publish(ctx, cfg, file)
	}
	s.TestExit = exit
	if exit != nil {
		return s, *exit
	}
	if !s.Uploaded {
		return s, 1
	}
	return s, 0
}
