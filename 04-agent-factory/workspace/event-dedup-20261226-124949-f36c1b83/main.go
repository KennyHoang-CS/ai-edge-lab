package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Process streams JSON lines from r, validates each record, and writes the
// first occurrence of each event_id (verbatim) to w in input order.
func Process(r io.Reader, w io.Writer) (valid, skipped, invalid int, err error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20) // ~1 MB max line
	seen := make(map[string]struct{})
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}

		var evt struct {
			EventID   json.RawMessage `json:"event_id"`
			Timestamp json.RawMessage `json:"timestamp"`
		}
		if err := json.Unmarshal([]byte(raw), &evt); err != nil {
			invalid++
			fmt.Fprintf(os.Stderr, "line %d: %v\n", lineNum, err)
			continue
		}

		eventID, ok := decodeString(evt.EventID)
		if !ok {
			invalid++
			fmt.Fprintf(os.Stderr, "line %d: event_id must be a string\n", lineNum)
			continue
		}
		if !isInteger(evt.Timestamp) {
			invalid++
			fmt.Fprintf(os.Stderr, "line %d: timestamp must be an integer\n", lineNum)
			continue
		}

		if _, dup := seen[eventID]; dup {
			skipped++
			continue
		}
		seen[eventID] = struct{}{}

		if _, err := io.WriteString(w, raw); err != nil {
			return valid, skipped, invalid, err
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return valid, skipped, invalid, err
		}
		valid++
	}
	if scanner.Err() != nil {
		return valid, skipped, invalid, scanner.Err()
	}
	return valid, skipped, invalid, nil
}

func decodeString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func isInteger(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return false
	}
	s := string(raw)
	if len(s) == 0 {
		return false
	}
	i := 0
	if s[0] == '-' {
		i = 1
		if i >= len(s) {
			return false
		}
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("go-event-dedup", flag.ContinueOnError)
	input := fs.String("i", "", "input file (default stdin)")
	output := fs.String("o", "", "output file (default stdout)")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	var r io.Reader = stdin
	if *input != "" {
		f, err := os.Open(*input)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer f.Close()
		r = f
	}

	var w io.Writer = stdout
	if *output != "" {
		f, err := os.Create(*output)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer f.Close()
		w = f
	}

	_, _, invalid, err := Process(r, w)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if invalid > 0 {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
