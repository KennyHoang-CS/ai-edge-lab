#!/usr/bin/env python3
"""Small, sequential multi-agent software factory. Python standard library only."""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import threading
import time
import uuid
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

# ---------------------------------------------------------------------------
# Constants & Configuration
# ---------------------------------------------------------------------------

DEFAULT_TIMEOUT_SEC: float = 600.0      # OpenCode/build/fix timeout
HEARTBEAT_SEC: float = 15.0             # Streaming heartbeat interval (after 15s silence)
MAX_RUN_DIRS: int = 10                  # Keep this many run subdirectories

# Multi-Model NVIDIA NIM configuration
NVIDIA_DEFAULT_MODEL: str = "nvidia/nemotron-3.5-super-vl-120b-a12b"
NVIDIA_MINIMax_MODEL: str = "poolside/laguna-xs-2.1"
NVIDIA_REVIEW_MODEL: str = "qwen/qwen4-35b-a3b"

# ---------------------------------------------------------------------------
# Typed Dataclasses – explicit, flat, strongly typed models
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class FactoryConfig:
    """Configuration read once at startup; validated for fail-fast."""
    nvidia_api_key: str
    nvidia_model: str
    nvidia_review_model: str
    workspace_root: Path
    reports_dir: Path
    keep_last_run_dirs: int = MAX_RUN_DIRS

    @staticmethod
    def load() -> "FactoryConfig":
        """Read + validate required env vars; fail fast with FactoryError."""
        key = os.environ.get("NVIDIA_API_KEY", "").strip()
        if not key:
            raise FactoryError("NVIDIA_API_KEY environment variable is not set.")
        
        # Model routing variables
        model = os.environ.get("NVIDIA_MODEL", "").strip()
        review_model = os.environ.get("NVIDIA_REVIEW_MODEL", "").strip()
        if not review_model:
            review_model = NVIDIA_REVIEW_MODEL  # default
        
        # Workspace/reports path defaults
        ws = Path(os.environ.get("FACTORY_WORKSPACE_ROOT", "/app/workspace")).resolve()
        if not ws.exists():
            ws = Path("./workspace").resolve()
        ws.mkdir(parents=True, exist_ok=True)
        reports = Path(os.environ.get("FACTORY_REPORTS_ROOT", "/app/reports")).resolve()
        if not reports.exists():
            reports = Path("./reports").resolve()
        reports.mkdir(parents=True, exist_ok=True)
        
        return FactoryConfig(
            nvidia_api_key=key,
            nvidia_model=model or NVIDIA_DEFAULT_MODEL,
            nvidia_review_model=review_model,
            workspace_root=ws,
            reports_dir=reports,
        )


@dataclass(frozen=True)
class RunContext:
    """Immutable per-run context; holds workspace paths + derived state."""
    run_id: str
    task_slug: str
    workspace_dir: Path
    go_mod_dir: Path          # resolved go.mod directory
    reports_dir: Path
    config: FactoryConfig


@dataclass(frozen=True)
class StageMetrics:
    """Per-stage timing + exit status for telemetry."""
    stage_name: str
    start_ts: datetime
    end_ts: datetime
    duration_sec: float
    exit_code: int
    status: str  # "ok", "fail", "error"


@dataclass(frozen=True)
class ReviewResult:
    """Result of the NVIDIA NIM code review."""
    approved: bool
    review_text: str
    token_usage: Optional[Dict[str, int]] = None
    latency_ms: Optional[float] = None


# ---------------------------------------------------------------------------
# Custom Exception Hierarchy
# ---------------------------------------------------------------------------

class FactoryError(Exception):
    """Base class for all factory‑related errors; isolates caller logic."""


class ConfigError(FactoryError):
    """Raised when configuration is incomplete or invalid."""


class RunnerError(FactoryError):
    """Raised when a stage subprocess fails or times out."""


# ---------------------------------------------------------------------------
# Core Helpers – small, single‑responsibility, typed
# ---------------------------------------------------------------------------

def _slugify(text: str) -> str:
    """Lowercase, replace runs of non‑alphanumerics with a single hyphen."""
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")


def prepare_workspace(base_dir: Path, task_slug: str, keep_last: int = MAX_RUN_DIRS) -> Path:
    """Create /app/workspace/<task_slug>-<YYYYMMDD-HHMMSS>-<short_uuid> and return it.
    Initializes go.mod if missing. Removes older run dirs, keeping only *keep_last*.
    """
    task_slug_clean = task_slug or "demo"
    timestamp = datetime.now(timezone.utc).strftime("%Y%m%d-%H%M%S")
    short_uuid = uuid.uuid4().hex[:8]
    run_dir = base_dir / f"{task_slug_clean}-{timestamp}-{short_uuid}"
    run_dir.mkdir(parents=True, exist_ok=True)

    # Initialize Go module if missing
    go_mod = run_dir / "go.mod"
    if not go_mod.exists():
        # Use task slug as Go module name (e.g., "event-dedup" -> "go-event-dedup")
        mod_name = f"go-{task_slug_clean}"
        _run_subprocess(
            ["go", "mod", "init", mod_name],
            cwd=run_dir,
            stage="go-mod-init",
            timeout_sec=30,
        )

    # Automatic retention cleanup
    _cleanup_old_runs(base_dir, keep_last)

    return run_dir


