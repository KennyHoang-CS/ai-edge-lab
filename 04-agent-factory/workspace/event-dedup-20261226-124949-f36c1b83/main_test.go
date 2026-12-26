package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runInput(input string, args ...string) (exit int, out, err string) {
	var outBuf, errBuf bytes.Buffer
	exit = run(args, strings.NewReader(input), &outBuf, &errBuf)
	return exit, outBuf.String(), errBuf.String()
}

func TestStdinStdoutExit0(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-002","timestamp":1700000001}
{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-003","timestamp":1700000002}
`
	exit, out, _ := runInput(input)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d output lines, want 3: %q", len(lines), out)
	}
	want := []string{
		`{"event_id":"evt-001","timestamp":1700000000}`,
		`{"event_id":"evt-002","timestamp":1700000001}`,
		`{"event_id":"evt-003","timestamp":1700000002}`,
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
}

func TestAllDuplicates(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1}
{"event_id":"evt-001","timestamp":2}
{"event_id":"evt-001","timestamp":3}
`
	exit, out, _ := runInput(input)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if strings.TrimRight(out, "\n") != `{"event_id":"evt-001","timestamp":1}` {
		t.Errorf("unexpected output: %q", out)
	}
}

func TestInvalidLineStillEmitsValid(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1}
not json
{"event_id":"evt-002","timestamp":1.5}
{"event_id":"evt-003","timestamp":3}
`
	exit, out, _ := runInput(input)
	if exit != 1 {
		t.Fatalf("exit = %d, want 1", exit)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d output lines, want 2: %q", len(lines), out)
	}
}

func TestMissingInputFile(t *testing.T) {
	exit, out, err := runInput("", "-i", "/nonexistent/file.json")
	if exit != 1 {
		t.Fatalf("exit = %d, want 1", exit)
	}
	if err == "" {
		t.Fatal("expected stderr message, got none")
	}
	if out != "" {
		t.Errorf("expected no stdout, got %q", out)
	}
}

func TestUnknownFlag(t *testing.T) {
	exit, _, err := runInput("", "-bogus")
	if exit != 1 {
		t.Fatalf("exit = %d, want 1", exit)
	}
	if err == "" {
		t.Fatal("expected stderr message, got none")
	}
}

func TestEmptyInput(t *testing.T) {
	exit, out, _ := runInput("")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if out != "" {
		t.Errorf("expected no output, got %q", out)
	}
}

func TestBlankLinesOnly(t *testing.T) {
	exit, out, _ := runInput("\n\n  \n\r\n")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if out != "" {
		t.Errorf("expected no output, got %q", out)
	}
}

func TestFileMode(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.json")
	outPath := filepath.Join(dir, "out.json")
	if err := os.WriteFile(inPath, []byte(`{"event_id":"a","timestamp":5}
{"event_id":"a","timestamp":6}
{"event_id":"b","timestamp":7}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	exit, _, err := runInput("", "-i", inPath, "-o", outPath)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if err != "" {
		t.Fatalf("unexpected stderr: %s", err)
	}
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	want := `{"event_id":"a","timestamp":5}
{"event_id":"b","timestamp":7}
`
	if string(data) != want {
		t.Errorf("output = %q, want %q", string(data), want)
	}
}

func TestNoTrailingNewline(t *testing.T) {
	input := `{"event_id":"x","timestamp":9}`
	exit, out, _ := runInput(input)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if out != `{"event_id":"x","timestamp":9}
` {
		t.Errorf("output = %q", out)
	}
}

func TestCRLF(t *testing.T) {
	input := "{\"event_id\":\"c\",\"timestamp\":1}\r\n{\"event_id\":\"c\",\"timestamp\":2}\r\n"
	exit, out, _ := runInput(input)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if out != `{"event_id":"c","timestamp":1}
` {
		t.Errorf("output = %q", out)
	}
}

func TestExtraFieldsPreserved(t *testing.T) {
	input := `{"event_id":"e","timestamp":10,"extra":{"nested":1},"z":null}`
	exit, out, _ := runInput(input)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if out != input+"\n" {
		t.Errorf("output = %q, want %q", out, input+"\n")
	}
}

func TestLargeLine(t *testing.T) {
	extra := strings.Repeat("x", 70000)
	input := `{"event_id":"big","timestamp":1,"pad":"` + extra + `"}`
	exit, out, _ := runInput(input)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if out != input+"\n" {
		t.Errorf("large line not preserved")
	}
}

func TestNonObjectJSON(t *testing.T) {
	for _, line := range []string{`[1,2]`, `"str"`, `42`, `true`} {
		exit, out, _ := runInput(line + "\n")
		if exit != 1 {
			t.Errorf("input %q: exit = %d, want 1", line, exit)
		}
		if out != "" {
			t.Errorf("input %q: expected no output, got %q", line, out)
		}
	}
}

func TestWrongTypes(t *testing.T) {
	cases := []string{
		`{"timestamp":1}`,
		`{"event_id":1,"timestamp":1}`,
		`{"event_id":null,"timestamp":1}`,
		`{"event_id":"x","timestamp":null}`,
		`{"event_id":"x","timestamp":"1"}`,
		`{"event_id":"x","timestamp":1.5}`,
		`{"event_id":"x","timestamp":true}`,
	}
	for _, line := range cases {
		exit, _, _ := runInput(line + "\n")
		if exit != 1 {
			t.Errorf("input %q: exit = %d, want 1", line, exit)
		}
	}
}
