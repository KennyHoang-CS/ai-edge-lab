# Implementation Plan: go-event-dedup

A small Go CLI that reads newline-delimited JSON event records, validates them,
and emits only unique events (first-occurrence order preserved), skipping
duplicates. Go standard library only.

## 1. Module & Layout

- Module: `go-event-dedup` (already in go.mod, Go 1.24.13).
- Layout:
  - `main.go` — entry point: flag parsing, wiring stdin/stdout or files, exit code.
  - `dedup.go` — core logic: parse/validate a line, dedup by event_id.
  - `dedup_test.go` — unit tests for validation + dedup.
  - `main_test.go` — integration tests for CLI behavior and exit codes.
- No external dependencies.

## 2. CLI Interface

- Flags:
  - `-i <input_file>` — read from file instead of stdin.
  - `-o <output_file>` — write to file instead of stdout.
- If neither flag given, read stdin and write stdout (pipe mode).
- If `-i` given, open that file; if `-o` given, create/truncate that file.
- Unknown flag -> usage error, exit 2 (Go's `flag` package default behavior).

## 3. Core Logic

### 3.1 Line-by-line processing

- Use `bufio.Scanner` (or `bufio.Reader`) over the input, splitting on newlines.
- For each non-empty line:
  1. Parse as JSON into `map[string]interface{}` via `encoding/json`.
  2. Validate required fields (see 3.2).
  3. If valid and `event_id` not seen: emit the original JSON line to output,
     record `event_id` as seen.
  4. If valid but `event_id` already seen: skip (duplicate).
  5. If malformed JSON or missing/invalid required field: record error, exit 1
     after processing (see 3.4 for error policy).

### 3.2 Validation rules

A record is valid iff:
- It is a JSON object.
- It has an `event_id` field that is a non-empty string.
- It has a `timestamp` field that is an integer (JSON number without fractional
  part; accept float that is integral, e.g. `1700000000` and `1.7e9` as int).
- Any other fields are ignored (pass through untouched).

Implementation approach: unmarshal into `map[string]json.RawMessage`, then:
- `event_id`: unmarshal to `string`, reject empty.
- `timestamp`: unmarshal to `float64`, reject if not integral (or unmarshal to
  `json.Number` and check it parses as int64). Prefer `json.Number` to avoid
  float precision loss on large ints.

### 3.3 Dedup state

- In-memory `map[string]struct{}` of seen `event_id`s, per single run.
- Preservation of original order is automatic because we stream lines in order
  and emit on first occurrence only.

### 3.4 Error / exit-code policy

- Exit 0: all lines processed; every non-empty line was either emitted or
  skipped as a duplicate.
- Exit 1: at least one line was malformed JSON or missing/invalid required
  fields. The spec says "exit 1 if ANY line is malformed" — so we keep
  processing remaining lines (to report all errors is optional) but ultimately
  exit 1. Simplest correct policy: process all lines, collect a boolean
  `hadError`; still emit valid unique lines encountered before the error for
  usefulness; exit 1 at the end if `hadError`. (Alternative strict policy:
  abort on first bad line. The plan follows the "any line" wording, i.e.
  continue-and-exit-1.)
- Errors written to stderr, not stdout, so stdout stays clean for unique events.

## 4. Edge Cases to Handle

- Empty input -> no output, exit 0.
- Blank lines -> skip silently (do not count as errors).
- Trailing newline / no trailing newline -> handled by scanner.
- Very large input -> streaming, no full-buffering of all events.
- `event_id` present but empty string -> invalid.
- `timestamp` present but string or float -> invalid.
- Duplicate detection is on `event_id` only (not full record equality).
- Non-JSON top-level (e.g. array) -> malformed.

## 5. Tests

### `dedup_test.go` (unit)
- `TestValidate_valid` — record with event_id + timestamp passes.
- `TestValidate_missingEventID` — fails.
- `TestValidate_missingTimestamp` — fails.
- `TestValidate_timestampNotInteger` — fails (string, float).
- `TestValidate_emptyEventID` — fails.
- `TestValidate_malformedJSON` — fails.
- `TestDedup_basic` — three records, one dup -> two emitted, order preserved.
- `TestDedup_allDuplicates` — all same id -> one emitted.
- `TestDedup_preservesFirstOccurrenceOrder` — shuffled ids, verify order.

### `main_test.go` (integration)
- `TestPipeMode_stdinToStdout` — feed sample input, assert output lines.
- `TestFileMode_iFlagOFlag` — write input file, run with -i/-o, assert output.
- `TestExitCode_success` — valid unique input -> exit 0.
- `TestExitCode_malformed` — one bad line -> exit 1.
- `TestExitCode_missingField` — missing timestamp -> exit 1.
- `TestEmptyInput` — empty stdin -> exit 0, empty output.

Tests use `os.Pipe`/temp files and `exec.Command` on the built binary, or
refactor `main` into a testable `run(in io.Reader, out io.Writer) int` so
integration tests call `run` directly with buffers (preferred — faster, no
subprocess).

## 6. Acceptance Criteria

1. `go build` succeeds with no errors and no external dependencies.
2. `go test ./...` passes all unit and integration tests.
3. Piping the example input from the task spec:
   ```
   cat events.json | go-event-dedup > unique_events.json
   ```
   produces exactly the two/three unique events in first-occurrence order
   (evt-001, evt-002, evt-003), one JSON object per line.
4. Duplicate `event_id`s are skipped; only the first occurrence is emitted.
5. Original first-occurrence order is preserved in output.
6. Exit code 0 when all input lines are valid.
7. Exit code 1 when any line is malformed JSON or missing `event_id`/`timestamp`.
8. `-i <file>` and `-o <file>` flags work; absent flags default to stdin/stdout.
9. Stdout contains only unique-event JSON lines; diagnostics go to stderr.
10. Empty input yields empty output and exit 0.
11. Extra fields in records are preserved in output (pass-through), and the
    output JSON remains a single line per event.
12. Standard library only — `go.mod` has no `require` block.

## 7. Out of Scope

- Persistence of seen IDs across runs (in-memory per run only).
- Sorting, filtering, or transforming event data beyond dedup.
- Concurrent/streaming multi-file input.