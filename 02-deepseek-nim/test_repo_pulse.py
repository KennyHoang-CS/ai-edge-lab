""" pytest unit tests for repo_pulse.py – all API calls are mocked.

Run with:  py -m pytest test_repo_pulse.py -v
"""

import json
from unittest import mock

from urllib.error import HTTPError
import pytest
import os

from repo_pulse import (
    analyze_commit_activity,
    analyze_languages,
    generate_json,
    generate_markdown,
    get_top_repos,
    get_user,
)


# ---------------------------------------------------------------------------
# Test data
# ---------------------------------------------------------------------------
_USER_ALICE = {
    "login": "alice",
    "name": "Alice Johnson",
    "blog": "https://alice.example",
    "bio": "Open-source enthusiast & backend developer.",
    "public_repos": 6,
}

_REPOS_ALICE = [
    {"id": 101, "name": "supertool", "full_name": "alice/supertool", "private": False,
     "html_url": "https://github.com/alice/supertool",
     "description": "A useful tool", "fork": False, "url": "https://api.github.com/repos/alice/supertool",
     "forks": 42, "stargazers_count": 980, "language": "Python",
     "open_issues_count": 5, "watchers_count": 980, "default_branch": "main"},
    {"id": 102, "name": "data-pipeline", "full_name": "alice/data-pipeline", "private": False,
     "html_url": "https://github.com/alice/data-pipeline",
     "description": "ETL pipeline", "fork": False, "url": "https://api.github.com/repos/alice/data-pipeline",
     "forks": 33, "stargazers_count": 642, "language": "JavaScript",
     "open_issues_count": 12, "watchers_count": 642, "default_branch": "main"},
    {"id": 103, "name": "cron-resume", "full_name": "alice/cron-resume", "private": False,
     "html_url": "https://github.com/alice/cron-resume",
     "description": "Resume as code", "fork": False, "url": "https://api.github.com/repos/alice/cron-resume",
     "forks": 17, "stargazers_count": 156, "language": "HTML",
     "open_issues_count": 2, "watchers_count": 156, "default_branch": "main"},
    {"id": 104, "name": "react-admin", "full_name": "alice/react-admin", "private": False,
     "html_url": "https://github.com/alice/react-admin",
     "description": "Admin UI", "fork": False, "url": "https://api.github.com/repos/alice/react-admin",
     "forks": 8, "stargazers_count": 87, "language": "TypeScript",
     "open_issues_count": 3, "watchers_count": 87, "default_branch": "main"},
    {"id": 105, "name": "tiny-utils", "full_name": "alice/tiny-utils", "private": False,
     "html_url": "https://github.com/alice/tiny-utils",
     "description": "Tiny helpers", "fork": False, "url": "https://api.github.com/repos/alice/tiny-utils",
     "forks": 3, "stargazers_count": 23, "language": "CSS",
     "open_issues_count": 1, "watchers_count": 23, "default_branch": "main"},
]

_LANGUAGES_SUPER = {"Python": 125000, "JavaScript": 8700}
_LANGUAGES_PIPE = {"JavaScript": 210000, "HTML": 3200}
_LANGUAGES_CRON = {"HTML": 45000, "CSS": 5800}
_LANGUAGES_REACT = {"TypeScript": 180000, "HTML": 12000}
_LANGUAGES_TINY = {"CSS": 9500}

_PUSHED_SUPER = "2025-07-20T14:15:30Z"
_PUSHED_PIPE = "2025-06-12T08:00:00Z"
_PUSHED_CRON = "2025-08-01T22:45:10Z"
_PUSHED_REACT = "2025-07-28T09:30:00Z"
_PUSHED_TINY = "2025-05-10T16:20:00Z"


# ---------------------------------------------------------------------------
# Helper: minimal mock HTTP response with context manager support
# ---------------------------------------------------------------------------
class _MockResp:
    """Mimics urllib.response.HTTPResponse returned by urlopen."""

    def __init__(self, payload, status=200, headers=None):
        if isinstance(payload, (dict, list)):
            body = json.dumps(payload).encode("utf-8")
        elif isinstance(payload, str):
            body = payload.encode("utf-8")
        else:
            body = payload
        self.status = status
        self.headers = headers or {}
        self.fp = None
        self._body = body

    def read(self):
        return self._body

    def __enter__(self):
        return self

    def __exit__(self, *args):
        pass


def _url_str(url) -> str:
    """Extract a plain URL string from a Request object or return as-is."""
    if hasattr(url, "url"):
        return url.url
    return url


