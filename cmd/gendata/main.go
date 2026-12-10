// Command gendata builds the v2 dummy PLC dataset from manufacturing_events.jsonl:
// dataset.json shape, a cycle_start before every cycle_completed (one cycle at a
// time per machine), components, and simulated failure breakdowns.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("gendata_failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	inPath := flag.String("in", "manufacturing_events.jsonl", "source event file (original shape)")
	outPath := flag.String("out", "data/plc_events_v2.jsonl", "generated NDJSON")
	expPath := flag.String("expected", "data/plc_events_v2.expected.json", "totals the service should end up with")
	seed := flag.Int64("seed", 42, "seed for simulated failure breakdowns")
	faultsPath := flag.String("faults", "data/plc_faults.jsonl", "deliberately bad PLC lines for tracing (written with .expected.json)")
	masterPath := flag.String("master", "data/master_data.json", "master data (customers, parts, components) the lines refer to")
	flag.Parse()

	in, err := os.Open(*inPath)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	out, err := os.Create(*outPath)
	if err != nil {
		return err
	}
	fout, err := os.Create(*faultsPath)
	if err != nil {
		return err
	}
	exp, err := GenerateWithFaults(in, out, fout, *seed)
	if cerr := fout.Close(); err == nil {
		err = cerr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*expPath, append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("write expected: %w", err)
	}
	fb, err := json.MarshalIndent(exp.Faults, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(strings.TrimSuffix(*faultsPath, ".jsonl")+".expected.json", append(fb, '\n'), 0o644); err != nil {
		return fmt.Errorf("write fault expectations: %w", err)
	}
	mb, err := json.MarshalIndent(exp.Master, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*masterPath, append(mb, '\n'), 0o644); err != nil {
		return fmt.Errorf("write master data: %w", err)
	}
	log.Info("gendata_done", slog.String("out", *outPath), slog.Int("lines", exp.Lines), slog.Int("cycles", exp.Cycles),
		slog.Int("passed", exp.Passed), slog.Int("failed", exp.Failed),
		slog.Int("duplicate_lines", exp.DuplicateLines), slog.Int("conflict_lines", exp.ConflictLines))
	return nil
}
