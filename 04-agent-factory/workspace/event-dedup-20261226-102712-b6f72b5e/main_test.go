package main

import (
	"io"
	"strings"
	"testing"
)

func execInput(t *testing.T, input string) (stdout, stderr string, err error) {
	t.Helper()
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte(input))
		pw.Close()
	}()
	var out, errBuf strings.Builder
	cfg := Config{IDField: "id", TSField: "timestamp", DedupField: "id"}
	err = run(pr, &out, &errBuf, cfg)
	return out.String(), errBuf.String(), err
}

func lines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func TestDedupKeepsFirstOccurrence(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000}
{"id":"b","timestamp":1700000001}
{"id":"a","timestamp":1700000002}
{"id":"c","timestamp":1700000003}
{"id":"b","timestamp":1700000004}
`
	out, _, err := execInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := lines(out)
	want := []string{
		`{"id":"a","timestamp":1700000000}`,
		`{"id":"b","timestamp":1700000001}`,
		`{"id":"c","timestamp":1700000003}`,
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d events, got %d: %s", len(want), len(got), out)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: expected %q, got %q", i, want[i], got[i])
		}
	}
}

func TestRejectsStringQuotedTimestamp(t *testing.T) {
	input := `{"id":"x","timestamp":"1700000000"}
{"id":"y","timestamp":1700000001}
`
	out, stderr, err := execInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := lines(out)
	if len(got) != 1 || got[0] != `{"id":"y","timestamp":1700000001}` {
		t.Errorf("expected only event y, got: %q", out)
	}
	if !strings.Contains(stderr, "must be a number") {
		t.Errorf("expected rejection message for string-quoted timestamp, got: %q", stderr)
	}
}

func TestAcceptsIntegerTimestamp(t *testing.T) {
	input := `{"id":"x","timestamp":1700000000}
`
	out, _, err := execInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := lines(out)
	if len(got) != 1 || got[0] != `{"id":"x","timestamp":1700000000}` {
		t.Errorf("expected integer timestamp event, got: %q", out)
	}
}

func TestSkipsInvalidJSON(t *testing.T) {
	input := `not json at all
{"id":"a","timestamp":1}
{
{"id":"b","timestamp":2}
`
	out, _, err := execInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := lines(out)
	want := []string{
		`{"id":"a","timestamp":1}`,
		`{"id":"b","timestamp":2}`,
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d events, got %d: %s", len(want), len(got), out)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: expected %q, got %q", i, want[i], got[i])
		}
	}
}

func TestSkipsMissingFields(t *testing.T) {
	input := `{"timestamp":1}
{"id":"a"}
{"id":"b","timestamp":2}
`
	out, _, err := execInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := lines(out)
	want := []string{`{"id":"b","timestamp":2}`}
	if len(got) != len(want) {
		t.Fatalf("expected %d events, got %d: %s", len(want), len(got), out)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: expected %q, got %q", i, want[i], got[i])
		}
	}
}

func TestEmptyInput(t *testing.T) {
	out, _, err := execInput(t, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "" {
		t.Errorf("expected empty output, got %q", out)
	}
}

func TestWhitespaceLinesIgnored(t *testing.T) {
	input := "\n{\"id\":\"a\",\"timestamp\":1}\n\n{\"id\":\"b\",\"timestamp\":2}\n"
	out, _, err := execInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := lines(out)
	want := []string{`{"id":"a","timestamp":1}`, `{"id":"b","timestamp":2}`}
	if len(got) != len(want) {
		t.Fatalf("expected %d events, got %d: %s", len(want), len(got), out)
	}
}
