package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Event is a single deduplicated event read from stdin as newline-delimited JSON.
type Event struct {
	ID        string         `json:"id"`
	Timestamp int64          `json:"timestamp"`
	Type      string         `json:"type"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// run reads newline-delimited JSON events from stdin, validates each event
// (timestamp must be a JSON number, never a string), deduplicates by id
// keeping the first occurrence, and writes the surviving events to stdout as
// newline-delimited JSON.
func run(stdin io.Reader, stdout, stderr io.Writer, args []string) error {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	seen := make(map[string]bool)
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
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
		if err := enc.Encode(evt); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

func main() {
	if err := run(os.Stdin, os.Stdout, os.Stderr, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
