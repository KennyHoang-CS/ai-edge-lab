package main

import (
	"bytes"
	"strings"
	"testing"
)

func runInput(t *testing.T, input string) (string, string, int) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := run(strings.NewReader(input), &out, &errBuf)
	return out.String(), errBuf.String(), code
}

func linesOf(t *testing.T, out string) []string {
	t.Helper()
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func TestValidate_valid(t *testing.T) {
	id, ok := validate(`{"event_id":"evt-001","timestamp":1700000000}`)
	if !ok || id != "evt-001" {
		t.Fatalf("expected valid evt-001, got %q,%v", id, ok)
	}
}

func TestValidate_missingEventID(t *testing.T) {
	if _, ok := validate(`{"timestamp":1700000000}`); ok {
		t.Fatal("expected invalid: missing event_id")
	}
}

func TestValidate_missingTimestamp(t *testing.T) {
	if _, ok := validate(`{"event_id":"evt-001"}`); ok {
		t.Fatal("expected invalid: missing timestamp")
	}
}

func TestValidate_timestampNotInteger(t *testing.T) {
	if _, ok := validate(`{"event_id":"evt-001","timestamp":1.5}`); ok {
		t.Fatal("expected invalid: fractional timestamp")
	}
	if _, ok := validate(`{"event_id":"evt-001","timestamp":"notanint"}`); ok {
		t.Fatal("expected invalid: string timestamp")
	}
}

func TestValidate_emptyEventID(t *testing.T) {
	if _, ok := validate(`{"event_id":"","timestamp":1700000000}`); ok {
		t.Fatal("expected invalid: empty event_id")
	}
}

func TestValidate_malformedJSON(t *testing.T) {
	if _, ok := validate(`not json`); ok {
		t.Fatal("expected invalid: malformed JSON")
	}
	if _, ok := validate(`[1,2,3]`); ok {
		t.Fatal("expected invalid: non-object top-level")
	}
	if _, ok := validate(`{}`); ok {
		t.Fatal("expected invalid: empty object")
	}
}

func TestValidate_timestampIntegralExponential(t *testing.T) {
	id, ok := validate(`{"event_id":"evt-001","timestamp":1.7e9}`)
	if !ok || id != "evt-001" {
		t.Fatalf("expected valid integral exponential, got %q,%v", id, ok)
	}
}

func TestRun_validUnique_exit0(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-002","timestamp":1700000001}
`
	out, err, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if err != "" {
		t.Fatalf("expected no stderr, got %q", err)
	}
	got := linesOf(t, out)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(got), out)
	}
}

func TestRun_duplicate_skipped(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-002","timestamp":1700000001}
`
	out, _, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	got := linesOf(t, out)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(got), out)
	}
	if !strings.Contains(got[0], "evt-001") {
		t.Fatalf("first should be evt-001: %q", got[0])
	}
	if !strings.Contains(got[1], "evt-002") {
		t.Fatalf("second should be evt-002: %q", got[1])
	}
}

func TestRun_allDuplicates(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-001","timestamp":1700000000}
`
	out, _, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	got := linesOf(t, out)
	if len(got) != 1 {
		t.Fatalf("expected 1 line, got %d: %q", len(got), out)
	}
}

func TestRun_preservesFirstOccurrenceOrder(t *testing.T) {
	input := `{"event_id":"evt-003","timestamp":1700000003}
{"event_id":"evt-001","timestamp":1700000001}
{"event_id":"evt-002","timestamp":1700000002}
{"event_id":"evt-001","timestamp":1700000001}
`
	out, _, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	got := linesOf(t, out)
	if len(got) != 3 {
		t.Fatalf("expected 3 lines, got %d: %q", len(got), out)
	}
	if !strings.Contains(got[0], "evt-003") {
		t.Fatalf("first should be evt-003: %q", got[0])
	}
	if !strings.Contains(got[1], "evt-001") {
		t.Fatalf("second should be evt-001: %q", got[1])
	}
	if !strings.Contains(got[2], "evt-002") {
		t.Fatalf("third should be evt-002: %q", got[2])
	}
}

func TestRun_malformed_exit1(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000}
not json
{"event_id":"evt-002","timestamp":1700000002}
`
	out, _, code := runInput(t, input)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	if !strings.Contains(out, "evt-001") {
		t.Fatalf("expected valid pre-error line emitted: %q", out)
	}
}

func TestRun_missingField_exit1(t *testing.T) {
	input := `{"event_id":"evt-001"}
`
	_, _, code := runInput(t, input)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
}

func TestRun_emptyInput_exit0(t *testing.T) {
	out, _, code := runInput(t, "")
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if out != "" {
		t.Fatalf("expected empty output, got %q", out)
	}
}

func TestRun_blankLines_skipped(t *testing.T) {
	input := "\n\n{\"event_id\":\"evt-001\",\"timestamp\":1700000000}\n\n\n"
	out, _, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	got := linesOf(t, out)
	if len(got) != 1 {
		t.Fatalf("expected 1 line, got %d: %q", len(got), out)
	}
}

func TestRun_extraFieldsPreserved(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000,"foo":"bar","baz":123}
`
	out, _, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if !strings.Contains(out, `"foo":"bar"`) {
		t.Fatalf("expected extra field preserved: %q", out)
	}
	if !strings.Contains(out, `"baz":123`) {
		t.Fatalf("expected extra field preserved: %q", out)
	}
}

func TestRun_singleLinePerEvent(t *testing.T) {
	input := `{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-002","timestamp":1700000001}
`
	out, _, code := runInput(t, input)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	got := linesOf(t, out)
	for _, l := range got {
		if strings.Contains(l, "\n") {
			t.Fatalf("output line contains embedded newline: %q", l)
		}
	}
}
