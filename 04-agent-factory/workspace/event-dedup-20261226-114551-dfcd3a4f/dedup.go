package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
)

// maxLineSize is the maximum allowed length of a single input line.
// Longer lines are reported as errors rather than silently truncated.
const maxLineSize = 10 * 1024 * 1024 // 10 MiB

// diagWriter is the destination for per-line diagnostics. It defaults to
// os.Stderr so tests can capture output without touching process stderr.
var diagWriter io.Writer = os.Stderr

// validateLine checks a single trimmed JSON line and returns its event_id.
// A record is valid iff it is a JSON object with a non-empty string event_id
// and an integer timestamp that fits in int64.
func validateLine(line []byte) (string, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}

	idRaw, ok := raw["event_id"]
	if !ok || string(idRaw) == "null" {
		return "", fmt.Errorf("missing event_id")
	}
	var eventID string
	if err := json.Unmarshal(idRaw, &eventID); err != nil {
		return "", fmt.Errorf("event_id must be a string: %w", err)
	}
	if eventID == "" {
		return "", fmt.Errorf("event_id must be non-empty")
	}

	tsRaw, ok := raw["timestamp"]
	if !ok || string(tsRaw) == "null" {
		return "", fmt.Errorf("missing timestamp")
	}
	// A JSON number literal starts with '-' or a digit; a quoted string is the
	// wrong type even if its contents look numeric.
	if len(tsRaw) == 0 || (tsRaw[0] != '-' && (tsRaw[0] < '0' || tsRaw[0] > '9')) {
		return "", fmt.Errorf("timestamp must be a number")
	}
	var ts json.Number
	if err := json.Unmarshal(tsRaw, &ts); err != nil {
		return "", fmt.Errorf("timestamp must be a number: %w", err)
	}
	if _, err := strconv.ParseInt(string(ts), 10, 64); err != nil {
		return "", fmt.Errorf("timestamp must be an integer within int64 range: %w", err)
	}

	return eventID, nil
}

// run streams lines from r, validates and deduplicates them, and writes each
// unique valid event's original trimmed line to w. Per-line diagnostics go to
// diagWriter. It returns the count of line errors and any I/O error.
func run(r io.Reader, w io.Writer) (lineErrors int, err error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, maxLineSize), maxLineSize)
	seen := make(map[string]struct{})
	out := bufio.NewWriter(w)

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := bytes.TrimRight(scanner.Bytes(), "\r\n")
		if len(line) == 0 {
			continue
		}

		eventID, verr := validateLine(line)
		if verr != nil {
			fmt.Fprintf(diagWriter, "line %d: %s\n", lineNum, verr)
			lineErrors++
			continue
		}
		if _, dup := seen[eventID]; dup {
			continue
		}
		seen[eventID] = struct{}{}
		if _, err := out.Write(line); err != nil {
			return lineErrors, err
		}
		if err := out.WriteByte('\n'); err != nil {
			return lineErrors, err
		}
	}
	if err := scanner.Err(); err != nil {
		return lineErrors, err
	}
	if err := out.Flush(); err != nil {
		return lineErrors, err
	}
	return lineErrors, nil
}
