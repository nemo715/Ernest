"""Deterministic tests for the engine-binary bootstrap (runner.ensure_ernest_bin).

No network: downloads are faked, discovery sources are monkeypatched, and
the version check is injected. This keeps `pip install ernest` behavior
tested without touching GitHub.
"""

from __future__ import annotations

import urllib.error
from pathlib import Path

import pytest

from ernest import runner


@pytest.fixture
def isolated(monkeypatch, tmp_path):
    """Isolate binary discovery: no env, no PATH, no repo candidates."""
    monkeypatch.delenv("ERNEST_BIN", raising=False)
    monkeypatch.delenv("ERNEST_NO_DOWNLOAD", raising=False)
    monkeypatch.delenv("ERNEST_BIN_DIR", raising=False)
    monkeypatch.delenv("ERNEST_RELEASE_TAG", raising=False)
    monkeypatch.setattr(runner.shutil, "which", lambda _name: None)
    monkeypatch.setattr(runner, "_repo_candidates", lambda: [tmp_path / "ernest.exe"])
    monkeypatch.setattr(runner, "_platform_target", lambda: ("linux", "amd64"))
    return tmp_path


def test_env_ernest_bin_wins(monkeypatch, isolated):
    monkeypatch.setenv("ERNEST_BIN", "C:/custom/ernest.exe")
    assert runner.ensure_ernest_bin(cache=isolated, download=False) == "C:/custom/ernest.exe"


def test_downloads_when_missing(isolated, monkeypatch):
    calls: list = []

    def fake_download(dest: Path, tag=None):
        calls.append((str(dest), tag))
        dest.write_bytes(b"FAKEBIN")

    monkeypatch.setattr(runner, "_download_binary", fake_download)
    path = runner.ensure_ernest_bin(cache=isolated, verify=lambda _p: True)
    assert path == str(runner._cached_binary(isolated))
    assert len(calls) == 1
    assert calls[0][1] is None  # default tag computed inside _download_binary
    assert isolated.joinpath("ernest-linux-amd64").read_bytes() == b"FAKEBIN"


def test_cache_hit_skips_download(isolated, monkeypatch):
    cached = runner._cached_binary(isolated)
    cached.write_bytes(b"CACHED")
    monkeypatch.setattr(
        runner, "_download_binary",
        lambda _d, tag=None: pytest.fail("must not download when cached"),
    )
    assert runner.ensure_ernest_bin(cache=isolated) == str(cached)


def test_no_download_raises_with_build_hint(isolated):
    with pytest.raises(FileNotFoundError, match="ERNEST_BIN"):
        runner.ensure_ernest_bin(cache=isolated, download=False)


def test_download_error_cleans_up_partial_file(isolated, monkeypatch):
    monkeypatch.setattr(
        runner.urllib.request, "urlopen",
        lambda *a, **k: (_ for _ in ()).throw(urllib.error.HTTPError("u", 404, "Not Found", None, None)),
    )
    dest = runner._cached_binary(isolated)
    with pytest.raises(FileNotFoundError, match="could not download"):
        runner._download_binary(dest, tag="v9.9.9")
    assert not dest.exists()


def test_download_url_matches_platform(isolated, monkeypatch):
    seen: dict = {}

    def fake_urlopen(url, timeout):
        seen["url"] = url
        return _FakeResponse(b"BIN")

    monkeypatch.setattr(runner.urllib.request, "urlopen", fake_urlopen)
    monkeypatch.setattr(runner, "_platform_target", lambda: ("windows", "amd64"))
    runner._download_binary(runner._cached_binary(isolated), tag="v0.2.0")
    assert seen["url"] == "https://github.com/nemo715/Ernest/releases/download/v0.2.0/ernest-windows-amd64.exe"


def test_failed_version_check_removes_download(isolated, monkeypatch):
    def fake_download(dest: Path, tag=None):
        dest.write_bytes(b"BAD")

    monkeypatch.setattr(runner, "_download_binary", fake_download)
    with pytest.raises(FileNotFoundError, match="version check"):
        runner.ensure_ernest_bin(cache=isolated, verify=lambda _p: False)
    assert not runner._cached_binary(isolated).exists()


@pytest.mark.parametrize(
    "system,machine,want",
    [
        ("windows", "AMD64", ("windows", "amd64")),
        ("Linux", "x86_64", ("linux", "amd64")),
        ("Darwin", "arm64", ("darwin", "arm64")),
        ("Linux", "aarch64", ("linux", "arm64")),
    ],
)
def test_platform_target_mapping(monkeypatch, system, machine, want):
    monkeypatch.setattr(runner.platform, "system", lambda: system)
    monkeypatch.setattr(runner.platform, "machine", lambda: machine)
    assert runner._platform_target() == want


def test_unsupported_platform_raises(monkeypatch):
    monkeypatch.setattr(runner.platform, "system", lambda: "FreeBSD")
    with pytest.raises(FileNotFoundError, match="unsupported platform"):
        runner._platform_target()


class _FakeResponse:
    def __init__(self, payload: bytes):
        self._payload = payload
        self._sent = False

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False

    def read(self, _n=None):
        if self._sent:
            return b""  # EOF — copyfileobj loops until an empty read
        self._sent = True
        return self._payload
