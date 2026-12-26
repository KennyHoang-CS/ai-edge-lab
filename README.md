# AI Edge Lab

A 4-stage progressive engineering lab for building practical, resilient AI agent workflows—evolving from single-agent self-healing coding loops to a hardened, multi-model software factory with automated GitHub delivery.

---

## Introduction: What Is an AI Software Factory?

The core shift of an **AI Software Factory** is moving from fragile "one-shot prompt and pray" coding to a structured assembly line with clear roles, deterministic verification gates, and independent code review:

- **Specialized Agents Over Monolithic Prompts:** Separating planning, implementation, and code review mirrors a real engineering team (Tech Lead -> Developer -> Code Reviewer).
- **Deterministic Gates:** Compilers and test suites (`go test`) provide objective pass/fail verification that an LLM cannot talk its way around.
- **Adversarial Cross-Model Review:** A separate model family audits the generated code against the specification, catching blind spots the builder model introduced.
- **Sandboxed Execution & Observability:** Every run executes inside an isolated workspace within a hardened Docker container and emits structured `telemetry.json` metrics.

### TL;DR: Key Tools (OpenCode & Hermes)

- **OpenCode (The Builder / Executor):** An open-source terminal coding agent that connects to LLMs via OpenAI-compatible APIs (such as NVIDIA NIM) and uses file-system (`read`, `write`, `edit`) and shell (`bash`) tools to write code, run tests, and iteratively fix failures.
- **Hermes (The Planner / Memory Agent):** A stateful agent runtime with persistent memory (`~/.hermes`) acting as the senior architect—analyzing requirements, recalling conventions, and writing a structured `PLAN.md` before any code is written.

---

## The Progressive Journey (Stages 1–4)

Each stage in this repository builds on the previous one, solving a specific limitation of naive LLM code generation:

### Stage 1 — Self-Healing OpenCode Loops
- **What Was Built:** Tight local feedback loops where OpenCode writes code, runs compiler/test checks, reads failure output, and iterates until tests pass.
- **Engineering Concept:** Automated diagnosis and test-driven repair. Giving an LLM access to execution feedback turns syntax mistakes and edge-case failures into self-correcting loops.
- **What Motivated Stage 2:** Running ad-hoc local loops lacks standardized model routing, rate-limit controls, and repeatable CLI automation.

### Stage 2 — DeepSeek Harness + NVIDIA NIM + GitHub Pulse (`repo_pulse.py`)
- **What Was Built:** A custom Python CLI harness (`repo_pulse.py`, standard library only) wired to NVIDIA NIM inference that fetches a GitHub user's top repositories, computes language distributions and commit activity, and generates Markdown + JSON reports (with optional `GITHUB_TOKEN` support raising rate limits from 60/hr to 5,000/hr).
- **Engineering Concept:** Production inference harnesses, structured API client design, and automated GitHub reporting workflows.
- **What Motivated Stage 3:** Stateless scripts forget architectural decisions and past mistakes between runs.

### Stage 3 — Hermes Memory Loops
- **What Was Built:** Persistent memory integration (`~/.hermes`) enabling agents to capture context, recall prior runs, and ground decisions in historical state.
- **Engineering Concept:** Stateful memory capture and retrieval across agentic sessions.
- **What Motivated Stage 4:** Even a stateful, tool-using builder shouldn't grade its own homework—we needed end-to-end orchestration with container hardening, an independent reviewer model, and automated delivery.

### Stage 4 — Multi-Agent Software Factory (`04-agent-factory`)
- **What Was Built:** A sequential, containerized multi-agent pipeline (`factory.py`) orchestrated from the host (`run-and-push.ps1`):
  1. **Stage 1 (Plan):** Hermes (`nvidia/nemotron-3.5-super-vl-120b-a12b`) writes an architectural specification (`PLAN.md`).
  2. **Stage 2 (Build):** OpenCode (`nvidia/nemotron-3.5-super-vl-120b-a12b`) implements `main.go` and `main_test.go` inside an isolated, timestamped workspace.
  3. **Stage 3 (Verify):** Deterministic test gate runs `go test -v ./...`.
  4. **Stage 4 (Review & Self-Heal):** An independent model family (`qwen/qwen4-35b-a3b`) audits the code against the task spec and `PLAN.md`. If `CHANGES_REQUESTED`, a bounded retry loop (`max_retries = 1`) routes feedback back to OpenCode for targeted fixes and re-testing.
  5. **Delivery:** On `APPROVED`, `run-and-push.ps1` records `STAGE_4_COMPLETED.md`, strips nested `.git` metadata, pushes a timestamped branch to GitHub, and opens a Pull Request.