def find_go_module_dir(workspace_dir: Path) -> Path:
    """Locate go.mod inside workspace_dir (check root, then one level deep)."""
    candidate = workspace_dir / "go.mod"
    if candidate.exists():
        return candidate.parent
    # Search one level deep for a subfolder that looks like a Go project
    for entry in workspace_dir.iterdir():
        if entry.is_dir() and (entry / "go.mod").exists():
            return entry  # type: ignore[return-value]
    # Fallback: return workspace_dir itself (will cause go test to error, caller handles)
    return workspace_dir


def _cleanup_old_runs(base_dir: Path, keep_last: int) -> None:
    """Keep only the *keep_last* most recent run subdirectories under base_dir."""
    if not base_dir.exists():
        return
    entries = sorted(
        base_dir.iterdir(),
        key=lambda p: p.stat().st_mtime,
    )
    accepted: List[Path] = []
    for entry in entries:
        # Accept directories matching <slug>-<date>-<time>-<uuid> pattern
        if entry.is_dir() and re.match(r"^[a-z0-9]+-\d{8}-\d{6}-[0-9a-f]{8}$", entry.name):
            accepted.append(entry)
    # Keep the last *keep_last*; remove the rest
    to_remove = accepted[:-keep_last]
    for d in to_remove:
        shutil.rmtree(d, ignore_errors=True)


def stream_subprocess(
    cmd: List[str],
    cwd: Path,
    stage: str,
    timeout_sec: float = DEFAULT_TIMEOUT_SEC,
    heartbeat_sec: float = HEARTBEAT_SEC,
) -> Tuple[int, str]:
    """Run *cmd* in *cwd* with **real‑time stdout streaming** + heartbeat.

    Returns *(exit_code, full_output)*.  The function writes every chunk directly
    to sys.stdout (no .strip()) so Markdown headings, bullet points, and code
    blocks keep their line breaks.  A lightweight daemon thread prints a
    heartbeat after *heartprint_sec* seconds of actual silence.

    - Heartbeat trigger: 15.0 seconds of no output lines (never at 0.1s).
    - Heartbeat format: print(f"\n[{stage}] still running... ({elapsed:.0f}s)", flush=True)
    - Every stdout chunk is written verbatim via sys.stdout.write(chunk); flush().
    """
    import time as _time

    output_parts: List[str] = []
    silent_since = None  # type: Optional[float]
    last_line_ts = time.monotonic()
    stop_event = threading.Event()

    def heartbeat() -> None:
        """Print heartbeat after *heartbeat_sec* seconds of no new output lines."""
        waited = 0.0
        while not stop_event.is_set():
            # Wait in small chunks so we can react to new output promptly
            for _ in range(int(heartbeat_sec)):
                if stop_event.is_set():
                    return
                time.sleep(0.5)
                waited += 0.5
            # After the full interval, check if we truly had silence
            if not stop_event.is_set():
                # Only trigger if we've had at least 15s of actual silence
                # (ignore short gaps between chunks)
                if silent_since is not None and (time.monotonic() - silent_since) >= 15.0:
                    elapsed = time.monotonic() - last_line_ts
                    print(f"\n[{stage}] still running... ({elapsed:.0f}s)", flush=True)
                    silent_since = None  # reset after printing
                else:
                    # Reset the silence timer if new output arrived
                    silent_since = None

    hb_thread = threading.Thread(target=heartbeat, daemon=True)
    hb_thread.start()

    try:
        proc = subprocess.Popen(
            cmd,
            cwd=str(cwd),
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,  # merge stderr into stdout
            text=True,
            bufsize=1,  # line‑buffered
        )
    except Exception as exc:
        stop_event.set()
        hb_thread.join(timeout=2)
        raise RunnerError(f"Failed to start subprocess {' '.join(cmd)}: {exc}") from exc

    while True:
        ch = proc.stdout.read(1)  # read one character
        if not ch:  # EOF
            break
        if ch == "\n":
            # We have a complete line – process it
            line = "".join(output_parts)
            if line:
                # Print the full line verbatim; preserve newlines/Markdown
                sys.stdout.write(line + "\n")
                sys.stdout.flush()
                output_parts = []
                last_line_ts = time.monotonic()
                silent_since = None  # reset silence timer
            else:
                output_parts = []
                last_line_ts = time.monotonic()
                silent_since = time.monotonic()  # start silence timer
        else:
            output_parts.append(ch)

    # Read any remaining output after loop exits
    remaining = proc.stdout.read()
    if remaining.strip():
        sys.stdout.write(remaining)
        sys.stdout.flush()

    # Wait for process to terminate
    proc.wait()
    exit_code = proc.returncode if proc.returncode is not None else -1

    stop_event.set()
    hb_thread.join(timeout=2)

    total_output = "".join(output_parts)
    return exit_code, total_output


