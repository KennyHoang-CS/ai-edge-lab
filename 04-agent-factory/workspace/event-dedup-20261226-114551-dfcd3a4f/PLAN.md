# PLAN — go-event-dedup CLI

## 1. Goal

A small Go CLI that reads newline-delimited JSON event records, validates them, and emits
only the first occurrence of each `event_id`, preserving input order. Go standard library
only, with tests.

## 2. Current state

Repo root contains only `go.mod`: module `go-event-dedup`, `go 1.24.13`. No source files yet.

## 3. File layout

- `main.go` — CLI wiring: flags (`-i`, `-o`), selecting stdin/stdout vs. files, mapping
  results to exit codes.
- `dedup.go` — core logic, testable without spawning a process:
  - `validateLine(line []byte) (eventID string, err error)`
  - `run(r io.Reader, w io.Writer) (lineErrors int, err error)` — streams lines, validates,
    dedupes, writes output, reports per-line errors.
- `dedup_test.go` — table-driven unit tests for validation/dedup.
- `main_test.go` — end-to-end tests running the built binary via `os/exec`.

Flat `package main` is sufficient at this size; no `cmd/` or `internal/` split.

## 4. Input/output design

Reading:
- Read line by line (`bufio.Reader`/`Scanner` with an explicit max line size, e.g. 10 MiB;
  a longer line is an error, not a silent truncation).
- Strip trailing `\r\n` / `\n` (handle CRLF input).
- Skip completely blank lines silently (covers trailing-newline convention; not an error).

Validation — a record is valid iff:
- The line parses as a JSON **object** (arrays, scalars, and malformed JSON are invalid).
- `event_id` is present, is a JSON string, and is non-empty. `null` counts as missing.
- `timestamp` is present and is a JSON number with an integer value that fits int64
  (`1700000000` OK; `1.5`, `"1700000000"`, `null`, and out-of-int64-range numbers invalid).
- Extra fields are allowed and ignored for validation.

Implementation approach: unmarshal into `map[string]json.RawMessage` (or a struct using
`json.Number`) so type and integer-ness can be checked explicitly rather than relying on
struct-tag coercion quirks.

Dedup:
- In-memory `map[string]struct{}` keyed by `event_id`; first occurrence wins; later
  duplicates are silently skipped (no stderr noise for legitimate duplicates).
- No cross-run persistence, per spec.

Output:
- For each valid unique event, write the **original trimmed line bytes** plus `\n`.
  This is lossless: all fields, values, and single-line format are preserved exactly.
- Streaming writes preserve first-occurrence order naturally; no buffering of all events.

## 5. Error handling and exit codes

- Per-line errors (malformed JSON, missing/invalid required fields, non-object line, line
  too long): print `line N: <reason>` to **stderr**, skip the line from output, and
  **continue processing** the remaining lines.
  - Rationale (decision): "exit 1 if *any* line is malformed" implies every line is checked,
    so fail-fast is not required; continue-on-error surfaces all problems at once and still
    emits the valid events. Fail-fast is the noted alternative.
- Exit code **1** if one or more line errors occurred, or on file open/read/write failure,
  or on flag misuse (map `flag.ContinueOnError` failures to 1, overriding the default 2).
- Exit code **0** only if every input line was valid (blank lines allowed) and all I/O
  succeeded.
- On exit 1, valid unique events are still written — the exit code signals "bad input
  existed", not "output is empty".

## 6. CLI interface

```
go-event-dedup [-i input_file] [-o output_file]
```

- No `-i`: read stdin. No `-o`: write stdout.
- `-i <file>`: read from the file (open error -> stderr + exit 1). If stdin is also piped,
  `-i` wins and stdin is ignored (documented behavior).
- `-o <file>`: create/truncate and write to the file (write error -> stderr + exit 1).
- `-h`: usage text, exit 0.

## 7. Tests

Unit (`dedup_test.go`, table-driven):
1. Task example (4 lines, one duplicate) -> 3 events in order evt-001, evt-002, evt-003.
2. All-duplicate input -> empty output, no line errors.
3. Empty input -> empty output, no line errors.
4. Missing `event_id` -> line error.
5. Missing `timestamp` -> line error.
6. `event_id` wrong type (number) -> line error.
7. `timestamp` wrong type (string) -> line error.
8. `timestamp` float (`1.5`) -> line error.
9. Malformed JSON (`{not json`) -> line error.
10. JSON array / scalar line -> line error.
11. `null` for a required field -> line error.
12. Extra fields preserved verbatim in the output line.
13. CRLF line endings handled.
14. Blank lines ignored (not errors).
15. Duplicate keyed by `event_id` only — a repeated `event_id` with different `data` is
    still skipped.
16. Large in-range integer timestamps OK; out-of-int64-range -> line error.
17. Order preserved across many events with interleaved duplicates.

End-to-end (`main_test.go`; build the binary once in `TestMain`, run via `os/exec`):
18. Pipe the task example via stdin -> stdout matches expected output, exit 0.
19. `-i`/`-o` file mode -> output file matches expected content, exit 0.
20. Mixed valid/invalid input -> valid events on stdout, `line N:` diagnostics on stderr,
    exit 1.
21. Missing input file -> exit 1.
22. Unknown/invalid flag -> exit 1.

Quality gates: `gofmt -l .` empty, `go vet ./...` clean, `go test ./...` passes.

## 8. Build and verification steps

1. `gofmt -w .` and `go vet ./...`
2. `go build ./...` (produces `go-event-dedup` binary)
3. `go test ./...`
4. Manual smoke test:
   `printf '{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}\n{"event_id":"evt-001","timestamp":1700000000,"data":"purchase"}\n' | ./go-event-dedup`
   -> one output line, exit 0; and a run with one bad line -> exit 1.

## 9. Acceptance criteria

- AC1: `go build ./...` succeeds with module `go-event-dedup`; `go.mod` has no external
  dependencies (standard library only).
- AC2: CLI supports `-i <file>` / `-o <file>` and defaults to stdin/stdout; the pipe form
  `cat events.json | go-event-dedup > unique_events.json` works.
- AC3: Output contains each valid unique event exactly once, one JSON object per line, in
  first-occurrence order; duplicates (same `event_id`) are skipped.
- AC4: Records missing `event_id` (string) or `timestamp` (integer), wrong-typed required
  fields, and malformed JSON lines are rejected and reported on stderr with line numbers.
- AC5: Exit code is 0 iff all input lines were valid (blank lines allowed) and I/O
  succeeded; otherwise 1.
- AC6: Each output line preserves the original record content (all fields intact).
- AC7: `go test ./...` passes and covers the unit and end-to-end cases listed in section 7.
- AC8: `go vet ./...` clean and `gofmt -l .` reports nothing.

## 10. Out of scope

- Cross-run / persisted dedup state, sorting, filtering, multi-file or glob input,
  concurrency, JSON-schema validation beyond the two required fields, gzip/streaming
  compression.
