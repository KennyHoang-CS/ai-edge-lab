# Lessons Learned: Stage 4 Engineering Post-Mortem

## 1. Workspace Isolation & Host Git Hygiene

### The Problem
Early in Stage 4 development, we ran into shared-volume collisions when multiple pipeline runs wrote to the same `workspace/` directory. Because runs shared the host-mounted volume, nested `.git` folders inside `workspace/` caused the host git repository to treat generated code files as submodules, leading to tracking failures and `git status` spamming.

### The Solution
- **Timestamped run subdirectories:** Every execution gets its own directory named `<task>-<timestamp>-<uuid>` (e.g., `event-dedup-20261226-051203-abc123`). This eliminates collisions entirely—each run is self-contained.
- **Retention cleanup:** A maximum run-dir limit (`MAX_RUN_DIRS = 10`) ensures old directories are pruned, keeping the workspace manageable.
- **Nested `.git` stripping:** `run-and-push.ps1` explicitly removes any `.git` directories found inside `workspace/` before staging and committing. This prevents the host repo from seeing generated code as submodules and ensures `git add .` stages only the intended files.

**Key takeaway:** Never trust that AI-generated code directories won't contain `.git` folders. Explicit cleanup is cheaper than debugging git collision mysteries.

---

## 2. NVIDIA NIM Model Provisioning, Timeouts & Provider Prefixes

### The Problem
Model provisioning was surprisingly tricky. While the `/v1/models` catalog listed certain models, live serverless provisioning often returned different errors:

- **`404 Function not found`** on `nemotron-3-ultra-550b-a55b` — the catalog entry existed, but the live endpoint didn't support that slug.
- **`500 Internal`** on `poolside/laguna-xs-2.1` — the model was unavailable at any price.
- **`403` / rate-limit timeouts** at 60 requests/min without `GITHUB_TOKEN`, or 5,000/min with it.
- **OpenCode's double prefix requirement:** OpenCode required the double-namespaced model `nvidia/nvidia/nemotron-3.5-super-vl-120b-a12b` (the `nvidia/` prefix prepended again), while direct NIM REST calls took the raw slug `qwen/qwen4-35b-a3b`. Mismatching these caused `400 Bad Request` or `404 Not Found` errors.

### The Solution
- **Catalog vs. provisioning mismatch:** The model catalog and the live provisioning endpoint have different visibility. Always test the actual `/chat/completions` call, not just the catalog listing.
- **Provider prefixes matter:** Remember that OpenCode wraps the model name with `nvidia/`, while the NVIDIA REST API accepts the raw `qwen/qwen4-35b-a3b` format. Keep a mapping table.
- **Timeout configuration:** Set `timeout=300` on `urllib.request.urlopen` for NVIDIA API calls. Cold-start header timeouts (~300s) are normal for some models; `max_tokens: 4096` should be specified to avoid hidden reasoning Content consuming all tokens.
- **Model-specific behavior:** `qwen/qwen4-35b-a3b` works reliably as a code reviewer with `enable_thinking: False` (see Lesson 3). Other models like `poolside/laguna-xs-2.1` consistently return 500 and should be avoided for the review stage.

**Key takeaway:** Model names are fragile. Document the exact form each provider expects, and test provisioning independently before building the pipeline on top of it.

---

## 3. Managing Reasoning Models (`reasoning_content`) & Latency

### The Problem
Extended-thinking models (`qwen/qwen4-35b-a3b`, `glm-5.3-flash`) can consume `max_tokens` inside a hidden `reasoning_content` field. When this happens:
- `message.content` may be empty or truncated.
- The socket can timeout at 120+ seconds while the model "thinks."
- Token usage appears inflated, but the actual useful output is lost.
- The `APPROVED` check via `.startswith("APPROVED")` fails if the model outputs `**APPROVED**` on the first line (markdown bolding).

### The Solution
- **Disable extended thinking:** Add `"chat_template_kwargs": {"enable_thinking": False}` and `"temperature": 0.1` to the JSON payload. This forces the model into a non-thinking mode that produces structured, direct output.
- **Reduce latency:** With thinking disabled, Stage 4 runtime dropped from >260s to ~50s with reliable `APPROVED` output.
- **Flexible APPROVED check:** Check `"APPROVED" in review_text.splitlines()[0].upper()` instead of `.startswith("APPROVED")`. This handles models that output `**APPROVED**` on line 1 (markdown bolding) or `APPROVED` on a later line.
- **Fallback extraction:** `review_text = (message.get("content") or message.get("reasoning_content") or "").strip()` — always try both fields, as some models place the response in `reasoning_content` when `content` is truncated.

**Key takeaway:** Extended thinking is a major latency and output-hazard risk for code-review use cases. Disabling it + checking the first line flexibly is a low-cost fix that dramatically improves reliability and speed.

