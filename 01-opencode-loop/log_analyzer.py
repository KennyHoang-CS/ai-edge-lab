from __future__ import annotations

import argparse
import json
import re
from collections import Counter
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path
from typing import Any, Iterable

# Common timestamp patterns seen in mixed logs.
_TIMESTAMP_PATTERNS = [
    # ISO-like: 2026-04-09T12:34:56Z / 2026-04-09 12:34:56,123
    re.compile(
        r"(?P<ts>\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d{1,6})?(?:Z|[+-]\d{2}:?\d{2})?)"
    ),
    # Apache/Nginx: 10/Oct/2000:13:55:36 -0700
    re.compile(r"(?P<ts>\d{2}/[A-Za-z]{3}/\d{4}:\d{2}:\d{2}:\d{2} [+-]\d{4})"),
    # Syslog-ish: Apr  9 12:34:56 (year omitted)
    re.compile(r"(?P<ts>[A-Za-z]{3}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2})"),
    # Date only / loose: 2026/04/09 12:34:56
    re.compile(r"(?P<ts>\d{4}/\d{2}/\d{2}[ T]\d{2}:\d{2}:\d{2})"),
]

# Status code patterns. Prefer explicit HTTP status markers to avoid grabbing ports/IDs.
_STATUS_PATTERNS = [
    re.compile(r"\bstatus(?:=|:|\s+)(?P<status>[1-5]\d{2})\b", re.IGNORECASE),
    re.compile(r"\bHTTP/\d(?:\.\d)?\"?\s+(?P<status>[1-5]\d{2})\b", re.IGNORECASE),
    re.compile(r"\"\s*(?P<status>[1-5]\d{2})\s+\d+\s*\"", re.IGNORECASE),  # access log: "GET /x HTTP/1.1" 500 123
    re.compile(r"\bcode(?:=|:|\s+)(?P<status>[1-5]\d{2})\b", re.IGNORECASE),
    re.compile(r"\b(?P<status>[1-5]\d{2})\s+(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\b"),
]

# Endpoint/path patterns.
_ENDPOINT_PATTERNS = [
    re.compile(
        r"\b(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(?P<endpoint>https?://[^\s\"]+|/[^\s\"?]*)",
        re.IGNORECASE,
    ),
    re.compile(r"\b(?:path|endpoint|uri|url)(?:=|:)\s*\"?(?P<endpoint>/[^\"\s,]*)\"?", re.IGNORECASE),
    re.compile(r"\brequest=(?P<endpoint>/[^\s,]*)", re.IGNORECASE),
    re.compile(r"\"(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(?P<endpoint>/[^\s\"]*)", re.IGNORECASE),
]

_LEVEL_PATTERN = re.compile(r"\b(?P<level>TRACE|DEBUG|INFO|NOTICE|WARN|WARNING|ERROR|ERR|CRITICAL|FATAL|ALERT)\b", re.IGNORECASE)

# A bare 3-digit status as a last resort (line is short/simple).
# Avoid matching numbers that are part of IDs/timestamps/ports/brackets (e.g. app[123]:, :8080, ,122).
_BARE_STATUS_PATTERN = re.compile(r"(?<![\d:/\[,.-])(?P<status>[1-5]\d{2})(?![\d\]:.,-])")


@dataclass
class LogEntry:
    raw: str
    line_number: int
    timestamp: str | None
    status_code: int | None
    endpoint: str | None
    level: str | None
    malformed: bool
    message: str

    @property
    def is_error(self) -> bool:
        if self.status_code is not None:
            return self.status_code >= 400
        if self.level:
            return self.level.upper() in {"ERROR", "ERR", "CRITICAL", "FATAL", "ALERT"}
        # If we couldn't parse much, don't guess it as an error.
        return False

    @property
    def is_server_error(self) -> bool:
        return self.status_code is not None and 500 <= self.status_code <= 599

    @property
    def is_client_error(self) -> bool:
        return self.status_code is not None and 400 <= self.status_code <= 499


def _normalize_level(level: str | None) -> str | None:
    if not level:
        return None
    lvl = level.upper()
    if lvl == "WARN":
        return "WARNING"
    if lvl == "ERR":
        return "ERROR"
    return lvl


