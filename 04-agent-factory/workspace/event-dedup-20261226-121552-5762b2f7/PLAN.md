# Implementation Plan: go-event-dedup

A small Go CLI that reads newline-delimited JSON event records, validates them,
drops duplicate `event_id`s within a single run, and writes the unique events
in first-occurrence order.

## 1. Scope and Constraints

- Language: Go (toolchain available: 1.24.13), existing module `go-event-dedup` (`go.mod`, go 1.24.13).
- Standard library only: `flag`, `bufio`, `encoding/json`, `fmt`, `os`, `io`, `errors`. No third-party deps in `go.mod`.
- Single run = single dedup scope (in-memory `map`); no persistence between runs.
- No code in this document; this is the plan only.

## 2. CLI Contract

Invocation (two modes, mutually exclusive input sources):

- File mode:  `go-event-dedup -i <input_file> -o <output_file>`
- Pipe mode:  `cat events.json | go-event-dedup > unique_events.json` (default: read stdin, write stdout)

Behavior:

- `-i` and `-o` are optional; `-o` requires `-i`. Unknown flags, `-o` without `-i`, or unopenable files exit with code 2 and a usage/error message on stderr.
- Exit codes: **0** success (including runs that contained duplicates); **1** if any input line was malformed JSON or missing/invalid required fields; **2** for usage/IO setup errors (Go `flag` convention for bad flags).
- Diagnostics for bad lines go to stderr with 1-based line numbers; stdout/output file contain only valid unique events.
- Input/output are streamed line by line (`bufio`), never fully buffered, so arbitrarily large files work with memory proportional to the number of *unique* event IDs.

## 3. Design Decisions (ambiguities resolved)

1. **Bad lines do not abort the run.** Every line is processed; valid unique events are still emitted, all bad lines are reported to stderr with line numbers, and the process exits 1 at the end. Rationale: one pass surfaces every bad record; matches "exit 1 *if any* line is malformed". (Alternative rejected: fail-fast on first bad line — simpler but hides downstream errors.)
2. **Line model.** A record is one physical line. Whitespace-only lines are skipped silently (not errors). Any other unparseable line is an error. Trailing garbage after a JSON value (e.g. `{} extra`) is an error.
3. **Validation = typed decode.** Decode each line into a struct with `EventID string` and `Timestamp int64` (JSON tags `event_id`, `timestamp`). This makes `encoding/json` enforce types: a string `event_id`, a float or string `timestamp` (`1.5`, `"1700000000"`), or a missing field all fail to decode → error line.
4. **Empty `event_id` is invalid.** A missing-or-empty-string `event_id` cannot serve as a dedup key; treat `""` the same as absent (error).
5. **Unknown extra fields are preserved.** Re-encode the original raw line bytes (trimmed of the trailing newline) rather than re-marshal a struct, so `"data"` and any future fields survive byte-for-byte. Only the `event_id`/`timestamp` fields drive validation and dedup.
6. **Dedup key.** First valid occurrence of an `event_id` is emitted; every later occurrence is silently skipped (no error, exit code unaffected). Duplicate detection uses `map[string]struct{}` (zero-value struct, no allocation per entry beyond the key).
7. **Ordering.** Output order = order of first occurrence of each valid `event_id` in the input. No sorting.
8. **Large lines.** `bufio.Scanner` with an explicitly raised buffer (e.g. 1 MB max token) so long JSON lines don't fail; document the limit.
9. **Output file** is created/truncated on open; partial output remains on disk if the run exits 1 (consistent with decision 1).

## 4. Code Layout

```
go.mod                 (exists; unchanged)
main.go                package main: flag parsing, file/stdin/stdout wiring, exit codes
dedup.go               package main: core logic — line validation + dedup filter
dedup_test.go          unit + integration tests (table-driven, stdlib testing only)
testdata/              small fixture files for end-to-end tests
```

Rationale: a flat two-file `package main` keeps the CLI trivial while putting all logic in pure functions (`io.Reader` in, `io.Writer` out) that tests exercise without spawning the binary. No `internal/` indirection needed at this size.

### Component responsibilities

- **`dedup.go`**
  - `type Event struct { EventID string `json:"event_id"`; Timestamp int64 `json:"timestamp"` }` — validation-only view of a record.
  - `validateLine(raw []byte) (*Event, error)` — unmarshal into `Event`; error on bad JSON, wrong types, missing fields, empty `event_id`. Returns the decoded view; caller keeps `raw` for output.
  - `type Deduper struct { seen map[string]struct{} }` with `Keep(id string) bool` — true if first occurrence.
  - `Process(in io.Reader, out io.Writer, errOut io.Writer) Stats` — streams lines: skip blank; validate; on error write `line N: <reason>` to `errOut`, count error; on success, if `Keep`, write trimmed raw bytes + `\n` to `out`. Returns `Stats{Read, Valid, Unique, Duplicates, Errors int}`.
