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

type rawEvent struct {
	EventID   *string `json:"event_id"`
	Timestamp *int64  `json:"timestamp"`
}

// process reads newline-delimited JSON from in, validates and deduplicates
// events by event_id (first occurrence wins), and writes each valid unique
// event as one line to out. Per-line problems are reported to errOut with
// 1-based line numbers. Returns nil if every non-blank line was valid.
func process(in io.Reader, out io.Writer, errOut io.Writer) error {
	reader := bufio.NewReader(in)
	seen := make(map[string]struct{})
	badCount := 0
	lineNum := 0
	for {
		lineNum++
		raw, err := reader.ReadString('\n')
		if len(raw) > 0 {
			trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
			if trimmed != "" {
				eventID, verr := validateLine([]byte(trimmed))
				if verr != nil {
					fmt.Fprintf(errOut, "line %d: %v\n", lineNum, verr)
					badCount++
				} else if _, dup := seen[eventID]; dup {
					// skip silently
				} else {
					seen[eventID] = struct{}{}
					if _, werr := fmt.Fprint(out, trimmed); werr != nil {
						return fmt.Errorf("write output: %w", werr)
					}
					if _, werr := fmt.Fprint(out, "\n"); werr != nil {
						return fmt.Errorf("write output: %w", werr)
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("read input: %w", err)
		}
	}
	if badCount > 0 {
		return fmt.Errorf("%d invalid line(s)", badCount)
	}
	return nil
}

func validateLine(data []byte) (string, error) {
	var raw rawEvent
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", err
	}
	if raw.EventID == nil {
		return "", errors.New("missing required field: event_id")
	}
	if *raw.EventID == "" {
		return "", errors.New("empty event_id")
	}
	if raw.Timestamp == nil {
		return "", errors.New("missing required field: timestamp")
	}
	return *raw.EventID, nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("go-event-dedup", flag.ContinueOnError)
	inputFile := fs.String("i", "", "input file (default: stdin)")
	outputFile := fs.String("o", "", "output file (default: stdout)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: go-event-dedup [-i input] [-o output]\n")
	}
	if err := fs.Parse(args); err != nil {
		fs.Usage()
		return 1
	}

	var in io.Reader = stdin
	if *inputFile != "" {
		f, err := os.Open(*inputFile)
		if err != nil {
			fmt.Fprintf(stderr, "error: open input %q: %v\n", *inputFile, err)
			return 1
		}
		defer f.Close()
		in = f
	}

	var outFile *os.File
	var out io.Writer = stdout
	if *outputFile != "" {
		f, err := os.Create(*outputFile)
		if err != nil {
			fmt.Fprintf(stderr, "error: create output %q: %v\n", *outputFile, err)
			return 1
		}
		outFile = f
		out = f
	}

	bufOut := bufio.NewWriter(out)
	procErr := process(in, bufOut, stderr)
	flushErr := bufOut.Flush()
	if outFile != nil {
		if closeErr := outFile.Close(); closeErr != nil && flushErr == nil {
			flushErr = closeErr
		}
	}
	var err error
	switch {
	case procErr != nil:
		err = procErr
	case flushErr != nil:
		err = flushErr
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