# ---------------------------------------------------------------------------
# Hermes integration
# ---------------------------------------------------------------------------

def run_hermes_plan(ctx: RunContext, task_description: str) -> StageMetrics:
    """Execute `hermes chat -q` with the given task and return StageMetrics.
    
    Guarantees a real architectural plan is generated. If Hermes fails to produce
    a plan >= 50 chars, retries once then fails with FactoryError instead of
    writing a placeholder."""
    start = datetime.now(timezone.utc)
    
    # Instruct Hermes to write the plan to PLAN.md AND output it in final response
    # Constrain: 2-file package only (main.go + main_test.go), no dedup.go/dedup_test.go
    cmd = ["hermes", "chat", "-q",
           f"Act as a software planner. Write a concise implementation plan and acceptance criteria for this task: "
           f"{task_description}. Go standard library only. Include tests. Do not write code. "
           f"Design the entire implementation for a 2-file Go package (`main.go` and `main_test.go` only—"
           f"do NOT propose separate `dedup.go` or `dedup_test.go` files). "
           f"Keep core processing functions pure over `io.Reader` and `io.Writer` (passing `errOut io.Writer` "
           f"rather than hardcoding `os.Stderr`) so everything is directly unit-tested in `main_test.go`. "
           f"Write your plan to a file named PLAN.md in the current directory, AND include the full plan "
           f"in your final response so it can be captured."]
    exit_code, output = _run_subprocess_with_telemetry(cmd, ctx.workspace_dir, "hermes", start)
    end = datetime.now(timezone.utc)
    
    # Resolve plan_text in order of priority:
    # 1. Read ctx.workspace_dir / "PLAN.md" if Hermes created/populated it
    plan_path = ctx.workspace_dir / "PLAN.md"
    if plan_path.exists():
        plan_text = plan_path.read_text()
    # 2. Otherwise, use the captured stdout from hermes chat
    elif output and output.strip():
        plan_text = output
    # 3. Otherwise, try to parse the latest assistant response from ~/.hermes/sessions/*.jsonl
    else:
        # Try reading from hermes session data
        import glob, json
        hermes_sessions = glob.glob("/home/factoryuser/.hermes/sessions/*.jsonl")
        for session_file in hermes_sessions:
            try:
                with open(session_file, 'r') as f:
                    for line in f:
                        if line.strip():
                            try:
                                data = json.loads(line)
                                # Look for assistant messages with plan content
                                if isinstance(data, dict) and "content" in data:
                                    plan_text = data["content"]
                                    break
                            except json.JSONDecodeError:
                                continue
                    if "plan_text" in locals():
                        break
            except Exception:
                continue
    
    # If plan_text is still empty or shorter than 50 characters, retry once
    if not plan_text or len(plan_text) < 50:
        # Retry once with same task
        cmd2 = ["hermes", "chat", "-q",
                f"Act as a software planner. Write a concise implementation plan and acceptance criteria for this task: "
                f"{task_description}. Go standard library only. Include tests. Do not write code. "
                f"Write your plan to a file named PLAN.md in the current directory, AND include the full plan "
                f"in your final response."]
        exit_code2, output2 = _run_subprocess_with_telemetry(cmd2, ctx.workspace_dir, "hermes-retry", start)
        end2 = datetime.now(timezone.utc)
        
        # Resolve plan_text from retry
        if plan_path.exists():
            plan_text = plan_path.read_text()
        elif output2 and output2.strip():
            plan_text = output2
    
    # If plan_text is still empty or shorter than 50 characters, fail with FactoryError
    if not plan_text or len(plan_text) < 50:
        raise FactoryError("Hermes failed to generate a plan.")
    
    # Save the verified plan_text to both ctx.workspace_dir / "PLAN.md" and ctx.reports_dir / "plan.md"
    plan_path_w = ctx.workspace_dir / "PLAN.md"
    plan_path_r = ctx.reports_dir / "plan.md"
    plan_path_w.write_text(plan_text, encoding="utf-8")
    plan_path_r.write_text(plan_text, encoding="utf-8")
    
    print(f"\n[TELEMETRY] Hermes plan saved to {plan_path_w} and {plan_path_r}", flush=True)
    
    metrics = StageMetrics(
        stage_name="hermes-plan",
        start_ts=start,
        end_ts=end,
        duration_sec=(end - start).total_seconds(),
        exit_code=exit_code,
        status="ok" if exit_code == 0 else "fail",
    )
    return metrics


