package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// Event is a validation-only view of a record.
type Event struct {
	EventID   string `json:"event_id"`
	Timestamp int64  `json:"timestamp"`
}

// Stats summarizes a Process run.
type Stats struct {
	Read       int
	Valid      int
	Unique     int
	Duplicates int
	Errors     int
}

// Deduper tracks seen event IDs; Keep returns true for first occurrence.
type Deduper struct {
	seen map[string]struct{}
}

func NewDeduper() *Deduper {
	return &Deduper{seen: make(map[string]struct{})}
}

func (d *Deduper) Keep(id string) bool {
	if _, ok := d.seen[id]; ok {
		return false
	}
	d.seen[id] = struct{}{}
	return true
}

// validateLine decodes raw into an Event, enforcing required fields and types.
func validateLine(raw []byte) (*Event, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if _, ok := m["event_id"]; !ok {
		return nil, errors.New("missing event_id")
	}
	if _, ok := m["timestamp"]; !ok {
		return nil, errors.New("missing timestamp")
	}
	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, err
	}
	if ev.EventID == "" {
		return nil, errors.New("empty event_id")
	}
	return &ev, nil
}

// Process streams lines from in, writes unique events to out, diagnostics to errOut.
func Process(in io.Reader, out io.Writer, errOut io.Writer) Stats {
	var stats Stats
	dedup := NewDeduper()
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20) // 1 MB max token
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		stats.Read++
		raw := scanner.Bytes()
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		ev, err := validateLine(raw)
		if err != nil {
			stats.Errors++
			fmt.Fprintf(errOut, "line %d: %v\n", lineNum, err)
			continue
		}
		stats.Valid++
		if !dedup.Keep(ev.EventID) {
			stats.Duplicates++
			continue
		}
		stats.Unique++
		fmt.Fprintln(out, string(raw))
	}
	return stats
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("go-event-dedup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	i := fs.String("i", "", "input file path")
	o := fs.String("o", "", "output file path")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		fs.Usage()
		return 2
	}
	if *o != "" && *i == "" {
		fmt.Fprintln(stderr, "error: -o requires -i")
		fs.Usage()
		return 2
	}

	var in io.Reader = stdin
	if *i != "" {
		f, err := os.Open(*i)
		if err != nil {
			fmt.Fprintf(stderr, "error: open input: %v\n", err)
			return 2
		}
		defer f.Close()
		in = f
	}

	var out io.Writer = stdout
	if *o != "" {
		f, err := os.Create(*o)
		if err != nil {
			fmt.Fprintf(stderr, "error: open output: %v\n", err)
			return 2
		}
		defer f.Close()
		out = f
	}

	outWriter := bufio.NewWriter(out)
	defer outWriter.Flush()
	errWriter := bufio.NewWriter(stderr)
	defer errWriter.Flush()

	stats := Process(in, outWriter, errWriter)
	if stats.Errors > 0 {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
