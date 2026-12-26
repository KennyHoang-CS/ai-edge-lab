package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Event is a single input event with an integer timestamp.
type Event struct {
	ID        string      `json:"id"`
	Timestamp int64       `json:"timestamp"`
	Data      interface{} `json:"data,omitempty"`
}

// run reads JSON events from stdin, deduplicates by id (first occurrence wins,
// input order preserved), and writes the kept events as JSON lines to stdout.
// String-quoted timestamps are rejected because Timestamp is an int64.
func run(stdin io.Reader, stdout io.Writer) error {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	seen := make(map[string]struct{})
	var kept []Event
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return fmt.Errorf("line %d: %w", lineNo, err)
		}
		if ev.ID == "" {
			return fmt.Errorf("line %d: missing id", lineNo)
		}
		if _, dup := seen[ev.ID]; dup {
			continue
		}
		seen[ev.ID] = struct{}{}
		kept = append(kept, ev)
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	for _, ev := range kept {
		if err := enc.Encode(ev); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