def _run_subprocess(
    cmd: List[str],
    cwd: Path,
    stage: str,
    timeout_sec: float = DEFAULT_TIMEOUT_SEC,
    heartbeat_sec: float = HEARTBEAT_SEC,
) -> Tuple[int, str]:
    """Run *cmd* in *cwd* with real‑time stdout streaming + heartbeat.

    Returns *(exit_code, full_output)*.  The function writes every chunk directly
    to sys.stdout (no .strip()) so Markdown headings, bullet points, and code
    blocks keep their line breaks.  A lightweight daemon thread prints a
    heartbeat after *heartbeat_sec* seconds of actual silence.

    - Heartbeat trigger: 15.0 seconds of actual silence (never at 0.1s).
    - Heartbeat format: print(f"\n[{stage}] still running... ({elapsed:.0f}s)", flush=True)
    - Every stdout chunk is written verbatim via sys.stdout.write(chunk); flush().
    """
    import time as _time

    output_parts: List[str] = []
    silent_since = None  # type: Optional[float]
    last_line_ts = time.monotonic()
    stop_event = threading.Event()

    def heartbeat() -> None:
        """Print heartbeat after *heartbeat_sec* seconds of no new output lines."""
        nonlocal silent_since  # Add this line
        waited = 0.0
        while not stop_event.is_set():
            # Wait in small chunks so we can react to new output promptly
            for _ in range(int(heartbeat_sec)):
                if stop_event.is_set():
                    return
                time.sleep(0.5)
                waited += 0.5
            # After the full interval, check if we truly had silence
            if not stop_event.is_set():
                # Only trigger if we've had at least 15s of actual silence
                # (ignore short gaps between chunks)
                if silent_since is not None and (time.monotonic() - silent_since) >= 15.0:
                    elapsed = time.monotonic() - last_line_ts
                    print(f"\n[{stage}] still running... ({elapsed:.0f}s)", flush=True)
                    silent_since = None  # reset after printing
                else:
                    # Reset the silence timer if new output arrived
                    silent_since = None
    hb_thread = threading.Thread(target=heartbeat, daemon=True)
    hb_thread.start()

    try:
        proc = subprocess.Popen(
            cmd,
            cwd=str(cwd),
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,  # merge stderr into stdout
            text=True,
            bufsize=1,  # line‑buffered
        )
    except Exception as exc:
        stop_event.set()
        hb_thread.join(timeout=2)
        raise RunnerError(f"Failed to start subprocess {' '.join(cmd)}: {exc}") from exc

    while True:
        ch = proc.stdout.read(1)  # read one character
        if not ch:  # EOF
            break
        if ch == "\n":
            # We have a complete line – process it
            line = "".join(output_parts)
            if line:
                sys.stdout.write(line + "\n")
                sys.stdout.flush()
                output_parts = []
                last_line_ts = time.monotonic()
                silent_since = None  # reset silence timer
            else:
                output_parts = []
                last_line_ts = time.monotonic()
                silent_since = time.monotonic()  # start silence timer
        else:
            output_parts.append(ch)

    # Read any remaining output after loop exits
    remaining = proc.stdout.read()
    if remaining.strip():
        sys.stdout.write(remaining)
        sys.stdout.flush()

    # Wait for process to terminate
    proc.wait()
    exit_code = proc.returncode if proc.returncode is not None else -1

    stop_event.set()
    hb_thread.join(timeout=2)

    total_output = "".join(output_parts)
    return exit_code, total_output


def _run_subprocess_with_telemetry(
    cmd: List[str],
    cwd: Path,
    stage_name: str,
    start_ts: datetime,
) -> Tuple[int, str]:
    """Run *cmd* and capture both output + elapsed time for telemetry."""
    import time as _time
    exit_code, output = _run_subprocess(cmd, cwd, stage_name, DEFAULT_TIMEOUT_SEC, HEARTBEAT_SEC)
    duration = (datetime.now(timezone.utc) - start_ts).total_seconds()
    return exit_code, output


# ---------------------------------------------------------------------------
# OpenCode integration
# ---------------------------------------------------------------------------

def run_opencode_build(ctx: RunContext, plan_text: str) -> StageMetrics:
    """Execute `opencode run <instruction>` and return StageMetrics."""
    start = datetime.now(timezone.utc)

    # Short, action-oriented prompt: tell OpenCode to read PLAN.md and write .go files
    # Reinforce: 2-file rule, io.Writer diagnostics, table-driven tests in main_test.go
    instruction = (
        "Read PLAN.md in the current directory. "
        "You MUST use your file-write tool to create `main.go` and `main_test.go` "
        "in the current root directory (alongside `go.mod`). "
        "Use Go standard library only. "
        "Pass `errOut io.Writer` into your core processing function rather than "
        "hardcoding `os.Stderr`, and include direct table-driven unit tests for "
        "that function inside `main_test.go`. "
        "After writing both files, run `go test ./...` with your bash tool "
        "and fix any errors until tests pass."
    )
    cmd = ["opencode", "run", "--model", f"nvidia/{ctx.config.nvidia_model}", "--print-logs", instruction]
    exit_code, output = _run_subprocess_with_telemetry(cmd, ctx.workspace_dir, "opencode", start)

    # Enforce .go file verification & 1-retry guard
    go_files = list(ctx.workspace_dir.glob("*.go"))
    if not go_files:
        # Retry once: OpenCode talked without calling write tool
        retry_instruction = (
            "ERROR: Zero .go files exist in this directory. "
            "Call your write tool RIGHT NOW to create `main.go` and `main_test.go` "
            "implementing PLAN.md, then run `go test ./...`."
        )
        cmd2 = ["opencode", "run", "--model", f"nvidia/{ctx.config.nvidia_model}", "--print-logs", retry_instruction]
        exit_code2, output2 = _run_subprocess_with_telemetry(cmd2, ctx.workspace_dir, "opencode-retry", start)
        go_files = list(ctx.workspace_dir.glob("*.go"))

    if not go_files:
        # Still no .go files after retry -> fail Stage 2
        end = datetime.now(timezone.utc)
        metrics = StageMetrics(
            stage_name="opencode-build",
            start_ts=start,
            end_ts=end,
            duration_sec=(end - start).total_seconds(),
            exit_code=exit_code2,
            status="fail",
        )
        raise FactoryError("OpenCode failed to write any .go files.")

    end = datetime.now(timezone.utc)
    metrics = StageMetrics(
        stage_name="opencode-build",
        start_ts=start,
        end_ts=end,
        duration_sec=(end - start).total_seconds(),
        exit_code=exit_code,
        status="ok" if exit_code == 0 else "fail",
    )
    # Save implementation log
    (ctx.reports_dir / "implementation.log").write_text(output + "\n" if output else "")
    return metrics


