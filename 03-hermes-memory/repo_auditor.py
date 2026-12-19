#!/usr/bin/env python3
"""repo_auditor.py - Scan a directory for Python files and audit for missing docstrings and hardcoded secrets."""

import argparse
import ast
import json
import pathlib
import re
import sys


def find_python_files(directory):
    """Find all Python files in the given directory."""
    py_files = []
    for path in pathlib.Path(directory).rglob("*.py"):
        py_files.append(path)
    return sorted(py_files)


def check_docstring(source):
    """Check if a Python file has a module-level docstring.

    Uses ast.parse to determine if the first statement in the module
    is a string literal (the module docstring).
    """
    try:
        tree = ast.parse(source)
        if tree.body:
            first_stmt = tree.body[0]
            # Module docstring is an Expr node containing a string constant
            if isinstance(first_stmt, ast.Expr):
                if isinstance(first_stmt.value, ast.Constant):
                    if isinstance(first_stmt.value.value, str):
                        return True
                # Also handle Python 3.7- where it might be ast.Str
                if isinstance(first_stmt.value, ast.Str):
                    return True
        return False
    except SyntaxError:
        return False


def check_secrets(source):
    """Check for hardcoded secret patterns in the source code."""
    secrets = []

    # Patterns to detect hardcoded secrets
    patterns = [
        (r"nvapi-[a-zA-Z0-9_-]+", "nvapi_"),
        (r"ghp_[a-zA-Z0-9_-]{36}", "ghp_"),
        (r"api_key\s*=\s*['\"][^'\"]+['\"]", "api_key"),
        (r"password\s*=\s*['\"][^'\"]+['\"]", "password"),
        (r"github[_-]?token\s*=\s*['\"][^'\"]+['\"]", "github_token"),
    ]

    for pattern, name in patterns:
        matches = re.findall(pattern, source, re.IGNORECASE)
        for match in matches:
            secrets.append({
                "pattern": name,
                "match": match,
                "context": extract_context(source, match),
            })

    return secrets


def extract_context(source, match, context_chars=40):
    """Extract context around a match."""
    idx = source.find(match)
    if idx == -1:
        return ""
    start = max(0, idx - context_chars)
    end = min(len(source), idx + context_chars)
    return source[start:end].replace("\n", " ")


def audit_file(filepath):
    """Audit a single Python file."""
    try:
        source = pathlib.Path(filepath).read_text(encoding="utf-8")
    except Exception:
        return {
            "path": str(filepath),
            "docstring": None,
            "secrets": [],
            "error": "Could not read file",
        }

    # Check docstring
    has_docstring = check_docstring(source)

    # Check secrets
    secrets = check_secrets(source)

    return {
        "path": str(filepath),
        "docstring": has_docstring,
        "secrets": secrets,
    }


def main():
    parser = argparse.ArgumentParser(
        description="Audit Python repo for missing docstrings and hardcoded secrets"
    )
    parser.add_argument("directory", help="Directory to scan")
    parser.add_argument("-o", "--output", help="Output JSON report file")

    args = parser.parse_args()

    directory = pathlib.Path(args.directory)
    if not directory.exists():
        print(f"Error: Directory {directory} does not exist", file=sys.stderr)
        sys.exit(1)

    # Find Python files
    py_files = find_python_files(directory)

    # Audit each file
    results = []
    for filepath in py_files:
        result = audit_file(filepath)
        results.append(result)

    # Generate summary
    total_files = len(results)
    files_with_missing_docstring = sum(
        1 for r in results if not r["docstring"]
    )
    files_with_secrets = sum(1 for r in results if r["secrets"])

    report = {
        "summary": {
            "total_files": total_files,
            "files_with_missing_docstring": files_with_missing_docstring,
            "files_with_hardcoded_secrets": files_with_secrets,
        },
        "results": results,
    }

    # Output
    if args.output:
        with open(args.output, "w", encoding="utf-8") as f:
            json.dump(report, f, indent=2)
        print(f"Report written to {args.output}")
    else:
        print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()