package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateLine(t *testing.T) {
	valid := `{"event_id": "evt-001", "timestamp": 1700000000}`
	ev, err := validateLine([]byte(valid))
	if err != nil {
		t.Fatalf("valid record rejected: %v", err)
	}
	if ev.EventID != "evt-001" || ev.Timestamp != 1700000000 {
		t.Fatalf("unexpected parsed values: %+v", ev)
	}

	cases := []struct {
		name string
		line string
	}{
		{"not json", `not json`},
		{"trailing garbage", `{"event_id":"a","timestamp":1} extra`},
		{"missing event_id", `{"timestamp":1}`},
		{"missing timestamp", `{"event_id":"a"}`},
		{"event_id numeric", `{"event_id":123,"timestamp":1}`},
		{"timestamp string", `{"event_id":"a","timestamp":"170"}`},
		{"timestamp float", `{"event_id":"a","timestamp":1.5}`},
		{"empty event_id", `{"event_id":"","timestamp":1}`},
		{"empty object", `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateLine([]byte(tc.line)); err == nil {
				t.Fatalf("expected error for %q", tc.line)
			}
		})
	}
}

func TestProcessSpecExample(t *testing.T) {
	input := strings.Join([]string{
		`{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}`,
		`{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}`,
		`{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}`,
		`{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}`,
	}, "\n") + "\n"

	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)

	expected := strings.Join([]string{
		`{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}`,
		`{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}`,
		`{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}`,
	}, "\n") + "\n"
	if out.String() != expected {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", out.String(), expected)
	}
	if errOut.String() != "" {
		t.Fatalf("unexpected stderr: %s", errOut.String())
	}
	if stats.Read != 4 || stats.Valid != 4 || stats.Unique != 3 || stats.Duplicates != 1 || stats.Errors != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProcessDuplicatesOnly(t *testing.T) {
	input := `{"event_id":"a","timestamp":1}
{"event_id":"a","timestamp":1}
{"event_id":"a","timestamp":1}
`
	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)
	if out.String() != `{"event_id":"a","timestamp":1}
` {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if stats.Duplicates != 2 || stats.Unique != 1 || stats.Errors != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProcessEmptyInput(t *testing.T) {
	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader(nil), &out, &errOut)
	if out.String() != "" || errOut.String() != "" {
		t.Fatalf("expected empty output, got %q / %q", out.String(), errOut.String())
	}
	if stats.Read != 0 || stats.Errors != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProcessBlankLinesSkipped(t *testing.T) {
	input := "\n  \n\t\n{\"event_id\": \"a\", \"timestamp\": 1}\n\n"
	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)
	if out.String() != `{"event_id": "a", "timestamp": 1}
` {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if errOut.String() != "" {
		t.Fatalf("unexpected stderr: %s", errOut.String())
	}
	if stats.Errors != 0 || stats.Unique != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProcessMixedBadLines(t *testing.T) {
	input := `{"event_id":"a","timestamp":1}
not json
{"event_id":"b","timestamp":2}
{"event_id":"c"}
{"event_id":"a","timestamp":1}
{"timestamp":3}
{"event_id":"d","timestamp":1.5}
{"event_id":"e","timestamp":5}
`
	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)

	if out.String() != `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
{"event_id":"e","timestamp":5}
` {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if stats.Errors != 4 {
		t.Fatalf("expected 4 errors, got %d: %s", stats.Errors, errOut.String())
	}
	if stats.Unique != 3 || stats.Duplicates != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	lines := strings.Split(strings.TrimRight(errOut.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 stderr lines, got %d: %q", len(lines), errOut.String())
	}
	expectedPrefixes := []string{
		"line 2: invalid character",
		"line 4: missing timestamp",
		"line 6: missing event_id",
	}
	expectedContains := []string{"1.5"}
	for i, ep := range expectedPrefixes {
		if !strings.HasPrefix(lines[i], ep) {
			t.Fatalf("stderr line %d mismatch:\ngot  %q\nwant prefix %q", i+1, lines[i], ep)
		}
	}
	if !strings.Contains(lines[3], expectedContains[0]) {
		t.Fatalf("stderr line 4 missing %q: %q", expectedContains[0], lines[3])
	}
}

func TestProcessFirstOccurrenceOrdering(t *testing.T) {
	input := `{"event_id":"b","timestamp":2}
{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
{"event_id":"c","timestamp":3}
{"event_id":"a","timestamp":1}
`
	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)
	if out.String() != `{"event_id":"b","timestamp":2}
{"event_id":"a","timestamp":1}
{"event_id":"c","timestamp":3}
` {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if stats.Duplicates != 2 || stats.Unique != 3 || stats.Errors != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProcessExtraFieldsPreserved(t *testing.T) {
	input := `{"event_id":"a","timestamp":1,"data":"hello","nested":{"x":1},"extra":[1,2]}
{"event_id":"a","timestamp":1,"data":"duplicate"}
`
	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)
	if out.String() != `{"event_id":"a","timestamp":1,"data":"hello","nested":{"x":1},"extra":[1,2]}
` {
		t.Fatalf("unexpected output: %q", out.String())
	}
	if stats.Duplicates != 1 || stats.Errors != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestProcessLargeInput(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 10000; i++ {
		id := fmt.Sprintf("evt-%d", i%50)
		sb.WriteString(fmt.Sprintf(`{"event_id":"%s","timestamp":%d}`+"\n", id, i))
	}
	input := sb.String()

	var out, errOut bytes.Buffer
	stats := Process(bytes.NewReader([]byte(input)), &out, &errOut)
	if stats.Read != 10000 || stats.Unique != 50 || stats.Duplicates != 9950 || stats.Errors != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if errOut.String() != "" {
		t.Fatalf("unexpected stderr: %s", errOut.String())
	}
	// First occurrence ordering: evt-0..evt-49
	for i := 0; i < 50; i++ {
		expected := fmt.Sprintf(`{"event_id":"evt-%d","timestamp":%d}`, i, i)
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("missing expected line %q", expected)
		}
	}
}

func TestRunFileMode(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.json")
	outPath := filepath.Join(dir, "out.json")
	input := `{"event_id":"a","timestamp":1}
{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
`
	if err := os.WriteFile(inPath, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}

	code := run([]string{"-i", inPath, "-o", outPath}, nil, nil, nil)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
`
	if string(got) != expected {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", string(got), expected)
	}

	// Rerun truncates (no stale content).
	if err := os.WriteFile(outPath, []byte("STALE"), 0644); err != nil {
		t.Fatal(err)
	}
	code = run([]string{"-i", inPath, "-o", outPath}, nil, nil, nil)
	if code != 0 {
		t.Fatalf("expected exit 0 on rerun, got %d", code)
	}
	got, _ = os.ReadFile(outPath)
	if string(got) != expected {
		t.Fatalf("output not truncated on rerun: %q", string(got))
	}
}

func TestRunPipeMode(t *testing.T) {
	input := `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
{"event_id":"a","timestamp":1}
`
	var out, errOut bytes.Buffer
	code := run([]string{}, strings.NewReader(input), &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	expected := `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
`
	if out.String() != expected {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", out.String(), expected)
	}
	if errOut.String() != "" {
		t.Fatalf("unexpected stderr: %s", errOut.String())
	}
}

func TestRunExitCodes(t *testing.T) {
	t.Run("exit 0 with duplicates", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{}, strings.NewReader(`{"event_id":"a","timestamp":1}
{"event_id":"a","timestamp":1}
`), &out, &errOut)
		if code != 0 {
			t.Fatalf("expected 0, got %d", code)
		}
	})

	t.Run("exit 1 with bad line", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{}, strings.NewReader(`{"event_id":"a","timestamp":1}
not json
{"event_id":"b","timestamp":2}
`), &out, &errOut)
		if code != 1 {
			t.Fatalf("expected 1, got %d", code)
		}
		if errOut.String() == "" {
			t.Fatal("expected stderr diagnostics")
		}
		if out.String() != `{"event_id":"a","timestamp":1}
{"event_id":"b","timestamp":2}
` {
			t.Fatalf("bad line aborted run: %q", out.String())
		}
	})

	t.Run("exit 2 -o without -i", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{"-o", "out.json"}, nil, &out, &errOut)
		if code != 2 {
			t.Fatalf("expected 2, got %d", code)
		}
	})

	t.Run("exit 2 unknown flag", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{"--bogus"}, nil, &out, &errOut)
		if code != 2 {
			t.Fatalf("expected 2, got %d", code)
		}
	})

	t.Run("exit 2 unopenable input", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{"-i", "/nonexistent/file.json"}, nil, &out, &errOut)
		if code != 2 {
			t.Fatalf("expected 2, got %d", code)
		}
	})
}
