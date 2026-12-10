package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"time"
)

// replayOptions are the `replay` flags.
type replayOptions struct {
	file    string
	batch   int
	limit   int
	lanes   int
	shuffle bool
	rate    time.Duration
}

// lane is one simulated PLC: every line for one machine_id, in file order.
type lane struct {
	name  string
	lines [][]byte
}

// batch is one NDJSON request body.
type batch struct {
	body  []byte
	lines int
}

// ingestResponse is the service's 200 body (design §6).
type ingestResponse struct {
	RequestID  string `json:"request_id"`
	Accepted   int    `json:"accepted"`
	Duplicates int    `json:"duplicates"`
	SoftFaults int    `json:"soft_faults"`
	Rejected   []struct {
		Line int    `json:"line"`
		XID  string `json:"xid"`
		Code string `json:"code"`
	} `json:"rejected"`
}

// replaySummary aggregates results across batches and lanes.
type replaySummary struct {
	Lines      int
	Batches    int
	Accepted   int
	Duplicates int
	SoftFaults int
	Rejected   int
	HTTPErrors int
	Elapsed    time.Duration
}

func (s *replaySummary) add(o replaySummary) {
	s.Lines += o.Lines
	s.Batches += o.Batches
	s.Accepted += o.Accepted
	s.Duplicates += o.Duplicates
	s.SoftFaults += o.SoftFaults
	s.Rejected += o.Rejected
	s.HTTPErrors += o.HTTPErrors
}

func (s replaySummary) write(w io.Writer) error {
	_, err := fmt.Fprintf(w,
		"lines sent:  %d\nbatches:     %d\naccepted:    %d\nduplicates:  %d\nsoft faults: %d\nrejected:    %d\nhttp errors: %d\nelapsed:     %s\n",
		s.Lines, s.Batches, s.Accepted, s.Duplicates, s.SoftFaults, s.Rejected, s.HTTPErrors, s.Elapsed.Round(time.Millisecond))
	return err
}

func runReplay(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs, g := newFlagSet("replay", stderr)
	var o replayOptions
	fs.StringVar(&o.file, "file", "", "NDJSON file to replay (required)")
	fs.IntVar(&o.batch, "batch", defaultBatchSize, "lines per request")
	fs.IntVar(&o.limit, "limit", 0, "send only the first N lines (0 = all)")
	fs.IntVar(&o.lanes, "lanes", 0, "max concurrent lanes (0 = one per lane)")
	fs.BoolVar(&o.shuffle, "shuffle", false, "randomise line order within each lane")
	fs.DurationVar(&o.rate, "rate", 0, "delay between batches within a lane, e.g. 200ms")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch {
	case o.file == "":
		return fmt.Errorf("%w: -file", errMissingFlag)
	case o.batch <= 0:
		return fmt.Errorf("%w: -batch must be positive", errInvalidFlag)
	case o.limit < 0, o.lanes < 0, o.rate < 0:
		return fmt.Errorf("%w: -limit, -lanes and -rate must not be negative", errInvalidFlag)
	}

	f, err := os.Open(o.file)
	if err != nil {
		return fmt.Errorf("open replay file: %w", err)
	}
	defer f.Close()
	lanes, err := readLanes(f, o.limit)
	if err != nil {
		return fmt.Errorf("read %s: %w", o.file, err)
	}

	log := slog.New(slog.NewTextHandler(stderr, nil))
	c := newClient(*g, stdout)
	c.runID = newID("run_")
	log.Info("replay_started", slog.String("run_id", c.runID))
	fmt.Fprintf(stderr, "run id:      %s\n", c.runID)
	sum := replay(ctx, c, lanes, o, log)
	if err := sum.write(stderr); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}
	if sum.HTTPErrors > 0 {
		return fmt.Errorf("%w: %d of %d", errReplayFailures, sum.HTTPErrors, sum.Batches)
	}
	return ctx.Err()
}

// readLanes groups non-blank lines by machine_id, keeping file order within
// each lane. Lines with a null, empty or unreadable machine_id go to the mes
// lane, so malformed lines still reach the service. Lanes are sorted by name.
func readLanes(r io.Reader, limit int) ([]lane, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxLineBytes)

	byName := map[string]*lane{}
	n := 0
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if limit > 0 && n == limit {
			break
		}
		n++

		name := laneName(line)
		l, ok := byName[name]
		if !ok {
			l = &lane{name: name}
			byName[name] = l
		}
		l.lines = append(l.lines, bytes.Clone(line))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	lanes := make([]lane, 0, len(byName))
	for _, l := range byName {
		lanes = append(lanes, *l)
	}
	slices.SortFunc(lanes, func(a, b lane) int { return cmp.Compare(a.name, b.name) })
	return lanes, nil
}

func laneName(line []byte) string {
	var probe struct {
		MachineID *string `json:"machine_id"`
	}
	if err := json.Unmarshal(line, &probe); err != nil || probe.MachineID == nil || *probe.MachineID == "" {
		return mesLane
	}
	return *probe.MachineID
}

// makeBatches splits lines into NDJSON bodies of at most size lines.
func makeBatches(lines [][]byte, size int) []batch {
	out := make([]batch, 0, (len(lines)+size-1)/size)
	for chunk := range slices.Chunk(lines, size) {
		var body bytes.Buffer
		for _, line := range chunk {
			body.Write(line)
			body.WriteByte('\n')
		}
		out = append(out, batch{body: body.Bytes(), lines: len(chunk)})
	}
	return out
}

// replay runs one goroutine per lane, at most o.lanes at a time (0 = all), and
// returns the combined summary.
func replay(ctx context.Context, c *client, lanes []lane, o replayOptions, log *slog.Logger) replaySummary {
	start := time.Now()
	parallel := o.lanes
	if parallel == 0 || parallel > len(lanes) {
		parallel = len(lanes)
	}

	sem := make(chan struct{}, max(parallel, 1))
	results := make([]replaySummary, len(lanes))
	var wg sync.WaitGroup
	for i, l := range lanes {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			results[i] = runLane(ctx, c, l, o, log)
		})
	}
	wg.Wait()

	var sum replaySummary
	for _, r := range results {
		sum.add(r)
	}
	sum.Elapsed = time.Since(start)
	return sum
}

// runLane posts one lane's batches in order and counts the outcomes. Failed
// batches are logged and counted, never retried.
func runLane(ctx context.Context, c *client, l lane, o replayOptions, log *slog.Logger) replaySummary {
	lines := l.lines
	if o.shuffle {
		lines = slices.Clone(lines)
		rand.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
	}

	var s replaySummary
	for i, b := range makeBatches(lines, o.batch) {
		if i > 0 && o.rate > 0 {
			select {
			case <-time.After(o.rate):
			case <-ctx.Done():
			}
		}
		if ctx.Err() != nil {
			break
		}

		s.Batches++
		s.Lines += b.lines
		resp, err := c.post(ctx, contentTypeNDJSON, b.body)
		if err != nil {
			s.HTTPErrors++
			log.WarnContext(ctx, "batch_failed", slog.String("lane", l.name), slog.Int("batch", i), slog.Any("error", err))
			continue
		}
		if c.dryRun {
			continue
		}

		var r ingestResponse
		if err := json.Unmarshal(resp, &r); err != nil {
			s.HTTPErrors++
			log.WarnContext(ctx, "batch_response_unreadable", slog.String("lane", l.name), slog.Int("batch", i), slog.Any("error", err))
			continue
		}
		s.Accepted += r.Accepted
		s.Duplicates += r.Duplicates
		s.SoftFaults += r.SoftFaults
		s.Rejected += len(r.Rejected)
	}
	return s
}
