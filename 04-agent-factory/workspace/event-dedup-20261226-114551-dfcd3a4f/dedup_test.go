package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func withDiag(w io.Writer) func() {
	prev := diagWriter
	diagWriter = w
	return func() { diagWriter = prev }
}

func runInput(t *testing.T, input string) (string, int, error) {
	t.Helper()
	var out bytes.Buffer
	var errBuf bytes.Buffer
	restore := withDiag(&errBuf)
	defer restore()
	lineErrors, err := run(strings.NewReader(input), &out)
	return out.String(), lineErrors, err
}

func TestValidateLine(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		wantID  string
		wantErr bool
	}{
		{"valid event", `{"event_id":"evt-001","timestamp":1700000000}`, "evt-001", false},
		{"missing event_id", `{"timestamp":1700000000}`, "", true},
		{"missing timestamp", `{"event_id":"evt-001"}`, "", true},
		{"event_id number", `{"event_id":123,"timestamp":1700000000}`, "", true},
		{"event_id null", `{"event_id":null,"timestamp":1700000000}`, "", true},
		{"event_id empty", `{"event_id":"","timestamp":1700000000}`, "", true},
		{"timestamp string", `{"event_id":"evt-001","timestamp":"1700000000"}`, "", true},
		{"timestamp null", `{"event_id":"evt-001","timestamp":null}`, "", true},
		{"timestamp float", `{"event_id":"evt-001","timestamp":1.5}`, "", true},
		{"timestamp out of int64", `{"event_id":"evt-001","timestamp":9223372036854775808}`, "", true},
		{"max int64 ok", `{"event_id":"evt-001","timestamp":9223372036854775807}`, "evt-001", false},
		{"min int64 ok", `{"event_id":"evt-001","timestamp":-9223372036854775808}`, "evt-001", false},
		{"malformed JSON", `{not json}`, "", true},
		{"JSON array", `[1,2,3]`, "", true},
		{"JSON scalar", `42`, "", true},
		{"extra fields", `{"event_id":"evt-001","timestamp":1700000000,"data":"purchase","extra":1}`, "evt-001", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, err := validateLine([]byte(tc.line))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", id)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if id != tc.wantID {
				t.Errorf("got %q, want %q", id, tc.wantID)
			}
		})
	}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantOutput string
		wantErrs   int
	}{
		{
			name: "task example dedupes and preserves order",
			input: `{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}
{"event_id":"evt-002","timestamp":1700000001,"data":"refund"}
{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}
{"event_id":"evt-003","timestamp":1700000002,"data":"shipment"}`,
			wantOutput: `{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}
{"event_id":"evt-002","timestamp":1700000001,"data":"refund"}
{"event_id":"evt-003","timestamp":1700000002,"data":"shipment"}
`,
			wantErrs: 0,
		},
		{
			name: "all duplicates empty output",
			input: `{"event_id":"evt-001","timestamp":1700000000}
{"event_id":"evt-001","timestamp":1700000000}`,
			wantOutput: `{"event_id":"evt-001","timestamp":1700000000}
`,
			wantErrs: 0,
		},
		{
			name:       "empty input",
			input:      "",
			wantOutput: "",
			wantErrs:   0,
		},
		{
			name: "blank lines ignored",
			input: `{"event_id":"a","timestamp":1}

{"event_id":"b","timestamp":2}`,
			wantOutput: `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
`,
			wantErrs: 0,
		},
		{
			name:  "CRLF line endings",
			input: "{\"event_id\":\"a\",\"timestamp\":1}\r\n{\"event_id\":\"b\",\"timestamp\":2}\r\n",
			wantOutput: `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
`,
			wantErrs: 0,
		},
		{
			name: "missing event_id is a line error, processing continues",
			input: `{"timestamp":1}
{"event_id":"b","timestamp":2}`,
			wantOutput: `{"event_id":"b","timestamp":2}
`,
			wantErrs: 1,
		},
		{
			name: "duplicate event_id with different data still skipped",
			input: `{"event_id":"a","timestamp":1,"data":"first"}
{"event_id":"a","timestamp":999,"data":"second"}`,
			wantOutput: `{"event_id":"a","timestamp":1,"data":"first"}
`,
			wantErrs: 0,
		},
		{
			name: "many events interleaved duplicates preserve order",
			input: `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
{"event_id":"a","timestamp":1}
{"event_id":"c","timestamp":3}`,
			wantOutput: `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
{"event_id":"c","timestamp":3}
`,
			wantErrs: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output, lineErrors, err := runInput(t, tc.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if output != tc.wantOutput {
				t.Errorf("output mismatch.\ngot:\n%s\nwant:\n%s", output, tc.wantOutput)
			}
			if lineErrors != tc.wantErrs {
				t.Errorf("lineErrors = %d, want %d", lineErrors, tc.wantErrs)
			}
		})
	}
}
