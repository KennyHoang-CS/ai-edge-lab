package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestRunDeduplicatesByID(t *testing.T) {
	input := strings.Join([]string{
		`{"id":"a","timestamp":1,"data":"x"}`,
		`{"id":"b","timestamp":2,"data":"y"}`,
		`{"id":"a","timestamp":3,"data":"z"}`,
		`{"id":"c","timestamp":4,"data":"w"}`,
	}, "\n") + "\n"

	var out, errBuf bytes.Buffer
	if err := run(strings.NewReader(input), &out, &errBuf); err != nil {
		t.Fatalf("run() returned error: %v", err)
	}
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := []string{
		`{"id":"a","timestamp":1,"data":"x"}`,
		`{"id":"b","timestamp":2,"data":"y"}`,
		`{"id":"c","timestamp":4,"data":"w"}`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(got), len(want), out.String())
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRunRejectsStringQuotedTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":"1700000000","data":"x"}` + "\n"
	var out, errBuf bytes.Buffer
	err := run(strings.NewReader(input), &out, &errBuf)
	if err == nil {
		t.Fatal("expected error for string-quoted timestamp")
	}
	if !strings.Contains(err.Error(), "timestamp") {
		t.Errorf("error should mention timestamp, got: %v", err)
	}
}

func TestRunAcceptsIntegerTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000,"data":"x"}` + "\n"
	var out, errBuf bytes.Buffer
	if err := run(strings.NewReader(input), &out, &errBuf); err != nil {
		t.Fatalf("run() returned error for integer timestamp: %v", err)
	}
	if strings.TrimSpace(out.String()) != strings.TrimSpace(input) {
		t.Errorf("got %q, want %q", out.String(), input)
	}
}

func TestRunPipeClosesCleanly(t *testing.T) {
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte(`{"id":"a","timestamp":1,"data":"x"}` + "\n"))
		pw.Close() // signal EOF cleanly; never hangs
	}()
	var out bytes.Buffer
	if err := run(pr, &out, &bytes.Buffer{}); err != nil {
		t.Fatalf("run() returned error: %v", err)
	}
	if !strings.Contains(out.String(), `"id":"a"`) {
		t.Errorf("output missing event: %q", out.String())
	}
}

func TestRunSkipsBlankLines(t *testing.T) {
	input := "\n\n{\"id\":\"a\",\"timestamp\":1,\"data\":\"x\"}\n\n"
	var out, errBuf bytes.Buffer
	if err := run(strings.NewReader(input), &out, &errBuf); err != nil {
		t.Fatalf("run() returned error: %v", err)
	}
	got := strings.TrimSpace(out.String())
	want := `{"id":"a","timestamp":1,"data":"x"}`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
