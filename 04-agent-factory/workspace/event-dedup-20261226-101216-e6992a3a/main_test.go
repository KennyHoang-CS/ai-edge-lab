package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// runInput feeds input into run through a pipe, closes the write end so the
// scanner reaches EOF and never hangs, and returns captured output.
func runInput(t *testing.T, input string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	errCh := make(chan error, 1)
	go func() {
		_, wrErr := w.Write([]byte(input))
		closeErr := w.Close()
		if wrErr != nil {
			errCh <- wrErr
			return
		}
		errCh <- closeErr
	}()
	if runErr := run(r, &out, &out, nil); runErr != nil {
		_ = r.Close()
		<-errCh
		return "", runErr
	}
	_ = r.Close()
	<-errCh
	return out.String(), nil
}

func TestDedupeKeepsFirstOccurrence(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000,"type":"click"}
{"id":"b","timestamp":1700000001,"type":"view"}
{"id":"a","timestamp":1700000000,"type":"click"}
`
	out, err := runInput(t, input)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 events, got %d: %s", len(lines), out)
	}
	var e1, e2 Event
	if err := json.Unmarshal([]byte(lines[0]), &e1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &e2); err != nil {
		t.Fatal(err)
	}
	if e1.ID != "a" || e2.ID != "b" {
		t.Fatalf("unexpected order: %s %s", e1.ID, e2.ID)
	}
}

func TestRejectsStringTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":"1700000000","type":"click"}
`
	_, err := runInput(t, input)
	if err == nil {
		t.Fatal("expected error for string timestamp")
	}
	if !strings.Contains(err.Error(), "timestamp") {
		t.Fatalf("expected timestamp error, got: %v", err)
	}
}

func TestRejectsInvalidJSON(t *testing.T) {
	input := `not json
`
	_, err := runInput(t, input)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestEmptyInput(t *testing.T) {
	out, err := runInput(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		t.Fatalf("expected no output, got %q", out)
	}
}

func TestPipeClosesCleanly(t *testing.T) {
	input := `{"id":"a","timestamp":1700000000,"type":"click"}
{"id":"b","timestamp":1700000001,"type":"view"}
`
	out, err := runInput(t, input)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 events, got %d", len(lines))
	}
}
