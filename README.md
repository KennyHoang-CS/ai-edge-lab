# AI Edge Lab
A 4-stage lab for building practical, resilient AI engineering workflows—from self-healing coding loops to multi-agent software delivery.

## Stages

### Stage 1: Self-Healing OpenCode Loops
Build tight feedback loops where an agent writes code, runs checks, reads failures, and iterates until the system is healthy. Focus: automated diagnosis, test-driven repair, and reliable local execution.

### Stage 2: DeepSeek Harness + NVIDIA NIM + GitHub Pulse
Wire a DeepSeek-powered harness to NVIDIA NIM inference for fast, controllable model execution. Focus: model routing, prompt/tooling harnesses, production-ready inference integration, and GitHub workflow automation. This stage introduces `repo_pulse.py` – a Python CLI tool (standard library only) that fetches a GitHub user's top repos, calculates language distribution and recent commit activity, and saves Markdown + JSON reports. Optional `GITHUB_TOKEN` support raises the API rate limit from 60/hr to 5,000/hr.

### Stage 3: Hermes Memory Loops
Add persistent memory to agent workflows so systems can recall context, learn from prior runs, and improve over time. Focus: memory capture/retrieval, stateful loops, and grounded decision-making.

### Stage 4: Multi-Agent Software Factories
Coordinate specialized agents across planning, implementation, testing, and review to ship software as a repeatable pipeline. Focus: orchestration, handoffs, quality gates, and scalable autonomous delivery.

## The Progressive Journey (Stages 1–4)

### Introduction: What Is an AI Software Factory?

The core engineering shift of an AI software factory is moving from fragile "one-shot prompt and pray" coding to an automated assembly line with clear roles, deterministic verification gates, and independent code review. Instead of relying on a single LLM call to produce working code, the factory decomposes the problem into sequential, verifiable stages:

- **A single agent** generates code, but cannot be trusted to also verify its own work.
- **A separate reviewer** checks the code against the specification, catching errors the generator introduced.
- **Deterministic gates** (compiler, test suite) provide objective pass/fail decisions outside the LLM's influence.
- **Timestamped, isolated workspaces** ensure each run is clean and reproducible.
- **Structured telemetry** records what happened at each stage, making debugging predictable.

This decomposition—planning → implementation → testing → review—is the factory pattern. Each stage has a well-defined contract, and the pipeline stops (fail-fast) if any gate fails, preventing wasted effort downstream.

---

### Stage 1 — Foundation / Single-Agent Execution
**What was built:** Basic LLM API integration and structured prompting to generate Go code from a task specification. The agent reads a description, writes code, and produces output artifacts.

**The engineering concept:** Introducing basic LLM API integration. The first pass at code generation is exciting, but raw single-pass generation has no verification. There's no way to know if the code compiles, if tests pass, or if the output meets the spec. Without gates, every assumption is embedded in the generated text, and errors surface only at runtime (or never).

**What limitation motivated the next stage:** A single agent should not grade its own homework. We need deterministic verification (compiler + tests) and an independent reviewer. This motivated Stage 2: introducing tool-using agents with automated testing.

---

### Stage 2 — Tool-Using Coding Agents & Automated Testing
**What was built:** OpenCode integration with `opencode run`, paired with `go test ./...` as a deterministic gate. The agent has file-system and bash tools; the compiler/test suite provides objective pass/fail.

**The engineering concept:** Tool-using agents can execute code, write files, and run commands. By pairing OpenCode with `go test ./...`, we introduce an automated testing gate that doesn't depend on the agent's honesty. The compiler sees through any LLM bluster; failing tests are objective evidence of incorrect code.

**What limitation motivated the next stage:** Even with compiler/test gates, a single agent grading its own work is insufficient. We need an independent code review model. This motivated Stage 3: separating architectural planning (Hermes) from implementation (OpenCode) inside a hardened container, with independent review in Stage 4.

---

### Stage 3 — Multi-Agent Planning & Container Hardening
**What was built:** Hermes (architectural planner) generates a structured plan saved to `PLAN.md`; OpenCode implements the Go application using only `main.go` + `main_test.go`; the entire pipeline runs inside a locked-down Docker container (`--cap-drop=ALL`, non-root `factoryuser`, resource caps). Telemetry is written to `telemetry.json`. Timestamped run subdirectories (`<task>-<timestamp>-<uuid>`) isolate each execution.