---

## 4. Contract-First Prompt Alignment Across Planner, Builder & Reviewer

### The Problem
Prompt drift between stages caused false review rejections. Specifically:
- **Hermes** (Stage 1) would propose a 2-file package but occasionally suggest extra files like `dedup.go` and `dedup_test.go`.
- **OpenCode** (Stage 2) is constrained to `main.go` + `main_test.go` only via its prompt.
- **NVIDIA Reviewer** (Stage 4) would flag the absence of `dedup.go`/`dedup_test.go` as a "missing implementation," causing `CHANGES_REQUESTED` even though the code was complete per the 2-file contract.

The root cause: the planner, builder, and reviewer were never aligned on the same file-layout contract.

### The Solution
- **Hermes constraint:** Updated the Hermes prompt to explicitly state: *"Design the entire implementation for a 2-file Go package (`main.go` and `main_test.go` only—do NOT propose separate `dedup.go` or `dedup_test.go` files). Keep core processing functions pure over `io.Reader` and `io.Writer` (passing `errOut io.Writer` rather than hardcoding `os.Stderr`) so everything is directly unit-tested in `main_test.go`."*
- **OpenCode reinforcement:** The `run_opencode_build` prompt was updated to reinforce the same contract: *"Pass `errOut io.Writer` into your core processing function rather than hardcoding `os.Stderr`, and include direct table-driven unit tests for that function inside `main_test.go`."
- **Reviewer alignment:** The NVIDIA reviewer prompt was updated to include the full `task_description` + `plan_text`, ensuring the reviewer grades against the explicit spec and Hermes plan, not against its own assumptions.

**Result:** Review rejections due to "missing `dedup.go`" disappeared. All three stages now share the same 2-file `io.Writer` contract, and the reviewer's feedback is aligned with what was actually implemented.

**Key takeaway:** When multiple AI agents interact, their prompts must be contract-first. A mismatch between "what the planner promised," "what the builder delivered," and "what the reviewer expects" is a source of false rejections and wasted cycles. Aligning all three up front eliminates the problem entirely.

---

## 5. Live Streaming Telemetry & Fail-Fast Gates

### The Problem
Early versions used buffered subprocess calls (`subprocess.run`), which meant the pipeline couldn't report progress in real time. If a stage failed, it was often unclear *where* or *why*, and tokens were wasted continuing down the pipeline after a failure.

### The Solution
- **Line-by-line streaming:** Replaced buffered calls with `_run_subprocess_with_telemetry`, which writes every stdout chunk directly to `sys.stdout` via a daemon thread. A heartbeat prints after 15 seconds of silence, making it obvious the process is still alive.
- **Structured `telemetry.json`:** Every run writes a JSON file with 4 distinct `StageMetrics` entries: `hermmes_plan_metrics`, `build_metrics`, `test_metrics`, `review_metrics`. Each has `stage_name`, `start_ts`, `end_ts`, `duration_sec`, `exit_code`, `status` ("ok"/"fail"/"error").
- **Fail-fast stage gates:** After each stage, the pipeline checks the status and aborts immediately if it's not `"ok"`:
  - Stage 1 → Stage 2: if `hermmes_plan_metrics.status != "ok"`, stop.
  - Stage 2 → Stage 3: if `build_metrics.status != "ok"`, stop.
  - Stage 3 → Stage 4: if `test_metrics.status != "ok"`, stop.
  - This ensures zero tokens are wasted after a failed stage.

**Key takeaway:** Real-time streaming + structured telemetry + fail-fast gates make debugging transparent. You always know which stage failed, why, and no resources are wasted downstream of a failure.

---

## Summary

| Lesson | Primary Action |
|--------|----------------|
| Workspace Isolation | Timestamped run dirs + strip nested `.git` folders |
| Model Provisioning | Test live calls; document provider-specific name forms; `timeout=300`; avoid problematic models |
| Reasoning Models | Disable `enable_thinking`; check `"APPROVED" in splitlines()[0].upper()`; extract from both `content` and `reasoning_content` |
| Prompt Alignment | Contract-first prompts across planner, builder, reviewer; all three must share the same file-layout spec |
| Telemetry & Fail-Fast | Line-by-line streaming + structured `telemetry.json` + status check after every stage |

These lessons are not just retrospective—they're built into the current `factory.py`, `run-and-push.ps1`, and Docker image. Future iterations should continue to document new findings using the same format.

---

## Credits

Built as part of the AI Edge Lab 4-stage progression, coordinated by NVIDIA researchers. Special thanks to the Hermes agent team (Nous Research), OpenCode contributors, and the NVIDIA NIM team for model access and support.

---