def parse_timestamp(text: str) -> str | None:
    for pattern in _TIMESTAMP_PATTERNS:
        match = pattern.search(text)
        if not match:
            continue
        ts = match.group("ts").strip()
        # Normalize common forms; keep original if parsing fails (malformed but present).
        for fmt in (
            "%Y-%m-%dT%H:%M:%S.%fZ",
            "%Y-%m-%dT%H:%M:%SZ",
            "%Y-%m-%dT%H:%M:%S.%f%z",
            "%Y-%m-%dT%H:%M:%S%z",
            "%Y-%m-%dT%H:%M:%S.%f",
            "%Y-%m-%dT%H:%M:%S",
            "%Y-%m-%d %H:%M:%S,%f",
            "%Y-%m-%d %H:%M:%S.%f",
            "%Y-%m-%d %H:%M:%S",
            "%Y/%m/%d %H:%M:%S",
            "%d/%b/%Y:%H:%M:%S %z",
        ):
            try:
                dt = datetime.strptime(ts.replace(",", "."), fmt) if "%f" in fmt else datetime.strptime(ts, fmt)
                # Return ISO-8601 for consistency.
                if dt.tzinfo is None:
                    return dt.isoformat()
                return dt.isoformat()
            except ValueError:
                continue
        # Syslog format has no year; keep as-is.
        if re.fullmatch(r"[A-Za-z]{3}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2}", ts):
            return ts
        # Unparseable but looked like a timestamp.
        return ts
    return None


def parse_status_code(text: str) -> int | None:
    for pattern in _STATUS_PATTERNS:
        match = pattern.search(text)
        if match:
            try:
                code = int(match.group("status"))
            except (TypeError, ValueError):
                continue
            if 100 <= code <= 599:
                return code
    # Last resort: bare status token.
    match = _BARE_STATUS_PATTERN.search(text)
    if match:
        code = int(match.group("status"))
        if 100 <= code <= 599:
            return code
    return None


def parse_endpoint(text: str) -> str | None:
    for pattern in _ENDPOINT_PATTERNS:
        match = pattern.search(text)
        if not match:
            continue
        endpoint = match.group("endpoint").strip()
        # Normalize: strip query params/fragments for grouping, keep path.
        endpoint = endpoint.split("?", 1)[0].split("#", 1)[0]
        if endpoint and not endpoint.startswith("/"):
            # URL form; extract path.
            m = re.match(r"https?://[^/]+(?P<path>/[^\s]*)?", endpoint)
            if m:
                endpoint = m.group("path") or "/"
        # Basic sanity: endpoints should look like paths.
        if endpoint and not endpoint.startswith("/"):
            continue
        return endpoint or None
    return None


def parse_level(text: str) -> str | None:
    match = _LEVEL_PATTERN.search(text)
    if not match:
        return None
    return _normalize_level(match.group("level"))


def _looks_malformed(text: str, timestamp: str | None, status: int | None, endpoint: str | None, level: str | None) -> bool:
    stripped = text.strip()
    if not stripped:
        return True
    # Obvious malformed markers.
    if re.search(r"\b(?:null|nan|undefined)\b", stripped, re.IGNORECASE) and ("status" in stripped.lower() or "code" in stripped.lower()):
        return True
    # Broken timestamp marker present but unparsable in a weird way.
    if re.search(r"\b\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}\b", stripped) and timestamp is None:
        # Has date-like prefix but didn't parse as full timestamp.
        return True
    # Garbled/unstructured line with no recognizable log signals.
    signals = sum(x is not None for x in (timestamp, status, endpoint, level))
    if signals == 0:
        return True
    # Status present but out of normal HTTP range is handled by parser; if "status=" exists but no valid code parsed.
    if re.search(r"\b(?:status|code)(?:=|:)\s*(\S*)", stripped, re.IGNORECASE) and status is None:
        # Only flag as malformed when a status/code field was explicitly present.
        m = re.search(r"\b(?:status|code)(?:=|:)\s*(\S*)", stripped, re.IGNORECASE)
        if m:
            val = m.group(1).strip().strip('"').strip("'")
            if not re.fullmatch(r"[1-5]\d{2}", val):
                return True
    return False