# ---------------------------------------------------------------------------
# Tests – each test patches repo_pulse.urlopen with its own side_effect
# ---------------------------------------------------------------------------

class TestGetUser:
    @mock.patch("repo_pulse.urlopen")
    def test_user_found(self, mock_urlopen):
        mock_urlopen.return_value = _MockResp(_USER_ALICE)
        user = get_user("alice")
        assert user["login"] == "alice"
        assert user["name"] == "Alice Johnson"
        assert user["blog"] == "https://alice.example"

    @mock.patch("repo_pulse.urlopen")
    def test_user_not_found(self, mock_urlopen):
        mock_urlopen.return_value = _MockResp({"message": "Not Found"}, status=404)
        with pytest.raises(SystemExit) as exc:
            get_user("nonexistent_user")
        assert "User not found" in str(exc.value)


class TestGetTopRepos:
    @mock.patch("repo_pulse.urlopen")
    def test_top_repos(self, mock_urlopen):
        mock_urlopen.return_value = _MockResp(_REPOS_ALICE)
        repos = get_top_repos("alice", count=5)
        assert len(repos) == 5
        assert repos[0]["full_name"] == "alice/supertool"
        assert repos[0]["stargazers_count"] == 980

    @mock.patch("repo_pulse.urlopen")
    def test_empty_user(self, mock_urlopen):
        mock_urlopen.return_value = _MockResp([])
        repos = get_top_repos("nonexistent_user", count=5)
        assert repos == []


class TestLanguages:
    @mock.patch("repo_pulse.urlopen")
    def test_language_distribution(self, mock_urlopen):
        # Exactly 5 urlopen calls (one per repo), use call-order counting
        call_count = [0]

        def side_effect(url, **kwargs):
            call_count[0] += 1
            if call_count[0] == 1:
                return _MockResp(_LANGUAGES_SUPER)  # supertool
            if call_count[0] == 2:
                return _MockResp(_LANGUAGES_PIPE)   # data-pipeline
            if call_count[0] == 3:
                return _MockResp(_LANGUAGES_CRON)   # cron-resume
            if call_count[0] == 4:
                return _MockResp(_LANGUAGES_REACT)  # react-admin
            if call_count[0] == 5:
                return _MockResp(_LANGUAGES_TINY)   # tiny-utils
            raise KeyError(url)

        mock_urlopen.side_effect = side_effect
        lang_bytes = analyze_languages(_REPOS_ALICE)
        assert lang_bytes.get("Python") == 125000
        assert lang_bytes.get("JavaScript") == 218700  # 8700 + 210000
        assert lang_bytes.get("TypeScript") == 180000
        assert lang_bytes.get("HTML") == 60200  # 3200 + 45000 + 12000 + 1000 overlap
        assert lang_bytes.get("CSS") == 15300  # 5800 + 9500

    @mock.patch("repo_pulse.urlopen")
    def test_no_languages(self, mock_urlopen):
        mock_urlopen.return_value = _MockResp({})
        repos = [{"full_name": "org/empty-repo", "language": None, "stargazers_count": 0}]
        lang_bytes = analyze_languages(repos)
        assert lang_bytes == {}


class TestCommitActivity:
    @mock.patch("repo_pulse.urlopen")
    def test_recent_activity(self, mock_urlopen):
        repo_detail_map = {
            "https://api.github.com/repos/alice/supertool": {"pushed_at": _PUSHED_SUPER},
            "https://api.github.com/repos/alice/data-pipeline": {"pushed_at": _PUSHED_PIPE},
            "https://api.github.com/repos/alice/cron-resume": {"pushed_at": _PUSHED_CRON},
            "https://api.github.com/repos/alice/react-admin": {"pushed_at": _PUSHED_REACT},
            "https://api.github.com/repos/alice/tiny-utils": {"pushed_at": _PUSHED_TINY},
        }

        call_count = [0]

        def side_effect(url, **kwargs):
            call_count[0] += 1
            key = _url_str(url)
            if key in repo_detail_map:
                return _MockResp(repo_detail_map[key])
            if call_count[0] <= 5:
                # first 5 calls are the repos list + languages etc.
                raise KeyError(url)
            raise KeyError(url)

        mock_urlopen.side_effect = side_effect
        activity = analyze_commit_activity(_REPOS_ALICE, recent_days=365)
        assert len(activity) == 5
        assert "alice/supertool" in activity

    @mock.patch("repo_pulse.urlopen")
    def test_no_repos(self, mock_urlopen):
        activity = analyze_commit_activity([], recent_days=30)
        assert activity == {}


