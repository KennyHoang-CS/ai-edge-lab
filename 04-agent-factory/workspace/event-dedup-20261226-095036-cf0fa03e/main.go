package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(stdin io.Reader, stdout, stderr io.Writer) error {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	seen := make(map[string]bool)
	writer := bufio.NewWriter(stdout)
	defer writer.Flush()

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return fmt.Errorf("line %d: invalid JSON: %w", lineNum, err)
		}

		idRaw, ok := raw["id"]
		if !ok || len(idRaw) == 0 {
			return fmt.Errorf("line %d: missing id", lineNum)
		}
		var id string
		if err := json.Unmarshal(idRaw, &id); err != nil {
			return fmt.Errorf("line %d: invalid id: %w", lineNum, err)
		}

		tsRaw, ok := raw["timestamp"]
		if !ok || len(tsRaw) == 0 {
			return fmt.Errorf("line %d: missing timestamp", lineNum)
		}
		if len(tsRaw) > 0 && tsRaw[0] == '"' {
			return fmt.Errorf("line %d: timestamp must be an integer, got string-quoted value", lineNum)
		}
		var timestamp int64
		if err := json.Unmarshal(tsRaw, &timestamp); err != nil {
			return fmt.Errorf("line %d: timestamp must be an integer: %w", lineNum, err)
		}
		_ = timestamp

		if seen[id] {
			continue
		}
		seen[id] = true

		if _, err := writer.Write([]byte(line)); err != nil {
			return err
		}
		if _, err := writer.Write([]byte("\n")); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil {
		return err
	}
	return writer.Flush()
}
