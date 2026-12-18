
import json
import subprocess
import sys
from pathlib import Path

import pytest

from log_analyzer import analyze_entries, analyze_log_file, analyze_log_text, main, parse_log_line, parse_logs


def test_parses_iso_timestamp_status_and_endpoint():
    line = "2026-04-09T12:34:56Z INFO GET /api/users 200 12ms"
    entry = parse_log_line(line, 1)

    assert entry.timestamp == "2026-04-09T12:34:56+00:00" or entry.timestamp == "2026-04-09T12:34:56"
    assert entry.status_code == 200
    assert entry.endpoint == "/api/users"
    assert entry.level == "INFO"
    assert entry.malformed is False
    assert entry.is_error is False


def test_parses_apache_access_log_format():
    line = '127.0.0.1 - - [10/Oct/2000:13:55:36 -0700] "GET /apache_pb.gif HTTP/1.0" 500 2326'
    entry = parse_log_line(line, 1)

    assert entry.timestamp is not None
    assert entry.timestamp.startswith("2000-10-10T13:55:36")
    assert entry.status_code == 500
    assert entry.endpoint == "/apache_pb.gif"
    assert entry.is_error is True


def test_parses_status_and_endpoint_in_key_value_format():
    line = "ts=2026-04-09 12:00:00 level=error status=503 endpoint=/v1/payments msg=timeout"
    entry = parse_log_line(line)

    assert entry.timestamp == "2026-04-09T12:00:00"
    assert entry.status_code == 503
    assert entry.endpoint == "/v1/payments"
    assert entry.level == "ERROR"
    assert entry.is_error is True


def test_handles_missing_status_code_with_error_level():
    line = "2026-04-09T12:00:00Z ERROR request failed path=/healthz"
    entry = parse_log_line(line)

    assert entry.status_code is None
    assert entry.endpoint == "/healthz"
    assert entry.level == "ERROR"
    assert entry.is_error is True


def test_handles_missing_timestamp_and_malformed_timestamp():
    no_ts = "ERROR status=500 endpoint=/api/orders"
    malformed_ts = "2026-99-99T99:99:99Z ERROR status=500 endpoint=/api/orders"

    e1 = parse_log_line(no_ts)
    e2 = parse_log_line(malformed_ts)

    assert e1.timestamp is None
    assert e1.status_code == 500
    assert e2.timestamp == "2026-99-99T99:99:99Z"  # preserved when unparseable but present
    assert e2.status_code == 500
    # malformed_ts is not marked malformed just because our parser couldn't normalize; it's still structured.
    assert e2.malformed is False


def test_marks_garbled_and_missing_status_lines_as_malformed():
    garbled = "@@@ not a log ###"
    missing_status = "2026-04-09T12:00:00Z INFO status= endpoint=/api/bad"

    g = parse_log_line(garbled)
    m = parse_log_line(missing_status)

    assert g.malformed is True
    assert g.status_code is None
    assert m.malformed is True
    assert m.status_code is None


def test_parses_endpoint_from_full_url_and_strips_query():
    line = "2026-04-09T12:00:00Z ERROR GET https://api.example.com/v1/items?page=2 502"
    entry = parse_log_line(line)

    assert entry.endpoint == "/v1/items"
    assert entry.status_code == 502


def test_does_not_confuse_port_or_ids_for_status_code():
    line = "2026-04-09T12:00:00Z INFO listening on port 8080 request_id=12345 path=/ready"
    entry = parse_log_line(line)

    assert entry.status_code is None
    assert entry.endpoint == "/ready"
    assert entry.is_error is False


def test_analyze_log_text_summary_counts_and_top_endpoints():
    log_text = """
2026-04-09T12:00:00Z INFO GET /ok 200
2026-04-09T12:00:01Z ERROR GET /api/users 500
2026-04-09T12:00:02Z ERROR POST /api/users 500
2026-04-09T12:00:03Z WARN GET /api/users 404
10/Oct/2000:13:55:36 -0700 "GET /login HTTP/1.0" 401 2326
garbled line with no structure $$$
2026-04-09T12:00:05Z ERROR status=bad endpoint=/broken
Apr  9 12:34:56 host app[123]: ERROR timeout path=/api/users
""".strip()

    summary = analyze_log_text(log_text, top_n=2)

    assert summary["total_lines"] == 8
    # Errors: 500, 500, 404, 401, ERROR+bad-status(/broken), ERROR+no-status(/api/users)
    assert summary["error_count"] == 6
    assert summary["client_error_count"] == 2
    assert summary["server_error_count"] == 2
    assert summary["unknown_status_error_count"] == 2
    # Malformed: garbled line (no signals) + status=bad (invalid/missing status value)
    assert summary["malformed_line_count"] == 2

    assert summary["status_counts"]["500"] == 2
    assert summary["status_counts"]["404"] == 1
    assert summary["status_counts"]["401"] == 1

    top = summary["top_failing_endpoints"]
    assert len(top) == 2
    assert top[0]["endpoint"] == "/api/users"
    # /api/users: 500, 500, 404, and ERROR-without-status from syslog line
    assert top[0]["error_count"] == 4
    assert top[0]["status_codes"]["500"] == 2
    assert top[0]["status_codes"]["404"] == 1
    assert top[0]["status_codes"]["unknown"] == 1
    # Second is /login (401) or /broken (unknown) — both have count 1.
    assert top[1]["endpoint"] in {"/login", "/broken"}
    assert top[1]["error_count"] == 1


