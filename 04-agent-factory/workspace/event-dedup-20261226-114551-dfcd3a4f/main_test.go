package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binaryPath string

func TestMain(m *testing.M) {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "getwd:", err)
		os.Exit(1)
	}
	binaryPath = filepath.Join(dir, "go-event-dedup-testbin")
	cmd := exec.Command("go", "build", "-o", binaryPath, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n%s\n", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.Remove(binaryPath)
	os.Exit(code)
}

func runBinary(t *testing.T, args []string, input string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(binaryPath, args...)
	cmd.Stdin = strings.NewReader(input)
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	return stdoutBuf.String(), stderrBuf.String(), exitCode
}

const taskExample = `{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}
{"event_id":"evt-002","timestamp":1700000001,"data":"refund"}
{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}
{"event_id":"evt-003","timestamp":1700000002,"data":"shipment"}`

const taskExpected = `{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}
{"event_id":"evt-002","timestamp":1700000001,"data":"refund"}
{"event_id":"evt-003","timestamp":1700000002,"data":"shipment"}`

func TestStdinStdout(t *testing.T) {
	stdout, stderr, code := runBinary(t, nil, taskExample)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stdout != taskExpected+"\n" {
		t.Errorf("stdout mismatch.\ngot:\n%s\nwant:\n%s", stdout, taskExpected+"\n")
	}
	if stderr != "" {
		t.Errorf("stderr not empty: %q", stderr)
	}
}

func TestFileMode(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.json")
	outPath := filepath.Join(dir, "out.json")
	if err := os.WriteFile(inPath, []byte(taskExample), 0644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runBinary(t, []string{"-i", inPath, "-o", outPath}, "")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != taskExpected+"\n" {
		t.Errorf("output file mismatch.\ngot:\n%s\nwant:\n%s", string(got), taskExpected+"\n")
	}
	if stdout != "" {
		t.Errorf("stdout not empty: %q", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr not empty: %q", stderr)
	}
}

func TestMixedValidInvalid(t *testing.T) {
	input := `{"event_id":"a","timestamp":1}
{bad json}
{"event_id":"b","timestamp":2}
{"event_id":"c"}`
	stdout, stderr, code := runBinary(t, nil, input)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	expected := `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
`
	if stdout != expected {
		t.Errorf("stdout mismatch.\ngot:\n%s\nwant:\n%s", stdout, expected)
	}
	if !strings.Contains(stderr, "line 2:") {
		t.Errorf("stderr missing line 2 diagnostic: %q", stderr)
	}
	if !strings.Contains(stderr, "line 4:") {
		t.Errorf("stderr missing line 4 diagnostic: %q", stderr)
	}
}

func TestMissingInputFile(t *testing.T) {
	_, _, code := runBinary(t, []string{"-i", "/nonexistent/input.json"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}

func TestUnknownFlag(t *testing.T) {
	_, _, code := runBinary(t, []string{"--bogus"}, "")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}