---

## Stage 4 System Architecture & Data Flow

```mermaid
flowchart TD
    subgraph Host["Host Machine (Trusted Orchestrator)"]
        HQ["run-and-push.ps1"]
        GH["GitHub Branch & PR"]
    end

    subgraph Docker["Hardened Docker Sandbox (ai-agent-factory)"]
        S1["1. Hermes Planner<br/>(nemotron-3.5-super-vl-120b)"]
        S2["2. OpenCode Builder<br/>(nemotron-3.5-super-vl-120b)"]
        S3["3. Go Test Gate<br/>(go test -v ./...)"]
        S4["4. Independent Reviewer<br/>(qwen/qwen4-35b-a3b)"]
    end

    HQ -->|"docker run (bind mounts + env secrets)"| S1
    S1 -->|"PLAN.md"| S2
    S2 -->|"main.go + main_test.go"| S3
    S3 -->|"PASS"| S4
    S4 -->|"CHANGES_REQUESTED (max 1 retry)"| S2
    S4 -->|"APPROVED + telemetry.json"| HQ
    HQ -->|"STAGE_4_COMPLETED.md + git push"| GH
```

---

## Security & Sandboxing Principles (Defense in Depth)

AI agents execute generated code and shell commands, so the runtime must be treated as untrusted:

- **Unprivileged Execution:** Runs as non-root `factoryuser` inside Docker.
- **Dropped Linux Capabilities:** `--cap-drop=ALL` and `--security-opt no-new-privileges` block privilege escalation and raw network/kernel operations.
- **Strict Resource Quotas:** `--memory=4g`, `--memory-swap=4g`, `--cpus=2`, and `--pids-limit=256` prevent runaway processes or fork bombs.
- **Runtime Secret Injection:** `NVIDIA_API_KEY` is passed via `-e` at runtime and never baked into the Docker image or committed to Git.
- **Host-Side Credential Isolation:** GitHub tokens/SSH keys stay strictly on the host machine; the container only writes to bind-mounted `workspace/` and `reports/` folders.

---

## Repository Layout & Quickstart

### Files & Artifacts

| File / Path | Purpose |
| :--- | :--- |
| `factory.py` | Sequential 4-stage Python orchestrator (standard library only) with live streaming, heartbeats, and telemetry. |
| `Dockerfile` | Builds the hardened `ai-agent-factory` image with Go, Hermes, and OpenCode pre-installed. |
| `opencode.json` | Configures OpenCode's NVIDIA NIM provider endpoint and model routing. |
| `run-and-push.ps1` | Host PowerShell wrapper that runs the container, writes `STAGE_4_COMPLETED.md`, strips nested `.git` folders, pushes a branch, and opens a GitHub PR. |
| `workspace/<run_id>/` | Timestamped, isolated run directory (e.g., `event-dedup-20261226-124949-f36c1b83`) containing `PLAN.md`, `go.mod`, `main.go`, and `main_test.go`. |
| `reports/` | Execution artifacts: `<run_id>-telemetry.json`, `plan.md`, `implementation.log`, `tests.txt`, and `review.md`. |
| `STAGE_4_COMPLETED.md` | Milestone verification marker generated upon a passing Stage 4 run. |
| `LESSONS_LEARNED.md` | Engineering post-mortem detailing real debugging hurdles and fixes from Stage 4. |

### Quickstart

1. **Set your NVIDIA NIM environment variables (PowerShell):**
   ```powershell
   \$env:NVIDIA_API_KEY = "nvapi-your-key-here"
   \$env:NVIDIA_MODEL = "nvidia/nemotron-3.5-super-vl-120b-a12b"
   ```

2. **Build the Docker image:**
   ```powershell
   docker build -t ai-agent-factory .
   ```

3. **Run the end-to-end factory and push to GitHub:**
   ```powershell
   .\run-and-push.ps1
   ```

4. **Inspect the generated outputs:**
   - `workspace/event-dedup-*/` — Generated Go CLI (`main.go`) and unit tests (`main_test.go`)
   - `reports/review.md` — Independent code review from `qwen/qwen4-35b-a3b`
   - `reports/*-telemetry.json` — Stage durations, exit codes, and token usage

---

## License

MIT
