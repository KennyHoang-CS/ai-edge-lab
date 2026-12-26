# Implementation Plan: go-event-dedup

Go CLI that reads JSON Lines event records, validates them, and emits only
unique events (deduplicated by `event_id`, first-occurrence order preserved).

## Constraints

- Go standard library only; module `go-event-dedup`, Go 1.24 (per go.mod).
- Exactly two source files: `main.go` and `main_test.go` (package `main`).
  No `dedup.go` / `dedup_test.go` / any other `.go` file.
- Core processing is pure over `io.Reader` / `io.Writer`; errors go to an
  injected `errOut io.Writer`, never hardcoded `os.Stderr`, so everything is
  unit-testable in `main_test.go` without spawning processes.
- Exit codes: 0 on success, 1 on any failure (malformed/invalid line, file
  error, bad flag, write error). Spec defines only 0/1, so all failures map
  to 1.

## File layout

```
main.go       # types, validation, process(), run(), main()
main_test.go  # all unit tests (pure-function + CLI-seam tests)
go.mod        # already exists — unchanged
```

## main.go design

### 1. Validation model (verified against go1.24.13 encoding/json)

Validate each line by unmarshaling into:

```go
type rawEvent struct {
    EventID   *string `json:"event_id"`
    Timestamp *int64  `json:"timestamp"`
}
```

A line is **valid** iff unmarshal succeeds AND `EventID != nil` AND
`*EventID != ""` AND `Timestamp != nil`. Verified behavior:

| Line shape                                            | Outcome                                            |
|-------------------------------------------------------|----------------------------------------------------|
| `{"event_id":"a","timestamp":1700000000}`             | valid                                              |
| `event_id` missing or `null`                          | invalid (nil pointer → "missing required field")   |
| `event_id` not a string (number, bool, object, array) | invalid (`*json.UnmarshalTypeError`, Field="event_id") |
| `event_id` empty string `""`                          | invalid (explicit check — design decision D3)      |
| `timestamp` missing or `null`                         | invalid (nil pointer)                              |
| `timestamp` float (`1.5`), string (`"1700..."`), exp (`1e3`), or > int64 | invalid (unmarshal type error)         |
| Malformed syntax or trailing garbage after value      | invalid (unmarshal error)                          |
| Line is not a JSON object (number/string/array/bool)  | invalid (unmarshal type error)                     |
| Extra fields (`"data": ...`)                          | ignored by validation; preserved in output (D1)    |

`*json.UnmarshalTypeError.Field` gives the offending field name for
diagnostics.

### 2. Core function

```go
// process reads newline-delimited JSON from in, validates and deduplicates,
// and writes each valid unique event as one line to out. Per-line problems
// are reported to errOut with 1-based line numbers. Returns nil if every
// non-blank line was valid; otherwise an error summarizing the failure.
func process(in io.Reader, out io.Writer, errOut io.Writer) error
```

Algorithm:

1. Read with `bufio.Reader.ReadString('\n')` (not `bufio.Scanner`, to avoid
   its 64 KiB token limit); handle a final line without trailing newline and
   `io.EOF`.
2. Per raw line: strip trailing `\r` (CRLF tolerance), `strings.TrimSpace`.
   If the result is empty, skip silently (D2).
3. Validate via `rawEvent` (rules above). On failure: write
   `line %d: %v` to `errOut`, increment `badCount`, continue — the line is
   neither emitted nor added to the seen set.
4. Dedup: `seen := map[string]struct{}` **local to each process() call**
   (no package-level state; D6). If `event_id` already seen, skip silently.
5. Otherwise write the trimmed line verbatim + `"\n"` to `out` (D1) and mark
   seen.
6. Propagate any write error from `out` (wrap and return).
7. If `badCount > 0`, return `fmt.Errorf("%d invalid line(s)", badCount)`;
   else return nil. Valid unique events are still written before returning
   the error (D5) — exit code signals failure, output stays useful.

### 3. CLI seam

```go
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int
func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
```

- `flag.NewFlagSet("go-event-dedup", flag.ContinueOnError)` with
  `-i` (input file) and `-o` (output file) string flags. Parse errors (and
  `-h`) → usage to stderr, return 1.
- `-i` unset → read stdin; `-o` unset → write stdout. If `-i` is set it
  replaces stdin (a piped stdin is not also read).
- File open/create failures → message to stderr, return 1.
- Wrap the output in a `bufio.Writer`; flush and check the error before
  exiting; close the output file and check its error too.
- `process` returns nil → 0; non-nil → 1 (diagnostics already on stderr).

Imports: `bufio`, `encoding/json`, `errors`/`fmt`, `flag`, `io`, `os`,
`strings`. Nothing else.

## Design decisions (explicit, and tested)

- **D1 — Output is the raw input line, trimmed, echoed verbatim.**
  Re-marshaling a struct would drop unknown fields (`"data"`), reorder keys,
  and reformat numbers. Echoing preserves the original record exactly.
- **D2 — Blank/whitespace-only lines are skipped silently**, not errors.
- **D3 — Empty-string `event_id` is rejected.** Otherwise every empty-ID
  event would collapse into one dedup bucket, which is never intended.
