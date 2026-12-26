# Implementation Plan: go-event-dedup

A small Go CLI that reads event records (one JSON object per line), validates them, and emits only the first occurrence of each `event_id`, in first-occurrence order. Go standard library only.

## Requirements recap

- Input: one JSON object per line from stdin, or from a file via `-i <input_file>`.
- Output: unique events as single-line JSON to stdout, or to a file via `-o <output_file>`; original first-occurrence order preserved.
- Validation: every record must have `event_id` (string) and `timestamp` (integer). Extra fields allowed and preserved.
- Idempotency: duplicates (same `event_id` seen earlier in the run) are skipped; state is in-memory only, per run.
- Exit codes: `0` on success; `1` if any line is malformed JSON, missing a required field, or has a wrong-typed required field.

## Design decisions

1. **Structure — two files, one package.**
   - `main.go`: CLI wiring only. Flag parsing (`-i`, `-o`), opening files, calling the core function, mapping results to exit codes.
   - `dedup.go`: core logic as a pure function over `io.Reader`/`io.Writer` so it is fully unit-testable without subprocesses.
   - `go.mod` already exists (`module go-event-dedup`, `go 1.24.13`); no changes, no external dependencies.

2. **Core function signature (in `dedup.go`).**
   `Process(r io.Reader, w io.Writer) (valid, skipped, invalid int, err error)` — streams input, writes unique valid events to `w`, returns counters. The CLI layer derives the exit code: `0` iff `invalid == 0` and no I/O error.

3. **Parsing strategy.**
   - Read line-by-line with `bufio.Scanner` (raise the buffer limit to ~1 MB to tolerate long lines; `ScanLines` also strips `\r`, handling CRLF).
   - Skip blank/whitespace-only lines silently (not errors).
   - Decode each line with `json.NewDecoder` + `UseNumber()` into a small struct: `EventID string` (`json:"event_id"`), `Timestamp json.Number` (`json:"timestamp"`).
   - `event_id` must be present and a JSON string; `timestamp` must be present and a JSON integer literal (verified via `strconv.ParseInt` on the `json.Number` text, so `1.5` or `1e3` are rejected). Missing fields, `null`, or wrong types are invalid.
   - Unknown/extra fields are accepted and ignored for validation.

4. **Output fidelity.** Emit the original trimmed input line verbatim for each valid unique event. This preserves extra fields, field order, and exact numeric formatting (re-marshaling through `map[string]any` would corrupt large integers into float notation and reorder keys).

5. **Dedup.** `map[string]struct{}` of seen `event_id`s. A repeated `event_id` is skipped even if its payload differs — identity is `event_id` alone, per spec.

6. **Error handling.** Malformed lines do not abort the run: processing continues, each failure is reported to stderr as `line N: <reason>`, valid unique events are still written, and the process exits `1` at the end if any line was invalid. Rationale: satisfies "exit 1 if any line is malformed" while keeping the tool useful on mostly-valid input. Duplicates never cause errors.

7. **CLI semantics.**
   - `-i` omitted → read stdin; `-o` omitted → write stdout. Both given → file-to-file mode.
   - Unreadable input file / unwritable output file / unknown flags → message on stderr, exit `1`.
   - Exit code is always `0` or `1` per spec.

## File layout

```
go.mod            (exists — unchanged)
main.go           flag parsing, I/O wiring, exit codes
dedup.go          Process() core function + validation
dedup_test.go     table-driven unit tests for Process()
main_test.go      tests for run()-style entry point (args + streams -> exit code)
```

To keep `main.go` testable without spawning subprocesses, factor the body of `main` into `run(args []string, stdin io.Reader, stdout, stderr io.Writer) int`; `main()` just calls `os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))`.

## Implementation steps

1. `dedup.go`: implement `Process` — scanner loop, blank-line skip, per-line decode with `UseNumber`, validation of `event_id`/`timestamp`, seen-map dedup, verbatim line output, stderr error reporting with line numbers, counters.
2. `main.go`: implement `run()` — `flag.FlagSet` with `-i`/`-o` string flags, stream selection (stdin/stdout or files via `os.Open`/`os.Create` with cleanup), call `Process`, return `1` if `invalid > 0` or I/O error else `0`; wire `main()` to `os.Exit`.
3. `dedup_test.go`: table-driven tests (cases below).
4. `main_test.go`: tests for `run()` covering flag handling, file mode, stdin/stdout mode, and exit codes (using `t.TempDir()` for files, in-memory buffers for streams).
5. Run `gofmt -l .`, `go vet ./...`, `go test ./...` and fix anything flagged.

## Edge cases to cover

- Empty input → empty output, exit 0.
- No trailing newline on last line.
- CRLF line endings.
- Lines longer than the default scanner buffer (test with a >64 KB line).
- `timestamp` given as float (`1.5`), string (`"1700000000"`), bool, or `null` → invalid.
- `event_id` missing, `null`, or non-string → invalid.
- Duplicate `event_id` with different payload → second one skipped, no error.
- Mix of invalid and valid lines → valid ones still emitted, exit 1.
- Extra unknown fields pass through untouched.
- Non-object JSON (e.g. `[1,2]`, `"str"`, `42`) → invalid.

## Tests

Unit (dedup_test.go), table-driven over `Process`:
- Happy path with the spec's example input: 3 unique events out, duplicate `evt-001` skipped, order `evt-001, evt-002, evt-003`.
- All-duplicates input → only first kept.
- Malformed JSON line → error counted, not written, others still processed.
- Each missing/wrong-typed required-field case from the edge list.
- Blank lines and empty input.
- Large line (>64 KB) accepted.
- Verbatim output check: extra fields and integer formatting unchanged in output lines.

CLI (main_test.go), via `run()`:
- stdin→stdout pipe mode, exit 0.
- `-i`/`-o` file mode, contents verified.
- Invalid line present → exit 1 with valid output still produced.
- Missing input file → exit 1, message on stderr.
- Unknown flag → exit 1.

## Acceptance criteria

1. `cat events.json | go run . > unique.json` prints each valid unique event as one line of JSON, in first-occurrence order; duplicates removed.
2. `go run . -i events.json -o unique.json` produces the same result via files.
3. Given the spec's example input (3 lines, one duplicate), output contains exactly `evt-001`, `evt-002`, `evt-003` lines in that order and the exit code is 0.
4. Any line that is malformed JSON, missing `event_id` or `timestamp`, or has a non-string `event_id` / non-integer `timestamp` causes exit code 1, with a `line N: reason` message on stderr; all other valid unique events are still emitted.
5. Duplicated `event_id`s never affect the exit code.
6. Exit code is 0 for empty input and for input with only blank lines.
7. Extra fields in input records appear unchanged in output; numeric `timestamp` values are byte-identical to input.
8. `gofmt -l .` reports nothing, `go vet ./...` is clean, and `go test ./...` passes with no external dependencies (`go.mod` unchanged).
