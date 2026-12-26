package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var testBin string

func TestMain(m *testing.M) {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	testBin = filepath.Join(dir, "go-event-dedup.testbin")
	cmd := exec.Command("go", "build", "-o", testBin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("build failed: %v\n%s", err, out))
	}
	defer os.Remove(testBin)
	code := m.Run()
	os.Exit(code)
}

func TestRunDedupKeepsFirstOccurrence(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000,"data":1}
{"id":"b","timestamp":1700000001,"data":2}
{"id":"a","timestamp":1700000000,"data":1}
{"id":"c","timestamp":1700000002,"data":3}
`
	var out bytes.Buffer
	if err := run(strings.NewReader(input), &out); err != nil {
		t.Fatalf("run() error: %v", err)
	}
	var got []Event
	dec := json.NewDecoder(&out)
	for dec.More() {
		var e Event
		if err := dec.Decode(&e); err != nil {
			t.Fatalf("decode: %v", err)
		}
		got = append(got, e)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 events, got %d", len(got))
	}
	ids := []string{got[0].ID, got[1].ID, got[2].ID}
	if ids[0] != "a" || ids[1] != "b" || ids[2] != "c" {
		t.Fatalf("unexpected order: %+v", ids)
	}
}

func TestRunRejectsStringQuotedTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":"1700000000"}
`
	var out bytes.Buffer
	err := run(strings.NewReader(input), &out)
	if err == nil {
		t.Fatal("expected error for string-quoted timestamp")
	}
	if !strings.Contains(err.Error(), "timestamp") {
		t.Fatalf("expected timestamp mention in error: %v", err)
	}
}

func TestRunAcceptsIntegerTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000}
`
	var out bytes.Buffer
	if err := run(strings.NewReader(input), &out); err != nil {
		t.Fatalf("run() error: %v", err)
	}
	if strings.TrimSpace(out.String()) == "" {
		t.Fatal("expected output")
	}
}

func TestRunSkipsBlankLines(t *testing.T) {
	input := "\n\n{\"id\":\"a\",\"timestamp\":1}\n\n"
	var out bytes.Buffer
	if err := run(strings.NewReader(input), &out); err != nil {
		t.Fatalf("run() error: %v", err)
	}
	n := 0
	dec := json.NewDecoder(strings.NewReader(out.String()))
	for dec.More() {
		var e Event
		if err := dec.Decode(&e); err != nil {
			t.Fatalf("decode: %v", err)
		}
		n++
	}
	if n != 1 {
		t.Fatalf("expected 1 event, got %d", n)
	}
}

func runCLI(t *testing.T, input string) (*bytes.Buffer, error) {
	t.Helper()
	cmd := exec.Command(testBin)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(stdin, input); err != nil {
		stdin.Close()
		t.Fatal(err)
	}
	// Close the write end so the child sees EOF and exits; never hangs.
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		return &out, err
	}
	return &out, nil
}

func TestCLIStdinDedup(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000}
{"id":"a","timestamp":1700000000}
{"id":"b","timestamp":1700000001}
`
	out, err := runCLI(t, input)
	if err != nil {
		t.Fatalf("cmd error: %v\noutput: %s", err, out.String())
	}
	n := 0
	dec := json.NewDecoder(strings.NewReader(out.String()))
	for dec.More() {
		var e Event
		if err := dec.Decode(&e); err != nil {
			t.Fatalf("decode: %v", err)
		}
		n++
	}
	if n != 2 {
		t.Fatalf("expected 2 output lines, got %d: %s", n, out.String())
	}
}

func TestCLIStdinRejectsStringTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":"1700000000"}
`
	out, err := runCLI(t, input)
	if err == nil {
		t.Fatal("expected non-zero exit for string-quoted timestamp")
	}
	if !strings.Contains(out.String(), "timestamp") {
		t.Fatalf("expected timestamp in error output: %s", out.String())
	}
}