def parse_log_line(line: str, line_number: int = 0) -> LogEntry:
    raw = line.rstrip("\n").rstrip("\r")
    text = raw.strip()
    timestamp = parse_timestamp(text)
    status = parse_status_code(text)
    endpoint = parse_endpoint(text)
    level = parse_level(text)
    malformed = _looks_malformed(text, timestamp, status, endpoint, level)
    return LogEntry(
        raw=raw,
        line_number=line_number,
        timestamp=timestamp,
        status_code=status,
        endpoint=endpoint,
        level=level,
        malformed=malformed,
        message=text,
    )


def parse_logs(lines: Iterable[str]) -> list[LogEntry]:
    entries: list[LogEntry] = []
    for i, line in enumerate(lines, start=1):
        if line.strip() == "":
            continue
        entries.append(parse_log_line(line, line_number=i))
    return entries


def analyze_entries(entries: list[LogEntry], *, top_n: int = 5) -> dict[str, Any]:
    total = len(entries)
    malformed_count = sum(1 for e in entries if e.malformed)
    status_counts: Counter[str] = Counter()
    level_counts: Counter[str] = Counter()
    endpoint_error_counts: Counter[str] = Counter()
    endpoint_error_statuses: dict[str, Counter[str]] = {}

    client_errors = 0
    server_errors = 0
    unknown_status_errors = 0

    for entry in entries:
        if entry.level:
            level_counts[entry.level] += 1
        if entry.status_code is not None:
            status_counts[str(entry.status_code)] += 1
        if not entry.is_error:
            continue
        endpoint = entry.endpoint or "<unknown>"
        endpoint_error_counts[endpoint] += 1
        endpoint_error_statuses.setdefault(endpoint, Counter())
        status_key = str(entry.status_code) if entry.status_code is not None else "unknown"
        endpoint_error_statuses[endpoint][status_key] += 1
        if entry.is_server_error:
            server_errors += 1
        elif entry.is_client_error:
            client_errors += 1
        else:
            unknown_status_errors += 1

    top_failing_endpoints = []
    for endpoint, count in endpoint_error_counts.most_common(top_n):
        top_failing_endpoints.append(
            {
                "endpoint": endpoint,
                "error_count": count,
                "status_codes": dict(endpoint_error_statuses.get(endpoint, Counter()).most_common()),
            }
        )

    return {
        "total_lines": total,
        "error_count": int(sum(endpoint_error_counts.values())),
        "client_error_count": client_errors,
        "server_error_count": server_errors,
        "unknown_status_error_count": unknown_status_errors,
        "malformed_line_count": malformed_count,
        "status_counts": dict(status_counts.most_common()),
        "level_counts": dict(level_counts.most_common()),
        "top_failing_endpoints": top_failing_endpoints,
    }


def analyze_log_text(text: str, *, top_n: int = 5) -> dict[str, Any]:
    return analyze_entries(parse_logs(text.splitlines()), top_n=top_n)


def analyze_log_file(path: str | Path, *, top_n: int = 5) -> dict[str, Any]:
    p = Path(path)
    # Be tolerant of encoding issues in messy logs.
    text = p.read_text(encoding="utf-8", errors="replace")
    return analyze_log_text(text, top_n=top_n)


def _build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Parse messy server logs and output a JSON error summary.")
    parser.add_argument("logfile", nargs="?", help="Path to a log file. Reads stdin when omitted.")
    parser.add_argument("--top", type=int, default=5, help="Number of top failing endpoints to include (default: 5).")
    parser.add_argument("--pretty", action="store_true", help="Pretty-print JSON output.")
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = _build_arg_parser()
    args = parser.parse_args(argv)
    if args.top < 0:
        parser.error("--top must be >= 0")

    if args.logfile:
        summary = analyze_log_file(args.logfile, top_n=args.top)
    else:
        import sys

        summary = analyze_log_text(sys.stdin.read(), top_n=args.top)

    if args.pretty:
        print(json.dumps(summary, indent=2, ensure_ascii=False))
    else:
        print(json.dumps(summary, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())