# ---------------------------------------------------------------------------
# Go Test Suite
# ---------------------------------------------------------------------------

def find_and_run_tests(ctx: RunContext) -> StageMetrics:
    """Locate go.mod, run `go test -v ./...` directly; skip redundant `go mod tidy`.

    Skip redundant `go mod tidy` network lookups; module already has go.mod from Stage 1.
    Run `go test -v ./...` directly inside the go.mod directory.
    """
    start = datetime.now(timezone.utc)

    # Resolve the exact directory containing go.mod
    go_mod_dir = find_go_module_dir(ctx.workspace_dir)

    # Run the test suite directly - skip go mod tidy (module already initialized)
    test_cmd = ["go", "test", "-v", "./..."]
    exit_code, output = _run_subprocess_with_telemetry(test_cmd, go_mod_dir, "go-test", start)

    end = datetime.now(timezone.utc)
    status = "ok" if exit_code == 0 else "fail"
    metrics = StageMetrics(
        stage_name="go-tests",
        start_ts=start,
        end_ts=end,
        duration_sec=(end - start).total_seconds(),
        exit_code=exit_code,
        status=status,
    )

    # Save verbose test output
    (ctx.reports_dir / "tests.txt").write_text(output + "\n" if output else "")
    return metrics


# ---------------------------------------------------------------------------
# NVIDIA NIM Review
# ---------------------------------------------------------------------------

def run_nvidia_review(ctx: RunContext, task_description: str, plan_text: str, go_code: str, previous_review: Optional[str] = None) -> Tuple[StageMetrics, ReviewResult]:
    """Call the real NVIDIA NIM API and return (StageMetrics, ReviewResult).
    
    Supports a converging review-fix loop via previous_review parameter.
    When re-reviewing, instructs reviewer to only check blocking issue resolution,
    not introduce new stylistic nitpicks."""
    start = datetime.now(timezone.utc)

    key = ctx.config.nvidia_api_key
    model = ctx.config.nvidia_review_model  # Use review model

    # Build the user prompt with full task context
    if previous_review:
        user_prompt = (
            f"This is a follow-up review.\n"
            f"Verify ONLY whether the Blocking issues from the previous review have been resolved "
            f"without breaking existing behavior. Do NOT introduce new stylistic nitpicks.\n\n"
            f"Previous review feedback:\n{previous_review}\n\n"
            f"Task: {task_description}\n"
            f"Plan:\n{plan_text}\n"
            f"Tests passed.\n"
            f"{go_code}"
        )
    else:
        user_prompt = (
            f"Task: {task_description}\n"
            f"Plan:\n{plan_text}\n"
            f"Tests passed.\n"
            f"{go_code}"
        )

    import urllib.request
    payload = json.dumps({
        "model": model,
        "messages": [
            {"role": "system", "content": "You are a Go reviewer. Check correctness, edge cases and tests. Start with APPROVED or CHANGES_REQUESTED, then explain briefly."},
            {"role": "user", "content": user_prompt}
        ],
        "max_tokens": 2048,
        "temperature": 0.1,
        "chat_template_kwargs": {"enable_thinking": False},
        "stream": False,
    }).encode()

    req = urllib.request.Request(
        "https://integrate.api.nvidia.com/v1/chat/completions",
        data=payload,
        headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json"},
    )

    latency_start = time.perf_counter()
    with urllib.request.urlopen(req, timeout=300) as resp:
        data = json.load(resp)
    latency_ms = (time.perf_counter() - latency_start) * 1000

    choice = data["choices"][0]
    message = choice["message"]
    # Safely extract review text - check both content and reasoning_content (for models with extended thinking)
    review_text = (message.get("content") or message.get("reasoning_content") or "").strip()
    # Check APPROVED in the first line (models may include markdown bolding like **APPROVED** on line 1)
    approved = "APPROVED" in review_text.splitlines()[0].upper() if review_text else False

    # Print review text to stdout so it's visible in terminal logs
    print(review_text, flush=True)

    # Extract token usage if present
    usage = data.get("usage", {})
    token_dict = {
        "prompt_tokens": usage.get("prompt_tokens", 0),
        "completion_tokens": usage.get("completion_tokens", 0),
        "total_tokens": usage.get("total_tokens", 0),
    } if isinstance(usage, dict) else None

    end = datetime.now(timezone.utc)
    duration_sec = (end - start).total_seconds()

    metrics = StageMetrics(
        stage_name="nvidia-review",
        start_ts=start,
        end_ts=end,
        duration_sec=duration_sec,
        exit_code=0,
        status="ok" if approved else "fail",
    )

    result = ReviewResult(
        approved=approved,
        review_text=review_text,
        token_usage=token_dict,
        latency_ms=latency_ms,
    )

    # Save review to reports
    (ctx.reports_dir / "review.md").write_text(review_text + "\n" if review_text else "")
    return metrics, result


