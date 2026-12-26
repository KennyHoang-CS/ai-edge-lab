package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// validate parses a single JSON line and returns its event_id if the record is
// valid: a JSON object with a non-empty string event_id and an integral
// timestamp. Otherwise it returns an empty string and false.
func validate(line string) (string, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return "", false
	}
	var eventID string
	if v, ok := raw["event_id"]; ok {
		if err := json.Unmarshal(v, &eventID); err != nil {
			return "", false
		}
	} else {
		return "", false
	}
	if eventID == "" {
		return "", false
	}
	var ts json.Number
	if v, ok := raw["timestamp"]; ok {
		if err := json.Unmarshal(v, &ts); err != nil {
			return "", false
		}
	} else {
		return "", false
	}
	if !isIntegralNumber(string(ts)) {
		return "", false
	}
	return eventID, true
}

// isIntegralNumber reports whether the JSON number string s is an integer
// (accepting plain ints and integral exponential forms like 1.7e9).
func isIntegralNumber(s string) bool {
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return false
	}
	return math.Trunc(f) == f && !math.IsInf(f, 0)
}

// run processes newline-delimited JSON events from in, writes unique events
// (first occurrence by event_id, original order preserved) to out, and writes
// diagnostics to errOut. It returns 0 on success, 1 if any line was invalid.
func run(in io.Reader, out io.Writer, errOut io.Writer) int {
	scanner := bufio.NewScanner(in)
	seen := make(map[string]struct{})
	hadError := false
	writer := bufio.NewWriter(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		eventID, ok := validate(line)
		if !ok {
			fmt.Fprintf(errOut, "invalid event: %s\n", line)
			hadError = true
			continue
		}
		if _, dup := seen[eventID]; dup {
			continue
		}
		seen[eventID] = struct{}{}
		fmt.Fprintln(writer, line)
	}

	if err := writer.Flush(); err != nil {
		fmt.Fprintf(errOut, "error writing output: %v\n", err)
		return 1
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(errOut, "error reading input: %v\n", err)
		return 1
	}
	if hadError {
		return 1
	}
	return 0
}

func main() {
	inputFile := flag.String("i", "", "read from file instead of stdin")
	outputFile := flag.String("o", "", "write to file instead of stdout")
	flag.Parse()

	var in io.Reader = os.Stdin
	if *inputFile != "" {
		f, err := os.Open(*inputFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error opening input: %v\n", err)
			os.Exit(1)
		}
		defer f.Close()
		in = f
	}

	var out io.Writer = os.Stdout
	if *outputFile != "" {
		f, err := os.Create(*outputFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error opening output: %v\n", err)
			os.Exit(1)
		}
		defer f.Close()
		out = f
	}

	os.Exit(run(in, out, os.Stderr))
}