**The engineering concept:** Stateful architectural planning (Hermes) separated from implementation (OpenCode), all inside an unprivileged container. This provides:
- **Isolation:** Generated code runs with limited permissions; GitHub credentials stay on the host.
- **Determinism:** Each run gets its own workspace; retention limits keep disk usage bounded.
- **Transparency:** Structured telemetry (`telemetry.json`) records exit codes, durations, and token usage for every stage.
- **Container hardening:** `--cap-drop=ALL`, `--security-opt no-new-privileges`, memory/CPU/PID limits protect the host.

**What limitation motivated the next stage:** Contained execution is necessary but not sufficient. We need an independent model-based review that can catch logical errors the builder misses, and a self-healing retry loop when the reviewer finds issues. This motivated Stage 4: adding a separate model family for review, a bounded fix-and-retest loop, and automated GitHub delivery.

---

### Stage 4 — Multi-Model Adversarial Review, Self-Healing Loops & GitHub Delivery
**What was built:** A separate NVIDIA NIM model (`qwen/qwen4-35b-a3b`) for independent code review against the task spec and Hermes plan; a bounded self-healing fix-and-retest retry loop (`max_retries = 1`); timestamped isolated workspaces; structured telemetry (`telemetry.json`); and automated host-side Git branch/PR creation via `run-and-push.ps1`.

**The engineering concept:** Adding an adversarial reviewer model that checks code against the explicit task specification and the Hermes plan, without seeing the OpenCode prompt. When the reviewer requests changes, those blocking issues are routed back to OpenCode for a targeted fix, then tests are re-run, then the reviewer is invoked again. With `max_retries = 1`, the pipeline converges: either the code is approved on the second attempt, or the pipeline aborts cleanly.

**What limitation motivated the next stage (beyond the current scope):** Beyond Stage 4, one could add iterative convergence beyond 2 retries, human-in-the-loop approval, or weighted model routing, but the current pipeline is designed to be bounded, deterministic, and production-ready.

---

## Stage 4 System Architecture & Data Flow

```mermaid
flowchart TD
    subgraph Host\nOrchestrator\n    HQ[run-and-push.ps1]
end
subgraph Docker Sandbox\n    DS[Container: ai-agent-factory]\n    direction LR
    DS1[factoryuser]\n    DS2[/app/workspace/]\n    DS3[/app/reports/]\n    DS4[Hermes Agent]\n    DS5[OpenCode]\n    DS6[go test ./...]\n    DS7[qwen/qwen4-35b-a3b]\nend
    
    HQ -->|docker run| DS
    DS -->|Hermes chat| DS4
    DS4 -->|PLAN.md| DS3\n    plan.md
    DS -->|opencode run| DS5
    DS5 -->|main.go + main_test.go| DS2
    DS2 -->|go test ./...| DS6\n    test_metrics
    DS6 -->|pass/fail| DS5\n    (fix & retry)
    DS2 -->|Go files| DS7\n    NVIDIA Reviewer\n    plan_text + task_description
    DS7 -->|review.md + APPROVED/CHANGES_REQUESTED| DS3\n    review.md
    HQ -->|docker exit code| HQ
    HQ -->|STAGE_4_COMPLETED.md| HQ\n    marker file
    HQ -->|git branch/PR| HQ\n    push + PR creation
```

### Key Data Flows:
1. **Hermes → OpenCode:** Task spec + plan constraints (2-file `io.Writer` contract, no `dedup.go`)
2. **OpenCode → Go Test Gate:** `go test ./...` → `test_metrics` (pass/fail)
3. **Go Test Gate → OpenCode:** If tests fail, route blocking feedback back to OpenCode for targeted fix
4. **OpenCode → NVIDIA Reviewer:** `task_description` + `plan_text` + `go_code` → review decision
5. **NVIDIA Reviewer → Host:** `review.md`, `telemetry.json`, `APPROVED`/`CHANGES_REQUESTED`
6. **Host → GitHub:** `run-and-push.ps1` creates branch, commits, pushes, opens PR

---

## Security & Sandboxing Principles (Defense in Depth)

**Why containerization:** Untrusted AI-generated code must never run with host privileges. The factory pattern provides defense-in-depth through multiple layers:

