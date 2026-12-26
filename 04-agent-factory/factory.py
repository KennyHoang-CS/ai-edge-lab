#!/usr/bin/env python3
"""Small, sequential multi-agent software factory. Python standard library only."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import urllib.request
import urllib.error

ROOT = Path(__file__).resolve().parent
WORK = ROOT / 'workspace'
REPORTS = ROOT / 'reports'

def run(args, cwd, timeout=300):
    print('> ' + ' '.join(args[:3]), flush=True)
    result = subprocess.run(args, cwd=cwd, capture_output=True, text=True, timeout=timeout)
    text = (result.stdout or '') + '\n' + (result.stderr or '')
    if result.returncode:
        raise RuntimeError(f"Command failed ({result.returncode}): {args[0]}\n{text[-5000:]}")
    return text.strip()

def review_with_nvidia(code):
    key = os.environ.get('NVIDIA_API_KEY')
    model = os.environ.get('NVIDIA_MODEL')
    if not key or not model:
        raise RuntimeError('Set NVIDIA_API_KEY and NVIDIA_MODEL first.')
    payload = json.dumps({'model': model, 'messages': [
        {'role': 'system', 'content': 'You are a Go reviewer. Check correctness, edge cases and tests. Start with APPROVED or CHANGES_REQUESTED, then explain briefly.'},
        {'role': 'user', 'content': code[:50000]}
    ], 'max_tokens': 8192, 'stream': False}).encode()
    req = urllib.request.Request('https://integrate.api.nvidia.com/v1/chat/completions', data=payload,
        headers={'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, timeout=120) as resp:
        data = json.load(resp)

    choice = data["choices"][0]
    message = choice["message"]

    print("Finish reason:", choice.get("finish_reason"))
    print("Token usage:", data.get("usage"))
    print("Content present:", bool(message.get("content")))
    print("Reasoning present:", bool(message.get("reasoning_content")))

    return message.get("content")

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('task', help='Small Go application to build')
    args = parser.parse_args()
    if not os.environ.get('NVIDIA_API_KEY') or not os.environ.get('NVIDIA_MODEL'):
        parser.error('Set NVIDIA_API_KEY and NVIDIA_MODEL first.')
    if WORK.exists() and any(WORK.iterdir()):
        parser.error('workspace/ is not empty. Move or clear it before a new run.')
    WORK.mkdir(exist_ok=True)
    REPORTS.mkdir(exist_ok=True)
    print('[1/4] Hermes planning...', flush=True)
    plan = run(['hermes', 'chat', '-q',
        'Act as a software planner. Write a concise implementation plan and acceptance criteria for this task: '
        + args.task + '. Go standard library only. Include tests. Do not write code.'], ROOT)
    (REPORTS / 'plan.md').write_text(plan + '\n')
    print('[2/4] OpenCode implementing...', flush=True)
    instruction = ('Implement this plan as a small Go application in the current directory. '
                   'Write Go unit tests. Use Go standard library only. Do not touch files outside this directory.\n' + plan)
    (REPORTS / 'implementation.log').write_text(run(['opencode', 'run', instruction], WORK) + '\n')
    for attempt in range(1, 4):
        print(f'[3/4] Running tests, attempt {attempt}/3...', flush=True)
        try:
            result = run(['go', 'test', './...'], WORK, timeout=120)
            (REPORTS / 'tests.txt').write_text(result + '\n')
            break
        except (RuntimeError, subprocess.TimeoutExpired) as exc:
            error = str(exc)
            (REPORTS / 'tests.txt').write_text(error + '\n')
            if attempt == 3:
                raise RuntimeError('Tests did not pass after 3 attempts. See reports/tests.txt') from exc
            fix = 'Fix the Go test failures in this directory. Do not touch files outside this directory.\n' + error[-5000:]
            with (REPORTS / 'repairs.log').open('a') as f:
                f.write(f'\nATTEMPT {attempt}\n' + run(['opencode', 'run', fix], WORK) + '\n')
    print('[4/4] NVIDIA reviewing...', flush=True)
    files = sorted(WORK.rglob('*.go'))
    if not files:
        raise RuntimeError('No Go files generated')
    code = '\n\n'.join(f'FILE: {p.relative_to(WORK)}\n{p.read_text()}' for p in files)
    review = review_with_nvidia('Task: ' + args.task + '\nPlan:\n' + plan + '\nTests passed.\n' + code)
    (REPORTS / 'review.md').write_text(review + '\n')
    print('\nTests passed. Review saved to reports/review.md')
    print(review[:1500])
    if not review.strip().upper().startswith('APPROVED'):
        print('Review requested changes. No automatic review-repair loop in this MVP.')
        return 2
    return 0

if __name__ == '__main__':
    try:
        sys.exit(main())
    except (RuntimeError, OSError, subprocess.TimeoutExpired, urllib.error.URLError, KeyError) as exc:
        print('Factory failed:', exc, file=sys.stderr)
        sys.exit(1)
