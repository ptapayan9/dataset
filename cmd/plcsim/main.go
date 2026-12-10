// Command plcsim simulates PLCs posting manufacturing events to the ingest
// service (POST /v1/plc/events). See README.md for examples.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"time"
)

// Process exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

const usage = `usage: plcsim <command> [flags]

commands:
  send     send one event
  cycle    send cycle_start + cycle_completed for one component run
  replay   stream an NDJSON file as concurrent PLC lanes
  master   load master data (customers, parts, components) from a JSON file

run "plcsim <command> -h" for flags`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(exitCode(err, slog.New(slog.NewTextHandler(os.Stderr, nil))))
}

// exitCode logs err once and maps it to a process exit code.
func exitCode(err error, log *slog.Logger) int {
	var se *statusError
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return exitOK
	case errors.As(err, &se):
		log.Error("request_failed", slog.Int("status", se.Status), slog.String("body", se.Body))
		return exitError
	case errors.Is(err, errUnknownCommand), errors.Is(err, errUnknownEventType),
		errors.Is(err, errMissingFlag), errors.Is(err, errInvalidFlag):
		log.Error("invalid_usage", slog.Any("error", err))
		return exitUsage
	default:
		log.Error("command_failed", slog.Any("error", err))
		return exitError
	}
}

// run executes one subcommand. Request bodies (dry-run) and service responses
// go to stdout; logs and the replay summary go to stderr.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return fmt.Errorf("%w: none given", errUnknownCommand)
	}
	switch args[0] {
	case "send":
		return runSend(ctx, args[1:], stdout, stderr)
	case "cycle":
		return runCycle(ctx, args[1:], stdout, stderr)
	case "master":
		return runMaster(ctx, args[1:], stdout, stderr)
	case "replay":
		return runReplay(ctx, args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		fmt.Fprintln(stderr, usage)
		return flag.ErrHelp
	default:
		fmt.Fprintln(stderr, usage)
		return fmt.Errorf("%w: %q", errUnknownCommand, args[0])
	}
}

// globalFlags are accepted by every subcommand.
type globalFlags struct {
	url     string
	token   string
	timeout time.Duration
	dryRun  bool
}

func newFlagSet(name string, stderr io.Writer) (*flag.FlagSet, *globalFlags) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	g := &globalFlags{}
	fs.StringVar(&g.url, "url", defaultURL, "ingest service base URL")
	fs.StringVar(&g.token, "token", os.Getenv(tokenEnv), "ingest token, sent as a bearer token (default $"+tokenEnv+")")
	fs.DurationVar(&g.timeout, "timeout", defaultTimeout, "per-request timeout")
	fs.BoolVar(&g.dryRun, "dry-run", false, "print request bodies instead of sending them")
	return fs, g
}

func runSend(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs, g := newFlagSet("send", stderr)
	var o sendOptions
	fs.StringVar(&o.eventType, "type", "", "event type (one of the 15 registered types)")
	fs.StringVar(&o.xid, "xid", "", "event id (default: generated evt_<random>)")
	fs.StringVar(&o.job, "job", "", "job_id (required)")
	fs.StringVar(&o.part, "part", "", "part_id")
	fs.StringVar(&o.customer, "customer", "", "customer_id")
	fs.StringVar(&o.machine, "machine", "", "machine_id (empty sends null)")
	fs.StringVar(&o.material, "material", "", "material")
	fs.Float64Var(&o.qty, "qty", 0, "quantity (may be decimal)")
	fs.StringVar(&o.actor, "actor", "", "actor_id (default: machine, else admin)")
	fs.StringVar(&o.meta, "meta", "", `metadata as a JSON object, e.g. '{"tool_id":"tool_25"}'`)
	fs.StringVar(&o.time, "time", "", "event timestamp, RFC 3339 (default: now)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ev, err := buildEvent(o, time.Now())
	if err != nil {
		return err
	}
	return postEvent(ctx, newClient(*g, stdout), ev, stdout)
}

func runCycle(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs, g := newFlagSet("cycle", stderr)
	var o cycleOptions
	fs.StringVar(&o.job, "job", "", "job_id (required)")
	fs.StringVar(&o.part, "part", "", "part_id")
	fs.StringVar(&o.machine, "machine", "", "machine_id (empty sends null)")
	fs.StringVar(&o.component, "component", "", "component_id, e.g. part_1020-c03 (required)")
	fs.DurationVar(&o.duration, "duration", defaultCycleDuration, "cycle duration; completion is now, start is now minus this")
	fs.Float64Var(&o.qty, "qty", 0, "quantity reported on cycle_completed")
	fs.BoolVar(&o.reverse, "reverse", false, "send cycle_completed before cycle_start")
	if err := fs.Parse(args); err != nil {
		return err
	}

	events, err := buildCycle(o, time.Now())
	if err != nil {
		return err
	}
	c := newClient(*g, stdout)
	for _, ev := range events {
		if err := postEvent(ctx, c, ev, stdout); err != nil {
			return fmt.Errorf("%s %s: %w", ev.EventType, ev.XID, err)
		}
	}
	return nil
}

// postEvent sends one event as application/json and prints the response.
func postEvent(ctx context.Context, c *client, ev Event, stdout io.Writer) error {
	body, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	resp, err := c.post(ctx, contentTypeJSON, body)
	if err != nil {
		return err
	}
	if len(resp) == 0 { // dry run, or a 2xx with no body
		return nil
	}
	if _, err := stdout.Write(withNewline(resp)); err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return nil
}

// runMaster posts a master-data file (gendata writes data/master_data.json).
func runMaster(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs, g := newFlagSet("master", stderr)
	file := fs.String("file", "data/master_data.json", "master data JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	body, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("%w: %v", errInvalidFlag, err)
	}
	c := newClient(*g, stdout)
	c.endpoint = strings.TrimRight(g.url, "/") + masterPath
	resp, err := c.post(ctx, "application/json", body)
	if err != nil {
		return err
	}
	_, err = stdout.Write(withNewline(resp))
	return err
}