- **D4 — Dedup key is `event_id` only.** A later record with the same
  `event_id` but different payload is a duplicate; the first occurrence wins.
- **D5 — Error aggregation, not fail-fast.** All lines are processed, every
  bad line is reported to errOut, valid unique events are still written, and
  the process exits 1 at the end. Duplicates never affect the exit code.
- **D6 — No global mutable state.** The seen set lives inside `process()`,
  so repeated calls are independent (tested).
- **D7 — The `// duplicate` comment in the spec example is illustrative.**
  Input is strict JSON Lines; comments are malformed lines → exit 1.
- **D8 — `timestamp` must fit int64**; overflow is invalid (verified).

## main_test.go design

Helper: `runProcess(t, input string) (out, errOut string, err error)` using
`strings.Reader` + two `bytes.Buffer`s. Table-driven where noted.

Pure-function tests (process):

1. `TestProcessExampleFromSpec` — the spec's 4-line example → exactly 3
   output lines (`evt-001`, `evt-002`, `evt-003`) in first-occurrence order,
   nil error.
2. `TestProcessDedupFirstOccurrenceWins` — same `event_id` with different
   `data`/`timestamp` → only the first is emitted (D4).
3. `TestProcessPreservesRawLine` — extra fields, key order, and inner
   spacing survive byte-identically in output (D1).
4. `TestProcessInvalidLines` — table: missing/null/non-string/empty
   `event_id`; missing/null/float/string/`1e3`/overflow `timestamp`;
   malformed syntax; trailing garbage; non-object lines (number, string,
   array, bool). Each: error returned, nothing emitted for that line,
   errOut contains `line N:`.
5. `TestProcessValidLines` — table of valid shapes (incl. negative and
   zero timestamps, extra fields) all emitted.
6. `TestProcessBlankLinesIgnored` — blank and whitespace-only lines between
   events → skipped, nil error (D2).
7. `TestProcessCRLF` — `\r\n` input → clean `\n` output.
8. `TestProcessNoTrailingNewline` — last line without `\n` is processed.
9. `TestProcessEmptyInput` — empty reader → empty output, nil error.
10. `TestProcessAllDuplicates` — every line same ID → empty output, nil
    error (exit-0 semantics).
11. `TestProcessErrDiagnostics` — several bad lines → one errOut message
    each, correct 1-based line numbers; valid lines unaffected.
12. `TestProcessRepeatable` — call process twice on identical input →
    identical output (no global state, D6).
13. `TestProcessWriteError` — failing `out` writer → error returned.

CLI-seam tests (run):

14. `TestRunFileFlags` — temp input/output files → exit 0, output file
    contains the deduplicated events.
15. `TestRunStdinStdout` — no flags → stdin→stdout, exit 0.
16. `TestRunInvalidLineExitCode` — bad line via stdin → exit 1, valid
    unique events still on stdout, diagnostics on stderr.
17. `TestRunFileErrors` — nonexistent `-i` file and unwritable `-o` path →
    exit 1 with stderr message.
18. `TestRunBadFlag` — unknown flag → exit 1, usage on stderr.

## Acceptance criteria

- **AC1** `cat events.json | go-event-dedup > unique.json` on the spec
  example prints exactly the 3 unique events in first-occurrence order and
  exits 0.
- **AC2** `go-event-dedup -i in.json -o out.json` produces the same result
  as AC1 via files; out.json contains only unique events.
- **AC3** Duplicate `event_id`s (even with different payloads) appear only
  as their first occurrence; dedup is by `event_id` alone.
- **AC4** Each output line is byte-identical to the trimmed input line
  (extra fields, key order, number formatting preserved).
- **AC5** Every invalid category in the validation table is skipped with a
  `line N: ...` diagnostic on stderr; the run still emits all valid unique
  events and exits 1.
- **AC6** Exit 0 when all lines are valid (duplicates and blank lines are
  not errors); empty input → empty output, exit 0.
- **AC7** CRLF line endings, a missing final newline, and blank lines are
  all handled per D2.
- **AC8** `gofmt -l .` empty, `go vet ./...` clean, `go test ./...` passes;
  stdlib only; repo contains only `go.mod`, `main.go`, `main_test.go`
  (plus this PLAN.md).
- **AC9** `process` has no package-level mutable state (repeatable test).
- **AC10** CLI: `-i`/`-o` optional, defaulting to stdin/stdout; file and
  flag errors exit 1 with a stderr message; success exits 0.
- **AC11** `go build -o go-event-dedup .` produces the binary and the AC1
  smoke test passes end-to-end with real exit codes.

## Verification commands

```
gofmt -l .                     # expect no output
go vet ./...
go test ./... -count=1 -v      # all tests above pass
go build -o go-event-dedup .
printf '%s\n' \
  '{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}' \
  '{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}' \
  '{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}' \
  '{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}' \
  | ./go-event-dedup; echo "exit=$?"   # 3 lines, exit=0
```

## Out of scope

Persistence or cross-run dedup (spec: in-memory, single run), concurrency,
timestamp filtering/sorting, extra CLI flags (verbose/stats), and compression
of the seen-set (memory is O(unique event IDs) per run, which the spec
accepts).
