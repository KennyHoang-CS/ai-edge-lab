# Demo Task: Go Event Deduplication Service

## Task description for factory.py

Write a small Go CLI application that processes event records and ensures idempotency. The application must:

1. **Read event records from stdin** (one JSON object per line)
2. **Validate each record has required fields**: `event_id` (string) and `timestamp` (integer)
3. **Track seen event IDs** in memory during a single run
4. **Output only unique events** - skip duplicates (same `event_id` seen before)
5. **Output format**: Each valid unique event as JSON on a single line, preserving original order of first occurrence
6. **Exit codes**: 0 on success, 1 if any line is malformed JSON or missing required fields

## CLI Interface

```
go-event-dedup -i <input_file> -o <output_file>
```

or pipe via stdin/stdout:
```
cat events.json | go-event-dedup > unique_events.json
```

## Example

**Input** (events.json):
```json
{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}
{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}
{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}  // duplicate
{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}
{"bad_record": "missing event_id and timestamp"}
```

**Output** (unique_events.json):
```json
{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}
{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}
{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}
```

The last record should cause exit code 1 (malformed - missing required fields).

## Hints (for OpenCode implementer)

- Use `encoding/json` for JSON parsing
- Use `bufio.Scanner` for line-by-line stdin processing
- Store seen `event_id` values in a `map[string]bool`
- Track if any errors occurred and set exit code accordingly
- `os.Args` for CLI argument parsing, or `flag` package

## Acceptance Criteria (for go test)

1. Unique events are output in original first-occurrence order
2. Duplicate event_ids are silently skipped
3. Records missing `event_id` or `timestamp` cause exit code 1
4. Malformed JSON causes exit code 1
5. Empty input produces empty output with exit code 0