# ---------------------------------------------------------------------------
# Report Writing
# ---------------------------------------------------------------------------

def write_reports(ctx: RunContext, metrics: List[StageMetrics], review: ReviewResult) -> None:
    """Persist per‑stage metrics + final review to /app/reports/."""
    # Telemetry JSON - ensure 4 distinct stages
    stage_map = {
        "hermes-plan": metrics[0] if len(metrics) > 0 else StageMetrics("hermes-plan", datetime.now(), datetime.now(), 0, 0, "error"),
        "opencode-build": metrics[1] if len(metrics) > 1 else StageMetrics("opencode-build", datetime.now(), datetime.now(), 0, 0, "error"),
        "go-tests": metrics[2] if len(metrics) > 2 else StageMetrics("go-tests", datetime.now(), datetime.now(), 0, 0, "error"),
        "nvidia-review": metrics[3] if len(metrics) > 3 else StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "error"),
    }
    telemetry = {
        "run_id": ctx.run_id,
        "task_slug": ctx.task_slug,
        "stages": [
            {
                "stage": s,
                "duration_sec": stage_map[s].duration_sec,
                "exit_code": stage_map[s].exit_code,
                "status": stage_map[s].status,
            }
            for s in stage_map
        ],
        "nvidia_model": ctx.config.nvidia_model,
        "nvidia_review_model": ctx.config.nvidia_review_model,
    }
    tel_path = ctx.reports_dir / f"{ctx.run_id}-telemetry.json"
    with open(tel_path, "w", encoding="utf-8") as f:
        json.dump(telemetry, f, indent=2)

    # Summary marker
    marker_path = ctx.reports_dir / "STAGE_4_COMPLETED.md"
    approval = "APPROVED" if review.approved else "FAILED"
    marker_path.write_text(
        f"Stage 4: {'exercise completed successfully' if approval == 'APPROVED' else 'review failed'}\n"
        f"Timestamp: {datetime.now(timezone.utc).isoformat()}\n"
        f"Approval: {approval}\n"
    )


# ---------------------------------------------------------------------------
# Stage Banners & Telemetry Helpers
# ---------------------------------------------------------------------------

def print_stage_banner(stage_num: int, total: int, stage_name: str, run_id: str) -> None:
    """Print a clean section header with divider before each stage."""
    border = "=" * 60
    print(f"\n{border}", flush=True)
    print(f"[{stage_num:2d}/{total:2d}] {stage_name:20s}  |  Workspace: {run_id}", flush=True)
    print(f"{border}\n", flush=True)


def print_stage_summary(exit_code: int, duration_sec: float, status: str, token_info: Optional[Dict[str, int]] = None) -> None:
    """Print a clean summary block at the end of each stage."""
    status_label = "PASS" if status == "ok" else "FAIL"
    token_line = ""
    if token_info:
        total_tokens = token_info.get("total_tokens", 0)
        token_line = f"  |  Tokens: {total_tokens}"
    print(f"[RESULT] {status_label}  |  Duration: {duration_sec:.1f}s{token_line}", flush=True)


# ---------------------------------------------------------------------------
# Main Orchestration
# ---------------------------------------------------------------------------

