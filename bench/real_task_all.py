"""Coordinator: run each framework's real end-to-end task N times (real
OpenRouter model, real HTTP fetch), report median wall time, internal run
time, tokens, and whether the output actually described example.com.

Run: bench\\venv\\Scripts\\python.exe bench\\real_task_all.py
"""
import json
import os
import re
import statistics
import subprocess
import sys
import time

PY = sys.executable
ERN = r"C:\Users\ASUS\OneDrive\Desktop\ernest\ernest.exe"
BENCH = r"C:\Users\ASUS\OneDrive\Desktop\ernest\bench"
N = 5

FRAMEWORKS = [
    ("ernest", "binary"),
    ("langchain", [PY, os.path.join(BENCH, "real_task_langchain.py")]),
    ("crewai", [PY, os.path.join(BENCH, "real_task_crewai.py")]),
]


def run_ernest():
    t0 = time.perf_counter()
    proc = subprocess.run(
        [ERN, "run", "--config", os.path.join(BENCH, "real-task", "ernest.json"),
         "--agent", "bench-agent", "--input",
         "Use the http_fetch tool to read https://example.com/ and reply with exactly one sentence describing what the page is about.",
         "--no-memory", "--json"],
        capture_output=True, text=True, cwd=os.path.join(BENCH, "real-task"), timeout=300,
    )
    wall = (time.perf_counter() - t0) * 1000
    res = json.loads(proc.stdout)
    usage = res.get("usage") or {}
    tool_calls = sum(1 for m in (res.get("messages") or []) if m.get("role") == "tool")
    return {
        "wall_ms": wall,
        "run_ms": res.get("durationMs", 0.0),
        "tokens": f"{usage.get('inputTokens', 0)}+{usage.get('outputTokens', 0)}",
        "tool_calls": tool_calls,
        "output": res.get("output", ""),
        "status": res.get("status", ""),
    }


def run_script(cmd):
    t0 = time.perf_counter()
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=300)
    wall = (time.perf_counter() - t0) * 1000
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr[-800:])
    meta = dict(re.findall(r"^(IMPORT_MS|RUN_MS|TOKENS|TOOL_CALLS)=(.*)$", proc.stdout, re.M))
    out_m = re.search(r"^OUTPUT=(.*)$", proc.stdout, re.M | re.S)
    output = json.loads(out_m.group(1).strip()) if out_m else ""
    return {
        "wall_ms": wall,
        "run_ms": float(meta.get("RUN_MS", 0)),
        "import_ms": float(meta.get("IMPORT_MS", 0)),
        "tokens": meta.get("TOKENS", "?"),
        "tool_calls": meta.get("TOOL_CALLS", "?"),
        "output": output,
        "status": "completed",
    }


for name, cmd in FRAMEWORKS:
    rows = []
    for i in range(N):
        try:
            r = run_ernest() if name == "ernest" else run_script(cmd)
            rows.append(r)
        except Exception as exc:
            print(f"{name}: run {i + 1} FAILED: {str(exc)[:300]}")
    if not rows:
        continue
    wall = statistics.median(r["wall_ms"] for r in rows)
    run = statistics.median(r["run_ms"] for r in rows)
    ok = sum(1 for r in rows if "example" in r["output"].lower() and r["status"] == "completed")
    print(
        f"{name:<10} median wall {wall:8.0f} ms | internal run {run:8.0f} ms | "
        f"tokens {rows[-1]['tokens']} | tool_calls {rows[-1]['tool_calls']} | ok {ok}/{len(rows)}"
    )
    print(f"  last output: {rows[-1]['output'][:200]}")
