package main

import (
	"os"
	"strings"
	"testing"
)

func runInput(t *testing.T, input string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := run(strings.NewReader(input), &out)
	return out.String(), err
}

func TestDedupKeepsFirstOccurrenceAndOrder(t *testing.T) {
	input := `{"id":"b","timestamp":2,"data":"two"}
{"id":"a","timestamp":1,"data":"one"}
{"id":"b","timestamp":3,"data":"two-dup"}
{"id":"c","timestamp":4,"data":"three"}
`
	got, err := runInput(t, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := `{"id":"b","timestamp":2,"data":"two"}
{"id":"a","timestamp":1,"data":"one"}
{"id":"c","timestamp":4,"data":"three"}
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRejectsStringQuotedTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":"1700000000","data":"one"}
`
	if _, err := runInput(t, input); err == nil {
		t.Fatal("expected error for string-quoted timestamp, got nil")
	}
}

func TestEmptyInputProducesNoOutput(t *testing.T) {
	got, err := runInput(t, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty output, got %q", got)
	}
}

func TestRejectsInvalidJSON(t *testing.T) {
	input := `{not json`
	if _, err := runInput(t, input); err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

func TestRejectsMissingID(t *testing.T) {
	input := `{"timestamp":1,"data":"one"}
`
	if _, err := runInput(t, input); err == nil {
		t.Fatal("expected error for missing id, got nil")
	}
}

func TestRejectsMissingTimestamp(t *testing.T) {
	input := `{"id":"a","data":"one"}
`
	if _, err := runInput(t, input); err == nil {
		t.Fatal("expected error for missing timestamp, got nil")
	}
}

func TestRejectsFloatTimestamp(t *testing.T) {
	input := `{"id":"a","timestamp":1.5,"data":"one"}
`
	if _, err := runInput(t, input); err == nil {
		t.Fatal("expected error for float timestamp, got nil")
	}
}

// TestStdinPipeClosesCleanly ensures a CLI-style stdin pipe is closed by the
// caller so run() observes EOF and never hangs.
func TestStdinPipeClosesCleanly(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}

	var out strings.Builder
	done := make(chan error, 1)
	go func() {
		done <- run(reader, &out)
	}()

	input := `{"id":"a","timestamp":1,"data":"one"}
{"id":"a","timestamp":2,"data":"dup"}
`
	if _, err := writer.WriteString(input); err != nil {
		writer.Close()
		reader.Close()
		t.Fatalf("write: %v", err)
	}
	// Close the write end so run() sees EOF and returns.
	if err := writer.Close(); err != nil {
		reader.Close()
		t.Fatalf("close writer: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned error: %v", err)
		}
	case <-t.Context().Done():
		reader.Close()
		t.Fatal("run did not return; stdin pipe likely not closed")
	}

	reader.Close()
	if got := out.String(); got != `{"id":"a","timestamp":1,"data":"one"}
` {
		t.Errorf("got %q", got)
	}

}