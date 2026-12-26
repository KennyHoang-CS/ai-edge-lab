package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Event represents a single deduplication input record.
type Event struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Data      string `json:"data,omitempty"`
}

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run reads JSON-lines events from stdin, deduplicates by event id (keeping the
// first occurrence), and writes the unique events to stdout in order.
// Timestamps must be integers; string-quoted timestamps are rejected.
func run(stdin io.Reader, stdout io.Writer) error {
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	writer := bufio.NewWriter(stdout)
	defer writer.Flush()

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if len(line) == 0 {
			continue
		}

		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return fmt.Errorf("line %d: invalid JSON: %w", lineNo, err)
		}

		tsRaw, ok := raw["timestamp"]
		if !ok {
			return fmt.Errorf("line %d: missing timestamp", lineNo)
		}
		var ts int64
		if err := json.Unmarshal(tsRaw, &ts); err != nil {
			return fmt.Errorf("line %d: timestamp must be an integer: %w", lineNo, err)
		}
		_ = ts

		var evt Event
		if err := json.Unmarshal([]byte(line), &evt); err != nil {
			return fmt.Errorf("line %d: %w", lineNo, err)
		}
		if evt.ID == "" {
			return fmt.Errorf("line %d: missing id", lineNo)
		}

		if seen[evt.ID] {
			continue
		}
		seen[evt.ID] = true

		out, err := json.Marshal(evt)
		if err != nil {
			return err
		}
		if _, err := writer.Write(out); err != nil {
			return err
		}
		if err := writer.WriteByte('\n'); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}
