---
name: python-repo-security-docstring-audit
description: "Audit Python repositories for missing module docstrings and hardcoded secret patterns"
version: 1.0.0
author: Hermes Agent
license: MIT
platforms: [windows, linux, macos]
metadata:
  hermes:
    tags: [repo_auditor, security audit, docstring audit]
    related_skills: []
---

# repo_auditor: Python repo security & docstring audit

**Use** when auditing a Python repository for missing module docstrings and hardcoded secret patterns such as `nvapi-` or `ghp_`. **Run** `py repo_auditor.py <directory>` [or `python repo_auditor.py <directory>`] to scan all `.py` files and produce a JSON report.

## Behavior

- Scans the given directory recursively for `.py` files
- Checks each file for a module-level docstring (via `ast.parse`)
- Detects hardcoded secrets: `nvapi-<prefix>`, `ghp_<36-char>`, `api_key="..."`, `password="..."`, `github_token="..."`
- Outputs a clean JSON report with a summary and per-file results
- Supports `--output <file>` to write the report to a JSON file

## CLI

```bash
py repo_auditor.py <directory> [--output <report.json>]
```

## Output JSON structure

```json
{
  "summary": {
    "total_files": 5,
    "files_with_missing_docstring": 2,
    "files_with_hardcoded_secrets": 1
  },
  "results": [
    {
      "path": "path/to/file.py",
      "docstring": true,
      "secrets": []
    }
  ]
}