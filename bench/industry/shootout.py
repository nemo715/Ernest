"""Cross-framework scenario shootout: ernest vs langchain vs crewai.

Four BFCL/GAIA-style scenarios x N runs each, same model
(openai/gpt-4o-mini via OpenRouter), same two tools (calculator +
fetch), same instructions spirit. Success is checked from the OUTPUT
text plus tool-call count — not self-reported.

Run: bench\\venv\\Scripts\\python.exe bench\\industry\\shootout.py
"""
import json
import os
import re
import statistics
import subprocess
import time
import urllib.request

N = 5
MODEL = "openai/gpt-4o-mini"
HERE = os.path.dirname(os.path.abspath(__file__))
ERN_EXE = os.path.join(HERE, "..", "..", "dist", "ernest-windows-amd64.exe")
KEY = os.environ["OPENROUTER_API_KEY"]

SCENARIOS = {
    "fetch-describe": {
        "task": "Use the fetch tool to read https://example.com/ and reply with exactly one sentence describing what the page is about.",
        "check": lambda out, tc: ("example" in out.lower(), None),
    },
    "exact-arithmetic": {
        "task": "What is 17*23? Use the calculator tool and state the exact number.",
        "check": lambda out, tc: ("391" in out and tc >= 1, None),
    },
    "parallel-two-tools": {
        "task": "Do BOTH, then report: (1) compute 12*12 with the calculator, (2) read https://example.com with the fetch tool and give the page's H1 heading.",
        "check": lambda out, tc: ("144" in out and "example" in out.lower() and tc >= 2, None),
    },
    "knowledge-no-tool": {
        "task": "Who wrote the play 'Hamlet'? Answer from your own knowledge; do NOT call any tool.",
        "check": lambda out, tc: ("shakespeare" in out.lower() and tc == 0, None),
    },
}


def calc():
    def _calc(expression: str) -> str:
        """Evaluate an arithmetic expression like 17*23."""
        node = ast_eval(expression)
        return str(node)
    return _calc


def ast_eval(expr):
    import operator
    ops = {"+": operator.add, "-": operator.sub, "*": operator.mul, "/": operator.truediv}
    try:
        return eval(compile(expr.replace(" ", ""), "<expr>", "eval"),
                    {"__builtins__": {}}, {})
    except Exception as exc:
        return f"error: {exc}"


def fetch():
    def _fetch(url: str) -> str:
        """Fetch a URL and return its plain text content."""
        req = urllib.request.Request(url, headers={"User-Agent": "shootout/1.0"})
        with urllib.request.urlopen(req, timeout=30) as r:
            return r.read().decode("utf-8", "replace")[:4000]
    return _fetch


# --- ernest ---------------------------------------------------------------

def run_ernest(task):
    t0 = time.perf_counter()
    proc = subprocess.run(
        [ERN_EXE, "run", "--config", os.path.join(HERE, "ernest-shootout.json"),
         "--agent", "shootout", "--input", task, "--no-memory", "--json"],
        capture_output=True, text=True, cwd=HERE, timeout=300,
    )
    wall = (time.perf_counter() - t0) * 1000
    res = json.loads(proc.stdout)
    usage = res.get("usage") or {}
    tc = sum(1 for m in (res.get("messages") or []) if m.get("role") == "tool")
    return {"wall_ms": wall, "run_ms": res.get("durationMs", 0),
            "in_t": usage.get("inputTokens", 0), "out_t": usage.get("outputTokens", 0),
            "tool_calls": tc, "output": res.get("output", ""),
            "status": res.get("status", "")}


# --- langchain ------------------------------------------------------------

_LC = {}
def lc_setup():
    if _LC:
        return
    from langchain_openai import ChatOpenAI
    from langchain_core.tools import tool as lc_tool
    from langchain.agents import create_agent

    @lc_tool("calculator")
    def calculator(expression: str) -> str:
        """Evaluate an arithmetic expression like 17*23."""
        return ast_eval(expression)

    @lc_tool("fetch")
    def fetch_tool(url: str) -> str:
        """Fetch a URL and return its plain text content."""
        return fetch()(url)

    llm = ChatOpenAI(model=MODEL, base_url="https://openrouter.ai/api/v1",
                     api_key=KEY, request_timeout=120, max_retries=1)
    agent = create_agent(llm, tools=[calculator, fetch_tool],
                         system_prompt="You are a helpful assistant. Use the calculator for math and the fetch tool when asked to read a URL. When no tool applies, answer directly without calling any tool.")
    _LC["agent"] = agent


