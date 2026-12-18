# AI Edge Lab

A 4-stage lab for building practical, resilient AI engineering workflows—from self-healing coding loops to multi-agent software delivery.

## Stages

### Stage 1: Self-Healing OpenCode Loops
Build tight feedback loops where an agent writes code, runs checks, reads failures, and iterates until the system is healthy. Focus: automated diagnosis, test-driven repair, and reliable local execution.

### Stage 2: DeepSeek Harness + NVIDIA NIM
Wire a DeepSeek-powered harness to NVIDIA NIM inference for fast, controllable model execution. Focus: model routing, prompt/tooling harnesses, and production-ready inference integration.

### Stage 3: Hermes Memory Loops
Add persistent memory to agent workflows so systems can recall context, learn from prior runs, and improve over time. Focus: memory capture/retrieval, stateful loops, and grounded decision-making.

### Stage 4: Multi-Agent Software Factories
Coordinate specialized agents across planning, implementation, testing, and review to ship software as a repeatable pipeline. Focus: orchestration, handoffs, quality gates, and scalable autonomous delivery.

## Repository Layout

- `01-opencode-loop/` — Stage 1 experiments and utilities (self-healing loop building blocks).

## Getting Started

Each stage lives in its own folder with focused code and tests. Start with Stage 1:

```bash
cd 01-opencode-loop
python -m pytest -q
```