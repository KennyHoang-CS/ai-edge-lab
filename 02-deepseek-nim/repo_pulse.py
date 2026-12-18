#!/usr/bin/env python3
"""repo_pulse.py – Fetch a GitHub user's top repos and generate a pulse report."""

import argparse
import json
import os
import sys
from datetime import datetime, timezone
from urllib.request import urlopen, Request
from urllib.error import URLError, HTTPError

GITHUB_API_BASE = "https://api.github.com"


def _get_auth_headers():
    """Return auth headers if GITHUB_TOKEN is set, else empty dict."""
    token = os.environ.get("GITHUB_TOKEN")
    if token:
        return {"Authorization": f"Bearer {token}"}
    return {}


def github_request(url, headers=None):
    """Make a GET request to the GitHub REST API and return parsed JSON."""
    if headers is None:
        headers = {}
    headers = {**_get_auth_headers(), **headers}
    req = Request(url, headers=headers)
    try:
        with urlopen(req) as resp:
            return json.loads(resp.read().decode("utf-8"))
    except HTTPError as e:
        body = e.read().decode("utf-8") if e.fp else ""
        if e.code == 404:
            raise SystemExit(f"User not found: {url}")
        if e.code == 403:
            reset = e.headers.get("X-RateLimit-Reset", "")
            raise SystemExit(
                f"Rate limited (403). Reset at timestamp: {reset}\n"
                f"Response body: {body[:200]}"
            )
        raise SystemExit(f"HTTP error {e.code}: {e.reason}")
    except URLError as e:
        raise SystemExit(f"Network error reaching GitHub API: {e.reason}")


def _parse_username(url: str) -> str:
    """Extract username from a /users/{username} URL."""
    parts = url.rstrip("/").split("/")
    return parts[-1]


def get_user(username: str) -> dict:
    """Fetch user metadata from GitHub."""
    url = f"{GITHUB_API_BASE}/users/{username}"
    data = github_request(url)
    if isinstance(data, dict) and data.get("message") == "Not Found":
        raise SystemExit(f"User not found: {username}")
    return data


def get_top_repos(username: str, count: int = 5) -> list:
    """Fetch the top *count* repositories sorted by stars."""
    url = f"{GITHUB_API_BASE}/users/{username}/repos?sort=stars&per_page={count}"
    repos = github_request(url)
    if not isinstance(repos, list):
        return []
    return repos


def get_repo_languages(repo_full_name: str) -> dict:
    """Fetch the language-byte mapping for a repository."""
    owner, repo = repo_full_name.split("/", 1)
    url = f"{GITHUB_API_BASE}/repos/{owner}/{repo}/languages"
    return github_request(url)


def get_repo_last_push(repo_full_name: str) -> str:
    """Fetch the *pushed_at* timestamp for a repository."""
    owner, repo = repo_full_name.split("/", 1)
    url = f"{GITHUB_API_BASE}/repos/{owner}/{repo}"
    data = github_request(url)
    return data.get("pushed_at")


def analyze_languages(top_repos: list) -> dict:
    """Aggregate language byte counts across the given repositories."""
    language_bytes: dict = {}
    for repo in top_repos:
        repo_name = repo["full_name"]
        try:
            languages = get_repo_languages(repo_name)
            for lang, bc in languages.items():
                language_bytes[lang] = language_bytes.get(lang, 0) + bc
        except Exception as exc:  # noqa: BLE001
            print(f"Warning: languages failed for {repo_name}: {exc}", file=sys.stderr)
    return language_bytes


