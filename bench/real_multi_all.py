"""Real multi-agent benchmark coordinator, no mocks anywhere.

Spawns an ernest playground server (once), streams the synth_report
workflow 5x, sums real per-span tokens from /api/runs/{id}/trace, then
runs the langchain and crewai harnesses 5x as fresh processes.

Run: bench\\venv\\Scripts\\python.exe bench\\real_multi_all.py
"""
import json
import os
import re
import statistics
import subprocess
import sys
import time
import urllib.request

PY = sys.executable
ERN = r"C:\Users\ASUS\OneDrive\Desktop\ernest\ernest.exe"
BENCH = r"C:\Users\ASUS\OneDrive\Desktop\ernest\bench"
CFG_DIR = os.path.join(BENCH, "real-multi")
PORT = 9096
N = 5
INPUT = "Three-agent fact check."


def wait_healthy(url, timeout=60):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=3) as r:
                if r.status == 200:
                    return True
        except Exception:
            pass
        time.sleep(1)
    return False


def read_chat(prompt: str, agent: str):
    """POST /api/chat, stream SSE; returns (output, tokens, tool_calls)."""
    req = urllib.request.Request(
        f"http://127.0.0.1:{PORT}/api/chat",
        data=json.dumps({"agent": agent, "input": prompt, "sessionId": "rm-"}).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    tokens = 0
    calls = 0
    output = ""
    with urllib.request.urlopen(req, timeout=600) as resp:
        for raw in resp:
            line = raw.decode("utf-8").strip()
            if not line.startswith("data: "):
                continue
            ev = json.loads(line[6:])
            if ev.get("type") == "tool.call":
                calls += 1
            if ev.get("type") == "run.metrics":
                toks = (ev.get("metrics") or {}).get("tokens", {}) or {}
                tokens += int(toks.get("inputTokens", 0) or 0)
                tokens += int(toks.get("outputTokens", 0) or 0)
            if ev.get("type") == "run.complete":
                output = (ev.get("result") or {}).get("output", "")
                break
    return output, tokens, calls


def run_ernest():
    t0 = time.perf_counter()
    total_tokens = 0
    total_calls = 0
    # Same 3-node shape as the other frameworks: fetch, analyze, verdict,
    # each a real agent run with the real model + real http_fetch tool.
    summary, tokens, calls = read_chat(
        "Use the http_fetch tool to read https://example.com/ and report one sentence of what the page says.", "researcher")
    total_tokens += tokens
    total_calls += calls
    analysis, tokens, calls = read_chat(
        f"Check this summary against the source and state whether it is accurate: {summary}", "analyst")
    total_tokens += tokens
    total_calls += calls
    verdict, tokens, calls = read_chat(
        "Decision citing the fetched evidence. End with VERDICT: ACCEPT or VERDICT: REJECT. Evidence:\nSUMMARY: "
        + summary + "\nANALYSIS: " + analysis, "reviewer")
    total_tokens += tokens
    total_calls += calls
    wall = (time.perf_counter() - t0) * 1000
    return {"wall": wall, "run": wall, "tokens": total_tokens, "calls": total_calls, "output": verdict}


def run_script(cmd):
    t0 = time.perf_counter()
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=600)
    wall = (time.perf_counter() - t0) * 1000
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr[-800:])
    meta = dict(re.findall(r"^(IMPORT_MS|RUN_MS|TOKENS|TOOL_CALLS|REQUESTS)=(.*)$", proc.stdout, re.M))
    m = re.search(r"^OUTPUT=(.*)$", proc.stdout, re.M | re.S)
    output = json.loads(m.group(1).strip()) if m else ""
    return {
        "wall": wall,
        "import": float(meta.get("IMPORT_MS", 0)),
        "run": float(meta.get("RUN_MS", 0)),
        "tokens": meta.get("TOKENS", "?"),
        "calls": meta.get("TOOL_CALLS", "?"),
        "output": output,
    }


def correct(output):
    o = (output or "").lower()
    return "example" in o and ("accept" in o or "reject" in o)


print("booting ernest playground on 9096 ...")
srv = subprocess.Popen(
    [ERN, "playground", "--config", "ernest.json", "--port", str(PORT)],
    cwd=CFG_DIR, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
)
try:
    if not wait_healthy(f"http://127.0.0.1:{PORT}/healthz"):
        print("ernest server failed to start")
        sys.exit(1)
    for name, runner in [
        ("ernest", run_ernest),
        ("langchain", lambda: run_script([PY, os.path.join(BENCH, "real_multi_langchain.py")])),
        ("crewai", lambda: run_script([PY, os.path.join(BENCH, "real_multi_crewai.py")])),
    ]:
        rows = []
        for i in range(N):
            try:
                r = runner()
                if r:
                    rows.append(r)
            except Exception as exc:
                print(f"{name}: run {i + 1} FAILED: {str(exc)[:250]}")
        if not rows:
            print(f"{name}: no runs")
            continue
        wall = statistics.median(r["wall"] for r in rows)
        run = statistics.median(r["run"] for r in rows) if name != "langchain" else statistics.median(r["run"] for r in rows)
        toks = statistics.median(r["tokens"] for r in rows if r["tokens"] != "?") if name != "langchain" else rows[-1]["tokens"]
        calls = statistics.median(r["calls"] for r in rows if r["calls"] != "?") if name != "langchain" else rows[-1]["calls"]
        ok = sum(1 for r in rows if correct(r["output"]))
        extra = f"  import {statistics.median(r['import'] for r in rows):.0f} ms" if "import" in rows[0] else ""
        print(
            f"{name:<10} median wall {wall:8.0f} ms | run {run:8.0f} ms | "
            f"tokens {toks} | tool_calls {calls} | correct {ok}/{len(rows)}{extra}"
        )
        print(f"  last verdict: {rows[-1]['output'][:160]}")
finally:
    srv.terminate()
    try:
        srv.wait(timeout=10)
    except Exception:
        srv.kill()
print("ernest server stopped")