- **`main.go`**
  - Parse `-i`, `-o`; resolve sources (stdin/stdout or files); call `Process`; on `Stats.Errors > 0` exit 1, else 0. IO-open failures exit 2 with a stderr message. Wrap `os.Stdout`/`os.Stderr` in `bufio.Writer`/`Scanner`; flush before exit.

## 5. Implementation Steps

1. Add `dedup.go`: `Event`, `validateLine`, `Deduper`, `Process` per section 4.
2. Add `main.go`: flags, source/sink resolution, exit-code mapping, flushing.
3. Add `testdata/` fixtures: happy-path example from the spec, malformed-JSON line, missing-field lines, wrong-type lines, blank lines, empty input.
4. Write tests (section 6).
5. Verify: `gofmt -l .`, `go vet ./...`, `go test ./...`, plus manual smoke tests of both invocation modes and all exit codes (0 with duplicates, 1 with a bad line, 2 with a bad flag).

## 6. Test Plan (stdlib `testing` only, table-driven)

Unit — `validateLine`:
- valid record → ok, fields parsed (int64 timestamp round-trips).
- errors: not-JSON (`not json`), trailing garbage, missing `event_id`, missing `timestamp`, `event_id` numeric, `timestamp` string (`"170"`), `timestamp` float (`1.5`), empty-string `event_id`, empty object `{}`.

Unit — `Process` (bytes.Reader in, bytes.Buffer out):
- Spec example: 4 input lines → 3 output lines, exact expected bytes and order (`evt-001, evt-002, evt-003`).
- Duplicate-only input → single output, `Stats.Duplicates == 1`, `Errors == 0`.
- Empty input → empty output, zero stats.
- Blank/whitespace lines skipped without error.
- Mixed bad lines: bad lines reported to errOut with correct 1-based line numbers; valid uniques still emitted; `Stats.Errors` correct; caller maps to exit 1.
- First-occurrence ordering preserved when duplicates interleave with new IDs.
- Extra fields (`data`) preserved byte-for-byte in output.
- Large-ish input (e.g. 10k lines, many dupes) → correct counts (sanity, fast).

End-to-end (in `go test`, via `os/exec` on `go run`/built binary or by invoking `main`'s run function with args and captured stdio):
- `-i`/`-o` mode: output file content matches expectation; exit 0.
- Pipe mode: stdin→stdout identical to file mode output.
- Exit codes: 0 on clean run with duplicates; 1 when any line is malformed/invalid; 2 on `-o` without `-i` and unknown flag.
- Output file is truncated on rerun (no stale content).

## 7. Acceptance Criteria

The task is done when all of the following hold, verifiable by the commands listed:

1. **Builds clean.** `gofmt -l .` prints nothing; `go vet ./...` and `go build ./...` succeed.
2. **Stdlib only.** `go.mod` has no `require` directives.
3. **Spec example works.** Feeding the example from the task statement produces exactly:
   `{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}`,
   `{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}`,
   `{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}`
   — one per line, first-occurrence order, duplicate `evt-001` skipped.
4. **Both CLI modes.** `go-event-dedup -i in.json -o out.json` and `cat events.json | go-event-dedup > unique.json` produce identical output for the same input.
5. **Validation.** Lines that are malformed JSON or lack `event_id` (string) / `timestamp` (integer) are rejected: not emitted, reported on stderr with line number, and the process exits 1. Missing, wrongly-typed (float/string timestamp, non-string event_id), and empty `event_id` all count as missing/invalid.
6. **Dedup.** Repeated `event_id` values are emitted at most per first occurrence; duplicates alone never cause a nonzero exit.
7. **Ordering + fidelity.** Output preserves first-occurrence order and passes through unknown fields unchanged (byte-faithful lines).
8. **Exit codes.** 0 = success; 1 = any invalid line; 2 = usage/IO setup error. No other exit paths.
9. **Streaming.** Memory is O(unique IDs); a 100k-line input runs without buffering the whole file (verified by design + a 10k-line test).
10. **Tests.** `go test ./...` passes and covers every criterion above (unit tests for validation/dedup/process, e2e tests for both modes and all three exit codes).

## 8. Out of Scope

- Cross-run/persistent dedup, TTLs, sharding, concurrency flags.
- Schema validation beyond the two required fields.
- Sorting, filtering by timestamp range, output formatting/pretty-printing.
- Windows-specific path handling beyond what `os`/`flag` give for free.