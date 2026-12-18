# 01 — Self-Healing OpenCode Loop: Log Analyzer

Small Stage 1 utility that parses messy server logs and outputs a JSON summary (error counts, malformed lines, status/level counts, and top failing endpoints). It is designed to tolerate mixed formats (ISO, Apache/Nginx, syslog-like), malformed timestamps, and missing/invalid status codes.

## Files

- `log_analyzer.py` — parser + CLI entrypoint
- `test_log_analyzer.py` — pytest unit tests (edge cases)
- `sample.log` — 15-line messy sample input

## Run the analyzer

From this folder:

```bash
python log_analyzer.py sample.log
```

Pretty JSON:

```bash
python log_analyzer.py sample.log --pretty
```

Limit top failing endpoints:

```bash
python log_analyzer.py sample.log --top 3
```

You can also pipe logs via stdin:

```bash
type sample.log | python log_analyzer.py
```

## Run tests

From this folder:

```bash
python -m pytest -q
```

Or from the repo root:

```bash
python -m pytest -q 01-opencode-loop
```