- **Non-root user:** `factoryuser` inside the container; all files owned by this user; no `sudo` capability.
- **Capability drops:** `--cap-drop=ALL` removes every Linux capability (NET_ADMIN, SETUID, SETGID, etc.).
- **No new privileges:** `--security-opt no-new-privileges` prevents privilege-escalation attacks.
- **Resource limits:** `--memory=4g`, `--memory-swap=4g`, `--cpus=2`, `--pids-limit=256` prevent resource exhaustion.
- **Ephemeral volumes:** `workspace/` and `reports/` are mounted from the host but scoped to the run; nested `.git` directories are stripped so the host repo isn't treated as a submodule.
- **Host-side secrets:** `NVIDIA_API_KEY` is injected via `-e` at `docker run` time; it never appears in the Docker image or in committed code.

The result: even if an LLM generates malicious code, the container environment severely limits what it can do, and the host machine remains protected.

---

## Repository Layout & Quickstart Guide

### Files & Artifacts

| File / Path | Purpose |
|---|---|
| `factory.py` | The multi-stage orchestration engine (Stages 1–4). |
| `Dockerfile` | Builds the `ai-agent-factory` Docker image with Hermes, OpenCode, and Go tooling. |
| `run-and-push.ps1` | Host-side script: starts the Docker container, runs `factory.py`, creates `STAGE_4_COMPLETED.md`, strips nested `.git` dirs, creates a Git branch, commits, pushes, and opens a PR via `gh`. |
| `factory.py` | Stage 1: Hermes planning → `PLAN.md`; Stage 2: OpenCode build → `main.go` + `main_test.go`; Stage 3: `go test ./...`; Stage 4: NVIDIA review with converging retry loop. |
| `opencode.json` | (Internal) OpenCode configuration/preferences (handled internally by OpenCode; not user-edited). |
| `workspace/<run_id>/` | Timestamped run directory, e.g. `event-dedup-20261226-051203-abc123`. Contains `main.go`, `main_test.go`, and any generated output. **Nested `.git` directories are stripped by `run-and-push.ps1`.** |
| `reports/` | Per-run artifacts: `telemetry.json`, `plan.md`, `implementation.log`, `review.md`, `tests.txt`, `repairs.log`, `STAGE_4_COMPLETED.md`. |
| `STAGE_4_COMPLETED.md` | Marker file written by `run-and-push.ps1` after successful execution: `Stage 4: exercise completed successfuly\nTimestamp: 20261226-051203`. |
| `LESSONS_LEARNED.md` | Engineering post-mortem covering real hurdles solved during Stage 4 development. |
| `Dockerfile` | Defines the container image `ai-agent-factory:latest` with all dependencies, unprivileged user, and Hermes/OpenCode installed. |

### Quickstart

1. **Build the Docker image:**
   ```bash
   docker build -t ai-agent-factory .
   ```

2. **Ensure requirements are met:**
   - `NVIDIA_API_KEY` set in the host environment
   - `docker` available with `--cap-drop=ALL`, `--security-opt no-new-privileges`
   - `git` and `gh` (GitHub CLI) available for PR creation

3. **Run the pipeline:**
   ```bash
   .\run-and-push.ps1
   ```
   This will:
   - Create `workspace/` and `reports/` directories if needed
   - Start the Docker container with `python3 factory.py event-dedup`
   - Stage 1: Hermes generates a plan (`PLAN.md`)
   - Stage 2: OpenCode implements `main.go` + `main_test.go`
   - Stage 3: `go test ./...` runs the test suite
   - Stage 4: NVIDIA reviewer (`qwen/qwen4-35b-a3b`) reviews the code
   - On success: `STAGE_4_COMPLETED.md` is created, a Git branch is pushed, and a PR is opened (or skipped if `gh` is not authenticated)

4. **Inspect results:**
   - `reports/telemetry.json` — structured metrics for all 4 stages
   - `reports/plan.md` — the Hermes-generated architectural plan
   - `reports/review.md` — the NVIDIA reviewer's feedback
   - `workspace/event-dedup-*/` — the timestamped run directory with generated code
   - `STAGE_4_COMPLETED.md` — completion marker

---

## Educational Value

This lab walks software engineers through the evolution of AI-assisted development, from single-agent prompt-and-pray to a mature, multi-agent software factory. Each stage builds on the last, introducing one new capability at a time:

- **Stage 1** teaches LLM API integration and the pitfalls of unverified generation.
- **Stage 2** introduces tool use and deterministic test gates.
- **Stage 3** adds containerization, state separation, and structured telemetry.
- **Stage 4** combines multi-model review, self-healing loops, and automated delivery.

Engineers new to AI agents learn not just *how* to call LLMs, but *why* orchestration, verification gates, and independent review are essential for production-quality software. The factory pattern demonstrated here is transferable to many domains beyond Go code generation.

---

## License

MIT