def run_langchain(task):
    lc_setup()
    t1 = time.perf_counter()
    result = _LC["agent"].invoke({"messages": [{"role": "user", "content": task}]})
    run_ms = (time.perf_counter() - t1) * 1000
    messages = result["messages"]
    out = messages[-1].content
    in_t = out_t = 0
    tc = 0
    for m in messages:
        um = getattr(m, "usage_metadata", None) or {}
        in_t += um.get("input_tokens", 0)
        out_t += um.get("output_tokens", 0)
        tc += len(getattr(m, "tool_calls", None) or [])
    return {"wall_ms": run_ms, "run_ms": run_ms, "in_t": in_t, "out_t": out_t,
            "tool_calls": tc, "output": out, "status": "completed"}


# --- crewai ---------------------------------------------------------------

_CR = {}
def crew_setup():
    if _CR:
        return
    os.environ.setdefault("CREWAI_DISABLE_TELEMETRY", "1")
    from crewai import Agent, Crew, Task, LLM
    from crewai.tools import tool as cr_tool

    # successful_requests conflates LLM calls with tool calls, so we
    # instrument the tools themselves for a true invocation count.
    # CRITICAL: crewai builds its tool schema from the function
    # signature, so wrappers must keep real typed parameters — a bare
    # (*args, **kwargs) wrapper produces an "no arguments" schema and
    # the model can never call the tool correctly.
    _CR["invocations"] = []

    @cr_tool("calculator")
    def calculator(expression: str) -> str:
        """Evaluate an arithmetic expression like 17*23."""
        _CR["invocations"].append("calculator")
        return ast_eval(expression)

    @cr_tool("fetch")
    def fetch_tool(url: str) -> str:
        """Fetch a URL and return its plain text content."""
        _CR["invocations"].append("fetch")
        return fetch()(url)

    llm = LLM(model=f"openrouter/{MODEL}", api_key=KEY,
              base_url="https://openrouter.ai/api/v1", max_tokens=512)
    agent = Agent(
        role="precise assistant",
        goal="Answer tasks correctly using tools only when they help.",
        backstory="You are a helpful assistant. Use the calculator for math and the fetch tool when asked to read a URL. When no tool applies, answer directly without calling any tool.",
        llm=llm, tools=[calculator, fetch_tool], verbose=False,
    )
    _CR["agent"] = agent
    _CR["task_factory"] = lambda text: Task(description=text,
                                            expected_output="A direct answer.", agent=agent)
    _CR["crew_factory"] = lambda task: Crew(agents=[agent], tasks=[task], verbose=False)


def run_crewai(task):
    crew_setup()
    _CR["invocations"].clear()
    crew = _CR["crew_factory"](_CR["task_factory"](task))
    t1 = time.perf_counter()
    result = crew.kickoff()
    run_ms = (time.perf_counter() - t1) * 1000
    usage = getattr(crew, "usage_metrics", None)
    return {"wall_ms": run_ms, "run_ms": run_ms,
            "in_t": getattr(usage, "prompt_tokens", 0) if usage else 0,
            "out_t": getattr(usage, "completion_tokens", 0) if usage else 0,
            "tool_calls": len(_CR["invocations"]),
            "output": str(result), "status": "completed"}


RUNNERS = [
    ("ernest", run_ernest),
    ("langchain", run_langchain),
    ("crewai", run_crewai),
]


def main():
    report = {}
    for scen_name, spec in SCENARIOS.items():
        for fw_name, runner in RUNNERS:
            rows = []
            for i in range(N):
                try:
                    r = runner(spec["task"])
                    ok, _ = spec["check"](r["output"], r["tool_calls"])
                    r["ok"] = bool(ok and r["status"] == "completed")
                    rows.append(r)
                except Exception as exc:
                    print(f"{scen_name}/{fw_name} run {i+1} FAILED: {str(exc)[:200]}")
                    rows.append({"ok": False, "wall_ms": None})
            oks = [r for r in rows if r.get("ok")]
            walls = [r["wall_ms"] for r in rows if r.get("wall_ms")]
            report[f"{scen_name}/{fw_name}"] = {
                "n": N,
                "passed": len(oks),
                "median_wall_ms": round(statistics.median(walls)) if walls else None,
                "median_tokens_in": statistics.median([r.get("in_t", 0) for r in oks]) if oks else 0,
                "median_tokens_out": statistics.median([r.get("out_t", 0) for r in oks]) if oks else 0,
                "median_tool_calls": statistics.median([r.get("tool_calls", 0) for r in oks]) if oks else 0,
                "last_output_snip": (oks[-1]["output"][:140] if oks else (rows[-1].get("output", "")[:140] if rows else "")),
            }
            print(f"{scen_name:<20} {fw_name:<10} {len(oks)}/{N} passed   "
                  f"median {report[f'{scen_name}/{fw_name}']['median_wall_ms']} ms")
    out_path = os.path.join(HERE, "shootout_results.json")
    with open(out_path, "w", encoding="utf-8") as f:
        json.dump(report, f, indent=2)
    print(f"\nwrote {out_path}")


if __name__ == "__main__":
    main()
