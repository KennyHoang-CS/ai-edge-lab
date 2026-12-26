package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runProcess(t *testing.T, input string) (string, string, error) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	err := process(strings.NewReader(input), &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), err
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write boom") }

func TestProcessExampleFromSpec(t *testing.T) {
	input := `{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}
{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}
{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}
{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}
`
	want := strings.Join([]string{
		`{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}`,
		`{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}`,
		`{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}`,
	}, "\n") + "\n"

	out, errOut, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if errOut != "" {
		t.Fatalf("unexpected errOut: %q", errOut)
	}
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessDedupFirstOccurrenceWins(t *testing.T) {
	input := `{"event_id":"dup","timestamp":1,"data":"first"}
{"event_id":"dup","timestamp":2,"data":"second"}
`
	want := "{\"event_id\":\"dup\",\"timestamp\":1,\"data\":\"first\"}\n"

	out, _, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessPreservesRawLine(t *testing.T) {
	input := `{"data":"extra","event_id":"keep","timestamp":1700000000, "note": "x"}
`
	out, _, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != input {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, input)
	}
}

func TestProcessInvalidLines(t *testing.T) {
	cases := []string{
		`{"timestamp":1700000000}`,
		`{"event_id":null,"timestamp":1700000000}`,
		`{"event_id":123,"timestamp":1700000000}`,
		`{"event_id":true,"timestamp":1700000000}`,
		`{"event_id":"","timestamp":1700000000}`,
		`{"event_id":"a"}`,
		`{"event_id":"a","timestamp":null}`,
		`{"event_id":"a","timestamp":1.5}`,
		`{"event_id":"a","timestamp":"1700000000"}`,
		`{"event_id":"a","timestamp":1e3}`,
		`{"event_id":"a","timestamp":9223372036854775808}`,
		`not json`,
		`{"event_id":"a","timestamp":1} garbage`,
		`42`,
		`"hello"`,
		`[1,2]`,
		`true`,
	}
	for i, line := range cases {
		out, errOut, err := runProcess(t, line+"\n")
		if err == nil {
			t.Errorf("case %d (%q): expected error, got nil", i+1, line)
		}
		if out != "" {
			t.Errorf("case %d (%q): expected no output, got %q", i+1, line, out)
		}
		if !strings.Contains(errOut, "line 1:") {
			t.Errorf("case %d (%q): errOut missing 'line 1:', got %q", i+1, line, errOut)
		}
	}
}

func TestProcessValidLines(t *testing.T) {
	cases := []string{
		`{"event_id":"a","timestamp":1700000000}`,
		`{"event_id":"a","timestamp":-5}`,
		`{"event_id":"a","timestamp":0}`,
		`{"event_id":"a","timestamp":1700000000,"data":{"nested":[1,2]}}`,
	}
	for i, line := range cases {
		out, errOut, err := runProcess(t, line+"\n")
		if err != nil {
			t.Errorf("case %d (%q): unexpected error: %v", i+1, line, err)
		}
		if errOut != "" {
			t.Errorf("case %d (%q): unexpected errOut: %q", i+1, line, errOut)
		}
		if out != line+"\n" {
			t.Errorf("case %d (%q): output mismatch:\ngot  %q\nwant %q", i+1, line, out, line+"\n")
		}
	}
}

func TestProcessBlankLinesIgnored(t *testing.T) {
	input := "\n \t\n{\"event_id\":\"a\",\"timestamp\":1}\n \n\n{\"event_id\":\"b\",\"timestamp\":2}\n"
	want := "{\"event_id\":\"a\",\"timestamp\":1}\n{\"event_id\":\"b\",\"timestamp\":2}\n"

	out, _, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessCRLF(t *testing.T) {
	input := "{\"event_id\":\"a\",\"timestamp\":1}\r\n{\"event_id\":\"b\",\"timestamp\":2}\r\n"
	want := "{\"event_id\":\"a\",\"timestamp\":1}\n{\"event_id\":\"b\",\"timestamp\":2}\n"

	out, _, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessNoTrailingNewline(t *testing.T) {
	input := "{\"event_id\":\"a\",\"timestamp\":1}\n{\"event_id\":\"b\",\"timestamp\":2}"
	want := "{\"event_id\":\"a\",\"timestamp\":1}\n{\"event_id\":\"b\",\"timestamp\":2}\n"

	out, _, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessEmptyInput(t *testing.T) {
	out, errOut, err := runProcess(t, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "" || errOut != "" {
		t.Fatalf("expected empty output/errOut, got %q / %q", out, errOut)
	}
}

func TestProcessAllDuplicates(t *testing.T) {
	input := "{\"event_id\":\"dup\",\"timestamp\":1}\n{\"event_id\":\"dup\",\"timestamp\":2}\n"
	want := "{\"event_id\":\"dup\",\"timestamp\":1}\n"
	out, _, err := runProcess(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessErrDiagnostics(t *testing.T) {
	input := `not json
{"event_id":"ok","timestamp":1}
{"event_id":null,"timestamp":2}
{"event_id":"also","timestamp":3}
`
	out, errOut, err := runProcess(t, input)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if !strings.Contains(errOut, "line 1:") {
		t.Errorf("errOut missing 'line 1:': %q", errOut)
	}
	if !strings.Contains(errOut, "line 3:") {
		t.Errorf("errOut missing 'line 3:': %q", errOut)
	}
	want := "{\"event_id\":\"ok\",\"timestamp\":1}\n{\"event_id\":\"also\",\"timestamp\":3}\n"
	if out != want {
		t.Fatalf("output mismatch:\ngot  %q\nwant %q", out, want)
	}
}

func TestProcessRepeatable(t *testing.T) {
	input := "{\"event_id\":\"a\",\"timestamp\":1}\n{\"event_id\":\"b\",\"timestamp\":2}\n"
	out1, _, err1 := runProcess(t, input)
	out2, _, err2 := runProcess(t, input)
	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected error: %v / %v", err1, err2)
	}
	if out1 != out2 {
		t.Fatalf("repeatable mismatch:\nrun1 %q\nrun2 %q", out1, out2)
	}
}

func TestProcessWriteError(t *testing.T) {
	err := process(strings.NewReader("{\"event_id\":\"a\",\"timestamp\":1}\n"), failWriter{}, bytes.NewBuffer(nil))
	if err == nil {
		t.Fatalf("expected error from failing writer, got nil")
	}
}

func TestRunFileFlags(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.json")
	outPath := filepath.Join(dir, "out.json")
	input := `{"event_id":"a","timestamp":1}
{"event_id":"a","timestamp":2}
{"event_id":"b","timestamp":3}
`
	if err := os.WriteFile(inPath, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}
	var outBuf, errBuf bytes.Buffer
	code := run([]string{"-i", inPath, "-o", outPath}, strings.NewReader(""), &outBuf, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr: %s", code, errBuf.String())
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	want := `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":3}
`
	if string(data) != want {
		t.Fatalf("output file mismatch:\ngot  %q\nwant %q", string(data), want)
	}
}

func TestRunStdinStdout(t *testing.T) {
	input := "{\"event_id\":\"a\",\"timestamp\":1}\n"
	var outBuf, errBuf bytes.Buffer
	code := run(nil, strings.NewReader(input), &outBuf, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr: %s", code, errBuf.String())
	}
	if outBuf.String() != input {
		t.Fatalf("stdout mismatch:\ngot  %q\nwant %q", outBuf.String(), input)
	}
}

func TestRunInvalidLineExitCode(t *testing.T) {
	input := `not json
{"event_id":"a","timestamp":1}
`
	var outBuf, errBuf bytes.Buffer
	code := run(nil, strings.NewReader(input), &outBuf, &errBuf)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d; stderr: %s", code, errBuf.String())
	}
	if !strings.Contains(outBuf.String(), "{\"event_id\":\"a\",\"timestamp\":1}") {
		t.Errorf("stdout missing valid event: %q", outBuf.String())
	}
	if !strings.Contains(errBuf.String(), "line 1:") {
		t.Errorf("stderr missing 'line 1:': %q", errBuf.String())
	}
}

func TestRunFileErrors(t *testing.T) {
	var errBuf bytes.Buffer
	code := run([]string{"-i", "/nonexistent/does-not-exist.json"}, strings.NewReader(""), &bytes.Buffer{}, &errBuf)
	if code != 1 || errBuf.String() == "" {
		t.Fatalf("expected exit 1 with stderr message, got %d; stderr: %s", code, errBuf.String())
	}

	errBuf.Reset()
	code = run([]string{"-o", "/nonexistent-dir/out.json"}, strings.NewReader("{\"event_id\":\"a\",\"timestamp\":1}\n"), &bytes.Buffer{}, &errBuf)
	if code != 1 || errBuf.String() == "" {
		t.Fatalf("expected exit 1 with stderr message, got %d; stderr: %s", code, errBuf.String())
	}
}

func TestRunBadFlag(t *testing.T) {
	var errBuf bytes.Buffer
	code := run([]string{"--bogus"}, strings.NewReader(""), &bytes.Buffer{}, &errBuf)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	if errBuf.String() == "" {
		t.Fatalf("expected usage on stderr")
	}
}
