"""Runs a Python-authored crew on the ernest Go engine (subprocess).

Honest scope: this module does **not** reimplement the agent engine. It
writes the crew's config to ``ernest.json`` (+ ``.env.example``), finds
the ``ernest`` binary and executes it — exactly the two steps a user
performs by hand. One engine, one source of truth.

Binary discovery order:

1. the ``ERNEST_BIN`` environment variable
2. ``ernest`` on ``PATH``
3. ``ernest.exe`` / ``ernest`` next to this package's repository root
   (developer convenience)
4. a cached binary in ``~/.ernest/bin`` (or ``ERNEST_BIN_DIR``)
5. **auto-download** from the project's GitHub releases into the cache
   dir — so ``pip install ernest`` alone is enough to run crews
   (the Playwright pattern). Set ``ERNEST_NO_DOWNLOAD=1`` to opt out.

See :func:`ensure_ernest_bin` for the full policy.
"""

from __future__ import annotations

import json
import os
import platform
import shutil
import subprocess
import sys
import urllib.request
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Sequence

from .types import RunResult

# GitHub release URL pattern for the engine binary (tag, os, arch).
RELEASE_TEMPLATE = "https://github.com/nemo715/Ernest/releases/download/{tag}/ernest-{os}-{arch}{ext}"


def _platform_target() -> tuple:
    """Map the running platform to a release asset (os, arch)."""
    system = platform.system().lower()
    machine = platform.machine().lower()
    if system == "windows":
        os_name = "windows"
    elif system == "darwin":
        os_name = "darwin"
    elif system == "linux":
        os_name = "linux"
    else:
        raise FileNotFoundError(f"ernest: unsupported platform {system!r} — build from source: go build -o ernest ./cmd/ernest")
    arch = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(machine)
    if arch is None:
        raise FileNotFoundError(f"ernest: unsupported architecture {machine!r} — build from source: go build -o ernest ./cmd/ernest")
    return os_name, arch


def _cache_dir() -> Path:
    """Cache directory for downloaded engine binaries."""
    env = os.environ.get("ERNEST_BIN_DIR")
    if env:
        return Path(env)
    if sys.platform == "win32":
        base = os.environ.get("LOCALAPPDATA") or str(Path.home() / "AppData" / "Local")
        return Path(base) / "ernest" / "bin"
    return Path.home() / ".ernest" / "bin"


def _cached_binary(cache: Path) -> Path:
    """Path of the cached engine binary for this platform."""
    os_name, arch = _platform_target()
    name = f"ernest-{os_name}-{arch}" + (".exe" if os_name == "windows" else "")
    return cache / name


def _download_binary(dest: Path, tag: Optional[str] = None) -> None:
    """Download the engine binary from GitHub releases into ``dest``.

    Honoring the ``ERNEST_RELEASE_TAG`` override (default: the SDK's own
    version, ``v0.2.0`` → tag ``v0.2.0``). Raises ``FileNotFoundError``
    with build instructions when the asset does not exist (e.g. release
    not yet published for this platform).
    """
    if tag is None:
        from . import __version__  # lazy: avoids import cycle at package init
        tag = os.environ.get("ERNEST_RELEASE_TAG") or f"v{__version__}"
    os_name, arch = _platform_target()
    ext = ".exe" if os_name == "windows" else ""
    url = RELEASE_TEMPLATE.format(tag=tag, os=os_name, arch=arch, ext=ext)
    dest.parent.mkdir(parents=True, exist_ok=True)
    try:
        with urllib.request.urlopen(url, timeout=60) as resp, open(dest, "wb") as fh:
            shutil.copyfileobj(resp, fh)
    except Exception as exc:  # 404, DNS, proxy, ...
        dest.unlink(missing_ok=True)
        raise FileNotFoundError(
            f"ernest: could not download the engine binary from {url} ({exc}). "
            "Build it from the repo (go build -o ernest ./cmd/ernest) and put it on PATH, "
            "set ERNEST_BIN, or set ERNEST_NO_DOWNLOAD=1 to disable auto-download."
        ) from exc
    if os_name != "windows":
        dest.chmod(0o755)


def _repo_candidates() -> List[Path]:
    """Dev-checkout candidates (repo root next to the package)."""
    repo = Path(__file__).resolve().parents[2]
    return [repo / "ernest.exe", repo / "ernest"]


def ensure_ernest_bin(
    cache: Optional[Path] = None,
    verify: Optional[Callable[[Path], bool]] = None,
    download: Optional[bool] = None,
) -> str:
    """Locate (or fetch) the ``ernest`` engine binary.

    Discovery order: ``ERNEST_BIN`` → PATH → repo root (dev checkout) →
    cache dir → auto-download from GitHub releases. ``verify`` is called
    with the downloaded path (default: run ``<bin> version``); when it
    fails the download is removed and the function raises.
    """
    env = os.environ.get("ERNEST_BIN")
    if env:
        return env
    on_path = shutil.which("ernest")
    if on_path:
        return on_path
    for candidate in _repo_candidates():
        if candidate.is_file():
            return str(candidate)
    cache = cache or _cache_dir()
    cached = _cached_binary(cache)
    if cached.is_file():
        return str(cached)
    if download is None:
        download = os.environ.get("ERNEST_NO_DOWNLOAD") != "1"
    if not download:
        raise FileNotFoundError(
            "ernest binary not found: set ERNEST_BIN or put `ernest` on PATH "
            "(build it from the repo with: go build -o ernest ./cmd/ernest)"
        )
    _download_binary(cached)
    ok = verify(cached) if verify is not None else _runs_version(cached)
    if not ok:
        cached.unlink(missing_ok=True)
        raise FileNotFoundError(
            f"ernest: downloaded binary at {cached} failed the version check. "
            "Rebuild from the repo and set ERNEST_BIN, or set ERNEST_NO_DOWNLOAD=1."
        )
    return str(cached)