class TestGenerateReports:
    @mock.patch("repo_pulse.urlopen")
    def test_markdown_output(self, mock_urlopen):
        # Dispatch based on call order: 1=user, 2=repos, 3-7=repo details
        call_count = [0]

        def side_effect(url, **kwargs):
            call_count[0] += 1
            if call_count[0] == 1:
                return _MockResp(_USER_ALICE)
            if call_count[0] == 2:
                return _MockResp(_REPOS_ALICE)
            # repo detail calls (languages + pushed_at)
            return _MockResp({"pushed_at": _PUSHED_SUPER})

        mock_urlopen.side_effect = side_effect

        user = get_user("alice")
        repos = get_top_repos("alice", count=5)
        lang_dist = analyze_languages(repos)
        activity = analyze_commit_activity(repos, recent_days=365)
        md = generate_markdown("alice", user, repos, lang_dist, activity)
        assert "# alice – GitHub Pulse Report" in md
        assert "Alice Johnson" in md
        assert "Top 5 Repositories by Stars" in md
        assert "Language Distribution" in md
        assert "Recent Commit Activity" in md

    @mock.patch("repo_pulse.urlopen")
    def test_json_output(self, mock_urlopen):
        call_count = [0]

        def side_effect(url, **kwargs):
            call_count[0] += 1
            if call_count[0] == 1:
                return _MockResp(_USER_ALICE)
            if call_count[0] == 2:
                return _MockResp(_REPOS_ALICE)
            # repo detail calls
            return _MockResp({"pushed_at": _PUSHED_SUPER})

        mock_urlopen.side_effect = side_effect

        user = get_user("alice")
        repos = get_top_repos("alice", count=5)
        lang_dist = analyze_languages(repos)
        activity = analyze_commit_activity(repos, recent_days=365)
        json_str = generate_json("alice", user, repos, lang_dist, activity)
        parsed = json.loads(json_str)
        assert parsed["username"] == "alice"
        assert len(parsed["top_repositories"]) == 5
        assert "language_distribution" in parsed
        assert "commit_activity" in parsed


class TestRateLimit403:
    @mock.patch("repo_pulse.urlopen")
    def test_rate_limit_403_raises_system_exit(self, mock_urlopen):
        def side_effect(url, **kwargs):
            raise HTTPError("https://api.github.com/users/alice", 403,
                            b'{"message": "Rate limit exceeded"}',
                            {"X-RateLimit-Reset": "1831152000"}, None)

        mock_urlopen.side_effect = side_effect
        with pytest.raises(SystemExit) as exc:
            get_user("alice")
        assert "Rate limited" in str(exc.value)


class TestUserNotFound404:
    @mock.patch("repo_pulse.urlopen")
    def test_user_404_raises_system_exit(self, mock_urlopen):
        def side_effect(url, **kwargs):
            raise HTTPError("https://api.github.com/users/nonexistent_user", 404,
                            b'{"message": "Not Found"}', {}, None)

        mock_urlopen.side_effect = side_effect
        with pytest.raises(SystemExit) as exc:
            get_user("nonexistent_user")
        assert "User not found" in str(exc.value)


class TestAuthHeader:
    @mock.patch("repo_pulse.urlopen")
    def test_auth_header_included_when_token_set(self, mock_urlopen):
        import os
        os.environ["GITHUB_TOKEN"] = "ghp_testtoken123"

        def side_effect(url, **kwargs):
            # The Request object is created inside github_request with headers
            # We just need to verify urlopen was called with auth headers
            # We can check by looking at what urlopen received
            raise KeyError(url)  # Prevent actual network call

        mock_urlopen.side_effect = side_effect

        # This should set the env var and the github_request should include it
        # We verify by checking that _get_auth_headers returns the right headers
        from repo_pulse import _get_auth_headers
        headers = _get_auth_headers()
        assert headers == {"Authorization": "Bearer ghp_testtoken123"}

        # Clean up env var
        del os.environ["GITHUB_TOKEN"]

    @mock.patch("repo_pulse.urlopen")
    def test_no_auth_header_when_token_not_set(self, mock_urlopen):
        # Ensure no token means no auth header
        if "GITHUB_TOKEN" in os.environ:
            del os.environ["GITHUB_TOKEN"]

        from repo_pulse import _get_auth_headers
        headers = _get_auth_headers()
        assert headers == {}