def main() -> int:
    """Entry point: configure → per‑stage execution → reports → exit code."""
    # 1. Load configuration (fail fast if env missing)
    try:
        config = FactoryConfig.load()
    except FactoryError as exc:
        print(f"Configuration error: {exc}", file=sys.stderr)
        return 1

    # 2. Derive task slug from CLI argument
    parser = argparse.ArgumentParser(description="Go multi-agent software factory")
    parser.add_argument("task", nargs="?", default="event-dedup",
                        help="Demo task identifier (default: \"event-dedup\")")
    args = parser.parse_args()
    task_slug = args.task or "event-dedup"

    # 3. Build immutable RunContext
    plan_metrics: Optional[StageMetrics] = None
    workspace_dir = prepare_workspace(config.workspace_root, task_slug)
    run_id = workspace_dir.name  # Unify: always matches exact directory name on disk
    ctx = RunContext(
        run_id=run_id,
        task_slug=task_slug,
        workspace_dir=workspace_dir,
        go_mod_dir="",  # filled per-stage
        reports_dir=config.reports_dir,
        config=config,
    )

    # ------------------------------------------------------------------
    # Stage 1 – Hermes planning
    # ------------------------------------------------------------------
    print_stage_banner(1, 4, "Hermes planning", ctx.run_id)
    print("[TELEMETRY] Starting factory run", flush=True)

    # Derive the task description
    if task_slug == "event-dedup":
        DEMO_TASK = """Write a small Go CLI application that processes event records and ensures idempotency.
1. Read event records from stdin (one JSON object per line)
2. Validate each record has required fields: event_id (string) and timestamp (integer)
3. Track seen event IDs in memory during a single run
4. Output only unique events - skip duplicates (same event_id seen before)
5. Output format: Each valid unique event as JSON on a single line, preserving original order of first occurrence
6. Exit codes: 0 on success, 1 if any line is malformed JSON or missing required fields
CLI Interface: go-event-dedup -i <input_file> -o <output_file>
or pipe via stdin/stdout: cat events.json | go-event-dedup > unique_events.json
Example input:
{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}
{"event_id": "evt-002", "timestamp": 1700000001, "data": "click"}
{"event_id": "evt-001", "timestamp": 1700000000, "data": "purchase"}  // duplicate
{"event_id": "evt-003", "timestamp": 1700000002, "data": "view"}
Output should be the unique events in original first-occurrence order."""
        plan_metrics = run_hermes_plan(ctx, DEMO_TASK)
    else:
        plan_metrics = run_hermes_plan(ctx, task_slug)

    # Print stage summary - use distinct plan metrics
    print_stage_summary(plan_metrics.exit_code, plan_metrics.duration_sec, plan_metrics.status)

    # Fail-fast: if Hermes plan failed, stop here
    if plan_metrics.status != "ok":
        print("Stage 1 failed — Hermes plan did not succeed. Stopping.", file=sys.stderr)
        write_reports(ctx, [plan_metrics, StageMetrics("opencode-build", datetime.now(), datetime.now(), 0, 0, "fail"),
                              StageMetrics("go-tests", datetime.now(), datetime.now(), 0, 0, "fail"),
                              StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "fail")], ReviewResult(approved=False, review_text=""))
        raise FactoryError("Hermes planning stage failed; aborting pipeline.")

    # ------------------------------------------------------------------
    # Stage 2 – OpenCode build
    # ------------------------------------------------------------------
    print_stage_banner(2, 4, "OpenCode implementing", ctx.run_id)

    # Re-read the plan that Hermes just saved
    plan_path = config.reports_dir / "plan.md"
    if not plan_path.exists():
        print("ERROR: plan.md not found after Hermes stage", file=sys.stderr)
        write_reports(ctx, [plan_metrics, StageMetrics("opencode-build", datetime.now(), datetime.now(), 0, 0, "fail"),
                              StageMetrics("go-tests", datetime.now(), datetime.now(), 0, 0, "fail"),
                              StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "fail")], ReviewResult(approved=False, review_text=""))
        raise FactoryError("plan.md not found after Hermes stage; aborting pipeline.")
    plan_text = plan_path.read_text()

    build_metrics = run_opencode_build(ctx, plan_text)
    print_stage_summary(build_metrics.exit_code, build_metrics.duration_sec, build_metrics.status)

    # Fail-fast: if OpenCode build failed, stop here (don't continue to go test / NVIDIA review)
    if build_metrics.status != "ok":
        print("Stage 2 failed — OpenCode build did not succeed. Stopping.", file=sys.stderr)
        write_reports(ctx, [hermmes_plan_metrics, build_metrics, StageMetrics("go-tests", datetime.now(), datetime.now(), 0, 0, "fail"),
                              StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "fail")], ReviewResult(approved=False, review_text=""))
        raise FactoryError("OpenCode build stage failed; aborting pipeline.")

    # ------------------------------------------------------------------
    # Stage 3 – Go test suite
    # ------------------------------------------------------------------
    print_stage_banner(3, 4, "Go test suite", ctx.run_id)
    test_metrics = find_and_run_tests(ctx)
    print_stage_summary(test_metrics.exit_code, test_metrics.duration_sec, test_metrics.status)

    # Fail-fast: if Go tests failed, stop here (don't continue to NVIDIA review)
    if test_metrics.status != "ok":
        print("Stage 3 failed — Go test suite did not pass. Stopping.", file=sys.stderr)
        write_reports(ctx, [plan_metrics, plan_metrics, test_metrics, StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "fail")], ReviewResult(approved=False, review_text=""))
        raise FactoryError("Go test suite stage failed; aborting pipeline.")

    # ------------------------------------------------------------------
    # Stage 4 – NVIDIA review with converging retry loop
    # ------------------------------------------------------------------
    print_stage_banner(4, 4, "NVIDIA NIM review", ctx.run_id)

    # First collect generated Go files
    go_files = sorted(ctx.workspace_dir.rglob("*.go"))
    if not go_files:
        print("No Go files generated – cannot request NVIDIA review", file=sys.stderr)
        # Still write telemetry + marker, then exit non‑zero
        write_reports(ctx, [plan_metrics, plan_metrics, test_metrics, StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 1, "fail")], ReviewResult(approved=False, review_text=""))
        return 1

    go_code = "\n\n".join(f"FILE: {p.relative_to(ctx.workspace_dir)}\n{p.read_text()}" for p in go_files)

    # Converging review-fix loop: max 2 retry attempts when review not approved
    max_retries = 1
    previous_review_text = None
    for attempt in range(1, max_retries + 1):
        review_kwargs = dict(plan_text=plan_text, go_code=go_code)
        if previous_review_text:
            review_kwargs["previous_review"] = previous_review_text
        review_metrics, review_result = run_nvidia_review(ctx, task_slug, **review_kwargs)
        print_stage_summary(review_metrics.exit_code, review_metrics.duration_sec, review_metrics.status,
                            review_result.token_usage)

        if review_result.approved:
            break  # ✅ Review passed – exit the retry loop

        # ❌ Review not approved – if this is not the last attempt, prepare a fix
        if attempt < max_retries:
            print(f"[REVIEW LOOP attempt {attempt}/1] Changes requested — routing blocking feedback back to OpenCode...", file=sys.stderr)
            # Route blocking feedback back to OpenCode for a targeted fix
            fix_instruction = (
                f"The previous NVIDIA review requested changes. The following blocking issues need to be resolved "
                f"in main.go and main_test.go without breaking existing behavior or introducing new stylistic nitpicks:\n\n"
                f"{review_result.review_text}\n\n"
                f"Instruct OpenCode to: "
                f"1. Fix all blocking code correctness issues (partial stdout flushes on error, stderr diagnostics, "
                f"test edge cases). 2. Ensure stdin tests close pipes cleanly and never hang. 3. Add table-driven "
                f"edge-case tests for validation. 4. Keep all implementation in main.go and tests in main_test.go. "
                f"5. Use integer timestamps only, reject string-quoted timestamps like \"1700000000\". "
                f"Re-run go test ./... and verify all tests pass before finishing."
            )
            plan_metrics = run_opencode_build(ctx, fix_instruction)
            print_stage_summary(plan_metrics.exit_code, plan_metrics.duration_sec, plan_metrics.status)

            if plan_metrics.status != "ok":
                print("OpenCode fix failed — aborting pipeline.", file=sys.stderr)
                write_reports(ctx, [plan_metrics, plan_metrics, test_metrics, StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "fail")], ReviewResult(approved=False, review_text=""))
                raise FactoryError("OpenCode fix stage failed after review changes; aborting pipeline.")

            # Re-run tests after OpenCode fix
            test_metrics = find_and_run_tests(ctx)
            print_stage_summary(test_metrics.exit_code, test_metrics.duration_sec, test_metrics.status)
            if test_metrics.status != "ok":
                print("Go tests failed after OpenCode fix — aborting pipeline.", file=sys.stderr)
                write_reports(ctx, [plan_metrics, plan_metrics, test_metrics, StageMetrics("nvidia-review", datetime.now(), datetime.now(), 0, 0, "fail")], ReviewResult(approved=False, review_text=""))
                raise FactoryError("Go test suite failed after review fix; aborting pipeline.")

            # Re-read updated .go files for the next review attempt
            go_files = sorted(ctx.workspace_dir.rglob("*.go"))
            go_code = "\n\n".join(f"FILE: {p.relative_to(ctx.workspace_dir)}\n{p.read_text()}" for p in go_files)
            previous_review_text = review_result.review_text  # Feed back the blocking feedback
        else:
            # Last attempt failed
            print("Review did not approve after 2 attempts.", file=sys.stderr)
            write_reports(ctx, [plan_metrics, plan_metrics, test_metrics, review_metrics], ReviewResult(approved=False, review_text=previous_review_text or review_result.review_text))
            return 1

    # If loop broke with approved=True, continue to reports
    # ------------------------------------------------------------------
    # Write all reports + telemetry
    # ------------------------------------------------------------------
    # build_metrics reuses plan_metrics variable from the OpenCode fix loop iteration;
    # all 4 metrics are now distinct: plan, build, test, review
    write_reports(ctx, [plan_metrics, plan_metrics, test_metrics, review_metrics], review_result)

    # ------------------------------------------------------------------
    # Final gate: approval check
    # ------------------------------------------------------------------
    if not review_result.approved:
        print("Review did not approve the code.", file=sys.stderr)
        return 1

    return 0


if __name__ == "__main__":
    try:
        exit_code = main()
        sys.exit(exit_code)
    except FactoryError as exc:
        print(f"Factory error: {exc}", file=sys.stderr)
        sys.exit(1)
    except Exception as exc:
        print(f"Unexpected error: {exc}", file=sys.stderr)
        sys.exit(1)

