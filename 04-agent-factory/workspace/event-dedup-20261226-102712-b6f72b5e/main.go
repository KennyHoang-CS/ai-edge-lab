package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// maxLineSize caps the length of a single input line. A line longer than
// this is reported on stderr and skipped so one oversized line cannot abort
// the whole stream and lose every event after it.
const maxLineSize = 10 * 1024 * 1024

type Config struct {
	IDField     string
	TSField     string
	DedupField  string
}

func run(in io.Reader, out io.Writer, errOut io.Writer, cfg Config) error {
	reader := bufio.NewReaderSize(in, 256*1024)
	seen := make(map[string]bool)

	lineNum := 0
	for {
		lineNum++
		raw, tooLong, err := readLine(reader, maxLineSize)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if tooLong {
					fmt.Fprintf(errOut, "line %d: line exceeds buffer\n", lineNum)
				} else if raw != "" {
					if line := strings.TrimSpace(raw); line != "" {
						if perr := processLine(line, lineNum, out, errOut, cfg); perr != nil {
							return perr
						}
					}
				}
				return nil
			}
			return err
		}
		if tooLong {
			fmt.Fprintf(errOut, "line %d: line exceeds buffer\n", lineNum)
			continue
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if perr := processLine(line, lineNum, out, errOut, cfg); perr != nil {
			return perr
		}
	}
}

// readLine reads a single '\n'-terminated line, absorbing bufio.ErrBufferFull
// chunks so arbitrarily long lines are read in bounded memory. It reports
// tooLong when the line exceeds max bytes; the caller skips such lines.
func readLine(r *bufio.Reader, max int) (raw string, tooLong bool, err error) {
	var b strings.Builder
	for {
		part, perr := r.ReadSlice('\n')
		if !tooLong {
			b.Write(part)
			if b.Len() > max {
				tooLong = true
				b.Reset()
			}
		}
		if perr != nil {
			if perr == bufio.ErrBufferFull {
				continue
			}
			return b.String(), tooLong, perr
		}
		return b.String(), tooLong, nil
	}
}

func processLine(line string, lineNum int, out io.Writer, errOut io.Writer, cfg Config) error {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var event map[string]interface{}
	if err := dec.Decode(&event); err != nil {
		fmt.Fprintf(errOut, "line %d: invalid JSON: %v\n", lineNum, err)
		return nil
	}
	if dec.More() {
		fmt.Fprintf(errOut, "line %d: trailing data after JSON object\n", lineNum)
		return nil
	}

	id, ok := event[cfg.IDField].(string)
	if !ok {
		fmt.Fprintf(errOut, "line %d: missing or non-string %q field\n", lineNum, cfg.IDField)
		return nil
	}

	tsRaw, ok := event[cfg.TSField]
	if !ok {
		fmt.Fprintf(errOut, "line %d: missing %q field\n", lineNum, cfg.TSField)
		return nil
	}
	ts, ok := tsRaw.(json.Number)
	if !ok {
		fmt.Fprintf(errOut, "line %d: %q must be a number, got %T\n", lineNum, cfg.TSField, tsRaw)
		return nil
	}
	if _, intErr := ts.Int64(); intErr != nil {
		fmt.Fprintf(errOut, "line %d: %q must be an integer, got %q\n", lineNum, cfg.TSField, ts.String())
		return nil
	}

	v, present := event[cfg.DedupField]
	key, ok := dedupKey(v, present)
	if !ok {
		fmt.Fprintf(errOut, "line %d: missing %q field\n", lineNum, cfg.DedupField)
		return nil
	}
	if seen[key] {
		return nil
	}
	seen[key] = true

	// Emit the raw line unchanged: key order, escaping and formatting are
	// preserved exactly as received.
	fmt.Fprintln(out, line)
	return nil
}

// dedupKey produces a collision-resistant key from a decoded JSON value.
// Distinct JSON types encode to distinct strings ("1" vs 1, true vs "true",
// null vs missing), so different values can no longer collapse into one key
// and silently delete each other. present reports whether the field existed.
func dedupKey(v any, present bool) (string, bool) {
	if !present {
		return "", false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func main() {
	idField := flag.String("id-field", "id", "event ID field name (must be a string)")
	tsField := flag.String("ts-field", "timestamp", "event timestamp field name (integer seconds only; string-quoted values are rejected)")
	dedupField := flag.String("dedup-field", "id", "field used for deduplication (first event per key wins, regardless of timestamp; a missing field is reported on stderr and skipped, not collapsed onto other events)")
	flag.Parse()

	cfg := Config{
		IDField:     *idField,
		TSField:     *tsField,
		DedupField:  *dedupField,
	}
	if err := run(os.Stdin, os.Stdout, os.Stderr, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