def test_parse_logs_skips_blank_lines_and_keeps_line_numbers():
    lines = ["\n", "2026-04-09T00:00:00Z INFO GET /a 200\n", "   \n", "bad\n"]
    entries = parse_logs(lines)
    assert [e.line_number for e in entries] == [2, 4]
    assert entries[0].endpoint == "/a"
    assert entries[1].malformed is True


def test_analyze_entries_handles_empty_input():
    summary = analyze_entries([], top_n=5)
    assert summary == {
        "total_lines": 0,
        "error_count": 0,
        "client_error_count": 0,
        "server_error_count": 0,
        "unknown_status_error_count": 0,
        "malformed_line_count": 0,
        "status_counts": {},
        "level_counts": {},
        "top_failing_endpoints": [],
    }


def test_analyze_log_file_reads_file_and_returns_json_serializable(tmp_path):
    log_file = tmp_path / "server.log"
    log_file.write_text(
        "2026-04-09T12:00:00Z ERROR GET /api/a 500\n"
        "2026-04-09T12:00:01Z INFO GET /api/a 200\n",
        encoding="utf-8",
    )

    summary = analyze_log_file(log_file)
    # Ensure JSON-serializable.
    encoded = json.dumps(summary)
    decoded = json.loads(encoded)
    assert decoded["error_count"] == 1
    assert decoded["top_failing_endpoints"][0]["endpoint"] == "/api/a"


def test_level_normalization_and_error_detection():
    warn = parse_log_line("2026-04-09T00:00:00Z WARN something odd path=/x")
    fatal = parse_log_line("2026-04-09T00:00:00Z FATAL boom path=/y")

    assert warn.level == "WARNING"
    assert warn.is_error is False  # warning is not counted as error
    assert fatal.level == "FATAL"
    assert fatal.is_error is True


def test_syslog_timestamp_format():
    line = "Apr  9 12:34:56 myhost app[99]: ERROR GET /sys 500"
    entry = parse_log_line(line)
    assert entry.timestamp == "Apr  9 12:34:56"
    assert entry.status_code == 500
    assert entry.endpoint == "/sys"


def test_top_n_zero_returns_empty_list():
    summary = analyze_log_text("2026-04-09T00:00:00Z ERROR GET /a 500", top_n=0)
    assert summary["error_count"] == 1
    assert summary["top_failing_endpoints"] == []


def test_cli_entrypoint_runs_on_sample_log(tmp_path, capsys):
    # Run via main() to exercise argparse + JSON output.
    sample = Path(__file__).with_name("sample.log")
    assert sample.exists(), "sample.log should exist next to the tests"

    rc = main([str(sample), "--top", "3", "--pretty"])
    captured = capsys.readouterr()

    assert rc == 0
    payload = json.loads(captured.out)
    assert payload["total_lines"] == 15
    assert payload["error_count"] >= 1
    assert payload["malformed_line_count"] >= 1
    assert isinstance(payload["top_failing_endpoints"], list)
    assert len(payload["top_failing_endpoints"]) <= 3


def test_cli_script_execution_with_python(tmp_path):
    # Run as a script to ensure the `python log_analyzer.py sample.log` entrypoint works.
    script = Path(__file__).with_name("log_analyzer.py")
    sample = Path(__file__).with_name("sample.log")
    result = subprocess.run(
        [sys.executable, str(script), str(sample), "--top", "2"],
        capture_output=True,
        text=True,
        check=False,
    )

    assert result.returncode == 0, result.stderr
    payload = json.loads(result.stdout)
    assert payload["total_lines"] == 15
    assert payload["malformed_line_count"] == 3
    assert len(payload["top_failing_endpoints"]) <= 2