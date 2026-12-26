# Implementation Plan: go-event-dedup CLI

A Go CLI (standard library only) that reads newline-delimited JSON event records, validates them, and emits only the first occurrence of each `event_id`, in first-occurrence order.

## 1. Scope & Contracts

- Input: one JSON object per line (NDJSON), read from stdin or `-i <input_file>`.
- Required fields per record: `event_id` (string), `timestamp` (integer). Extra fields are preserved.
- Output: one JSON object per line, in first-occurrence order, to stdout or `-o <output_file>`.
- Exit codes: `0` on success; `1` if any line is malformed JSON, not a JSON object, or missing/ill-typed required fields (and also for I/O or usage errors, so the contract stays strictly 0/1).

### Design decisions (documented behavior for ambiguous cases)

- D1. Both `-i` and `-o` optional; default is stdin → stdout. `-i` alone reads a file and writes stdout; `-o` alone reads stdin and writes a file. Mixing is allowed.
- D2. Invalid lines are skipped (not emitted) but processing continues over all remaining lines; any invalid line forces exit code 1 at the end. Each error is reported on stderr with its line number.
- D3. Valid unique records are re-emitted as the original trimmed line (byte-preserving, avoids re-marshal key reordering).
- D4. Blank/whitespace-only lines are skipped and are not errors (they are not event records).
- D5. Validation of `timestamp` integer: decode with `json.Number`; the token must parse as a base-10 integer with no fractional part or exponent (e.g. `1700000000` ok; `1.5`, `1e3`, `"1700000000"`, `null` invalid). `event_id` must be a JSON string (non-empty check not required; empty string is a valid ID).
- D6. Dedup state is a `map[string]struct{}` of `event_id`s, in-memory only, single run.
- D7. Empty input (zero lines) is success: exit 0, empty output.

## 2. Project Structure

Module `go-event-dedup` (already in go.mod, Go 1.24). Files:

- `main.go` — CLI entry: flag parsing (`-i`, `-o`), open input/output (stdin/stdout defaults), error reporting to stderr, exit code wiring. Keep `main` thin; call into a testable core.
- `dedup.go` — core logic, I/O-free:
  - `type Event struct { ... }` with custom decoding for integer `timestamp` via `json.Number`.
  - `ValidateLine(line []byte) (eventID string, ok bool, err error)` — decode + validate one line.
  - `Dedup(in io.Reader, out io.Writer) (stats, error)` — scan lines (bufio.Scanner, large-buffer safe), skip blanks, validate, emit first occurrences, collect per-line errors.
  - `type Stats struct{ Total, Unique, Duplicates, Invalid int }`.
- `dedup_test.go` — unit tests (table-driven, stdlib `testing` only).
- `main_test.go` — integration tests driving the built binary or `Dedup` via in-memory pipes; also `-i`/`-o` file round-trip using `t.TempDir()`.

## 3. Implementation Steps

1. Scaffold `main.go`: `flag.String("i", "", ...)`, `flag.String("o", "", ...)`, resolve readers/writers per D1, propagate exit codes.
2. Implement `dedup.go` validation: `json.Unmarshal` into a probe struct using `json.RawMessage`/`json.Number`; enforce object shape, string `event_id`, integer `timestamp` per D5. Non-object top-level values (arrays, scalars) are invalid.
3. Implement the streaming dedup loop: maintain seen-set, write passing lines + "\n" to output, tally stats, accumulate errors with line numbers (cap stderr messages, e.g. first 100, to avoid flooding).
4. Wire stderr diagnostics and exit code: exit 1 if any invalid line or any I/O error.
5. Write tests (section 4) and run `gofmt`, `go vet`, `go test ./...`.
6. Manual smoke test with the example from the spec (pipe mode and file mode).

## 4. Test Plan (stdlib `testing` only)

Unit tests for `ValidateLine` / `Dedup`, table-driven:

- T1. Happy path: spec example input → 3 unique lines, evt-003 order preserved (first-occurrence order: evt-001, evt-002, evt-003), duplicate evt-001 skipped.
- T2. Order: shuffled/interleaved duplicates keep first-occurrence output order.
- T3. Missing `event_id` → invalid; missing `timestamp` → invalid; `timestamp` as string `"1700000000"` → invalid; `timestamp` as float `1.5` → invalid; `event_id` as number → invalid; line is `[]` or `"str"` → invalid; `not json` → invalid.
- T4. Mixed input: valid + invalid lines → valid uniques emitted, invalid skipped, invalid count correct.
- T5. All-duplicates input → only first line emitted.
- T6. Empty input and blank-lines-only input → exit-0 semantics, empty output.
- T7. No trailing newline on last line still processed.
- T8. CRLF line endings handled (trim `\r`).
- T9. Extra fields preserved verbatim in output (byte-preservation, D3).
- T10. Large-ish input (e.g. 10k lines) for scanner correctness/perf sanity.

Integration tests:

- T11. `Dedup` over `strings.Reader` → `bytes.Buffer`, assert exact output bytes and stats.
- T12. File mode: write input to temp file, run core with `-i`/`-o` equivalents, verify output file contents and exit behavior; missing input file → exit 1 with stderr message.
- T13. Exit code: any invalid line ⇒ caller observes failure signal (error/exit 1); all-valid ⇒ success.

## 5. Acceptance Criteria

- A1. `cat events.json | go-event-dedup > unique_events.json` works; output matches the spec example (evt-001, evt-002, evt-003; duplicate evt-001 skipped).
- A2. `go-event-dedup -i in.json -o out.json` produces identical output to pipe mode for the same input.
- A3. Output lines are valid JSON objects, one per line, newline-terminated, in first-occurrence order; original field bytes preserved.
- A4. Duplicate `event_id`s (any later occurrence) never appear in output; first occurrence always appears exactly once.
- A5. Records missing `event_id` or `timestamp`, with wrong types, malformed JSON, or non-object JSON are excluded from output.
- A6. Exit code 0 iff every non-blank line was valid; exit code 1 if any line is invalid or any I/O/usage error occurs; errors carry line numbers on stderr.
- A7. In-memory dedup only; no files, no network, no env vars; single run state.
- A8. Standard library only — no third-party imports anywhere (verifiable via `go.mod` having no requires).
- A9. `gofmt -l .` empty, `go vet ./...` clean, `go test ./...` passes with all tests in section 4 green.
- A10. Binary builds via `go build` as `go-event-dedup`; `-h` prints usage describing `-i`/`-o` and pipe mode.
