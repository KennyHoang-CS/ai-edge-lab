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

## Repository Layout

- `01-opencode-loop/` — Stage 1 experiments and utilities (self-healing loop building blocks).
- `02-deepseek-nim/` — Stage 2: DeepSeek Harness + NVIDIA NIM + GitHub Pulse tooling.
  - `repo_pulse.py` – CLI tool (std-lib only, optional `GITHUB_TOKEN` auth)
  - `test_repo_pulse.py` – 14 pytest unit tests (API mocking, 403/404 edge cases, auth headers, report generation)
  - `README.md` – this stage's documentation

## Getting Started

Each stage lives in its own folder with focused code and tests. Start with Stage 1:

```bash
cd 01-opencode-loop
python -m pytest -q
```

To run Stage 2 tests:

```bash
cd 02-deepseek-nim
py -m pytest test_repo_pulse.py -v
# all 14 tests pass
```

## License

MIT