def _runs_version(binary: Path) -> bool:
    """True when the binary executes and reports a version."""
    try:
        proc = subprocess.run(
            [str(binary), "version"],
            capture_output=True, text=True, timeout=30, check=False,
        )
        return proc.returncode == 0 and "ernest" in proc.stdout.lower()
    except Exception:
        return False


def find_ernest_bin() -> str:
    """Locate the ``ernest`` binary or raise ``FileNotFoundError``.

    Full discovery policy — including cache + auto-download — lives in
    :func:`ensure_ernest_bin`; this is the compatibility entry point.
    """
    return ensure_ernest_bin()


def write_project(config: Dict[str, Any], directory: Path, overwrite: bool = True) -> Path:
    """Write ``ernest.json`` + ``.env.example`` for the given config dict.

    Returns the config path. ``.env.example`` lists the API key env vars
    the agents' providers may need (``apiKeyEnv`` or the provider's
    default), one empty assignment per line.
    """
    directory.mkdir(parents=True, exist_ok=True)
    config_path = directory / "ernest.json"
    if config_path.exists() and not overwrite:
        raise FileExistsError(f"{config_path} already exists")
    config_path.write_text(json.dumps(config, indent=2) + "\n", encoding="utf-8")

    env_keys: List[str] = []
    defaults = {"openai": "OPENAI_API_KEY", "compatible": "OPENROUTER_API_KEY", "ollama": ""}
    for agent in config.get("agents", []):
        key = agent.get("apiKeyEnv") or defaults.get((agent.get("provider") or "").lower(), "")
        if key and key not in env_keys:
            env_keys.append(key)
    env_path = directory / ".env.example"
    env_path.write_text(
        "".join(f"{k}=\n" for k in env_keys) or "# no API keys needed (mock providers)\n",
        encoding="utf-8",
    )
    return config_path


def run_ernest(
    args: Sequence[str],
    binary: Optional[str] = None,
    cwd: Optional[Path] = None,
    timeout: float = 300.0,
    capture: bool = False,
) -> subprocess.CompletedProcess:
    """Execute ``ernest`` with ``args`` and return the completed process.

    By default stdout/stderr inherit the Python process (streaming stays
    live); ``capture=True`` collects stdout for JSON result parsing.
    """
    bin_path = binary or find_ernest_bin()
    cmd = [bin_path, *args]
    return subprocess.run(
        cmd,
        cwd=str(cwd) if cwd else None,
        timeout=timeout,
        check=False,
        capture_output=capture,
        text=bool(capture),
    )


def _run_and_parse(
    config: Dict[str, Any],
    args: Sequence[str],
    binary: Optional[str] = None,
    cwd: Optional[Path] = None,
) -> RunResult:
    """Write the config, run ``ernest run ... --json`` and parse the result."""
    directory = cwd or Path.cwd()
    write_project(config, directory)
    proc = run_ernest([*args, "--json"], binary=binary, cwd=directory, capture=True)
    if proc.returncode != 0:
        raise subprocess.CalledProcessError(proc.returncode, "ernest " + " ".join(args))
    try:
        payload = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        raise RuntimeError(
            f"ernest did not print a JSON result (stdout: {proc.stdout[:200]!r})"
        ) from exc
    result = RunResult.from_dict(payload)
    if result is None:
        raise RuntimeError(f"unexpected ernest result payload: {payload!r}")
    return result


def run_team(
    config: Dict[str, Any],
    team: str,
    input: str,
    binary: Optional[str] = None,
    cwd: Optional[Path] = None,
) -> RunResult:
    """Run the named team from a config dict (``ernest run --team``)."""
    return _run_and_parse(config, ["run", "--team", team, "--input", input], binary=binary, cwd=cwd)


def run_workflow(
    config: Dict[str, Any],
    workflow: str,
    input: str,
    binary: Optional[str] = None,
    cwd: Optional[Path] = None,
) -> RunResult:
    """Run the named workflow from a config dict (``ernest run --workflow``)."""
    return _run_and_parse(config, ["run", "--workflow", workflow, "--input", input], binary=binary, cwd=cwd)


def run_agent(
    config: Dict[str, Any],
    agent: str,
    input: str,
    binary: Optional[str] = None,
    cwd: Optional[Path] = None,
) -> RunResult:
    """Run a single agent from a config dict (``ernest run --agent``)."""
    return _run_and_parse(config, ["run", "--agent", agent, "--input", input], binary=binary, cwd=cwd)


def doctor(
    config: Dict[str, Any],
    binary: Optional[str] = None,
    cwd: Optional[Path] = None,
) -> subprocess.CompletedProcess:
    """Validate a config dict with the Go validator (``ernest doctor``)."""
    directory = cwd or Path.cwd()
    config_path = write_project(config, directory)
    proc = run_ernest(["doctor", "--config", str(config_path)], binary=binary, cwd=directory)
    if proc.returncode != 0:
        raise subprocess.CalledProcessError(proc.returncode, "ernest doctor")
    return proc


def main() -> int:
    """Delegate to the ``python -m ernest`` CLI (see ``__main__.py``)."""
    from .__main__ import main as cli_main

    return cli_main(sys.argv[1:])
