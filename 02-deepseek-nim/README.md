# repo_pulse – GitHub User Pulse Report

A Python CLI tool that queries the public GitHub REST API (no auth required by default, optional `GITHUB_TOKEN` support) for a given username, fetches their top 5 repositories by stars, calculates language distribution and recent commit activity, and saves a clean Markdown + JSON report.

## Features

- **Standard library only** – no external dependencies (`urllib.request`, `json`, `argparse`)
- **Optional token auth** – set `GITHUB_TOKEN` env var to use `Authorization: Bearer <token>`, which raises the GitHub API rate limit from 60/hr to 5,000/hr
- **Edge-case handled** – 404 user-not-found and 403 rate-limit responses produce clear `SystemExit` messages
- **Reports** – generates `<username>_pulse.md` (Markdown) and `<username>_pulse.json` (JSON)

## Usage

```powershell
# Basic usage (no auth, 60 requests/hr limit)
py repo_pulse.py alice

# With GitHub token (5,000 requests/hr rate limit)
$env:GITHUB_TOKEN="ghp_yourtoken"
py repo_pulse.py alice
```

## Output

- `alice_pulse.md` – human-readable Markdown report
- `alice_pulse.json` – structured JSON report

## Tests

Run the pytest unit test suite:

```powershell
py -m pytest test_repo_pulse.py -v
```

All 14 tests pass, covering:
- User lookup (found / not-found 403/404)
- Top repositories fetch
- Language distribution aggregation
- Commit activity analysis
- Markdown & JSON report generation
- Auth header inclusion when `GITHUB_TOKEN` is set