def analyze_commit_activity(top_repos: list, recent_days: int = 30) -> dict:
    """Return a dict of repo_name -> last_push_date (or a fallback string)."""
    cutoff = datetime.now(timezone.utc).timestamp() - recent_days * 86400
    activity: dict = {}
    for repo in top_repos:
        repo_name = repo["full_name"]
        try:
            pushed = get_repo_last_push(repo_name)
            if pushed:
                # Normalise ISO-8601 / RFC 3339 ending
                ts = datetime.fromisoformat(pushed.replace("Z", "+00:00")).timestamp()
                if ts > cutoff:
                    activity[repo_name] = pushed
                else:
                    activity[repo_name] = "No recent commits"
            else:
                activity[repo_name] = "Unknown"
        except Exception as exc:  # noqa: BLE001
            print(f"Warning: commit activity failed for {repo_name}: {exc}", file=sys.stderr)
            activity[repo_name] = "Error"
    return activity


def generate_markdown(username: str, user_data: dict, top_repos: list,
                       language_dist: dict, activity: dict) -> str:
    """Build a clean Markdown report string."""
    lines = []
    lines.append(f"# {username} – GitHub Pulse Report")
    lines.append(f"*Generated on: {datetime.now().strftime('%Y-%m-%d %H:%M:%S UTC')}*")
    lines.append("")

    # User info block
    if user_data.get("name"):
        lines.append(f"**Name:** {user_data['name']}")
    if user_data.get("blog"):
        lines.append(f"**Blog:** {user_data['blog']}")
    if user_data.get("bio"):
        lines.append(f"**Bio:** {user_data['bio']}")
    lines.append("")

    # Top repositories
    lines.append("## Top %(count)d Repositories by Stars" % {"count": len(top_repos)})
    for i, repo in enumerate(top_repos, start=1):
        lang = repo.get("language", "N/A") or "N/A"
        stars = repo.get("stargazers_count", repo.get("stars", 0))
        lines.append(f"{i}. **{repo['name']}** – {stars} ⭐ – {lang}")
    lines.append("")

    # Language distribution
    lines.append("## Language Distribution")
    if language_dist:
        for lang, bc in sorted(language_dist.items(), key=lambda kv: kv[1], reverse=True):
            lines.append(f"- **{lang}:** {bc} bytes")
    else:
        lines.append("_No language data available_")
    lines.append("")

    # Commit activity
    lines.append("## Recent Commit Activity")
    if activity:
        for repo_name, last_push in activity.items():
            lines.append(f"- **{repo_name}:** last push {last_push}")
    else:
        lines.append("_No commit activity data_")
    lines.append("")

    return "\n".join(lines)


def generate_json(username: str, user_data: dict, top_repos: list,
                   language_dist: dict, activity: dict) -> str:
    """Build a JSON report string."""
    report = {
        "username": username,
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "user": user_data,
        "top_repositories": top_repos,
        "language_distribution": language_dist,
        "commit_activity": activity,
    }
    return json.dumps(report, indent=2)


def main():
    parser = argparse.ArgumentParser(description="GitHub User Pulse Report")
    parser.add_argument("username", help="GitHub username to analyze")
    parser.add_argument(
        "--count", type=int, default=5, help="Number of top repos by stars (default: 5)"
    )
    args = parser.parse_args()

    user_data = get_user(args.username)
    top_repos = get_top_repos(args.username, args.count)
    language_dist = analyze_languages(top_repos)
    activity = analyze_commit_activity(top_repos)

    md_report = generate_markdown(args.username, user_data, top_repos, language_dist, activity)
    json_report = generate_json(args.username, user_data, top_repos, language_dist, activity)

    md_filename = f"{args.username}_pulse.md"
    json_filename = f"{args.username}_pulse.json"

    with open(md_filename, "w", encoding="utf-8") as f:
        f.write(md_report)

    with open(json_filename, "w", encoding="utf-8") as f:
        f.write(json_report)

    print(f"Reports saved: {md_filename}, {json_filename}")
    print(f"Profile: {user_data.get('login')} ({user_data.get('name', 'no name')})")
    if top_repos:
        print(f"Top repo: {top_repos[0]['full_name']} – {top_repos[0]['stars']} ⭐")


if __name__ == "__main__":
    main()