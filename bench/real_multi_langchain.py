"""LangChain + LangGraph real multi-agent benchmark: 3 sequential nodes,
each a real agent (create_agent) with a real fetch tool and the real
OpenRouter model. No mocks anywhere.

Run: bench\\venv\\Scripts\\python.exe bench\\real_multi_langchain.py
"""
import json
import os
import time
import urllib.request

t0 = time.perf_counter()
from langchain_openai import ChatOpenAI
from langchain_core.tools import tool as lc_tool
from langchain.agents import create_agent
from langgraph.graph import END, START, StateGraph
from typing_extensions import TypedDict
IMPORT_MS = (time.perf_counter() - t0) * 1000


@lc_tool("fetch")
def fetch(url: str) -> str:
    """Fetch a URL and return its plain text content."""
    with urllib.request.urlopen(url, timeout=30) as r:
        return r.read().decode("utf-8", "replace")[:4000]


llm = ChatOpenAI(
    model="openai/gpt-4o-mini",
    base_url="https://openrouter.ai/api/v1",
    api_key=os.environ["OPENROUTER_API_KEY"],
    request_timeout=120,
    max_retries=1,
)

TOOL_CALLS = {"n": 0}
TOKENS = {"in": 0, "out": 0}

QUESTIONS = [
    "Use the fetch tool to read https://example.com/ and report one sentence of what the page says.",
    "Check this summary against the source and state whether it is accurate: {prev}",
    "Decision citing the fetched evidence. End with VERDICT: ACCEPT or VERDICT: REJECT. Evidence: {prev}",
]


def run_agent(prompt: str) -> str:
    ag = create_agent(llm, tools=[fetch], system_prompt="You are a helpful agent. Use the fetch tool when asked to read a URL.")
    result = ag.invoke({"messages": [{"role": "user", "content": prompt}]})
    msgs = result["messages"]
    for m in msgs:
        um = getattr(m, "usage_metadata", None) or {}
        TOKENS["in"] += um.get("input_tokens", 0)
        TOKENS["out"] += um.get("output_tokens", 0)
        if getattr(m, "tool_calls", None):
            TOOL_CALLS["n"] += len(m.tool_calls)
    return msgs[-1].content or ""


class State(TypedDict):
    research: str
    analysis: str
    verdict: str


def node_research(state: State):
    return {"research": run_agent(QUESTIONS[0])}


def node_analyze(state: State):
    return {"analysis": run_agent(QUESTIONS[1].format(prev=state["research"]))}


def node_verdict(state: State):
    prev = f"SUMMARY: {state['research']}\nANALYSIS: {state['analysis']}"
    return {"verdict": run_agent(QUESTIONS[2].format(prev=prev))}


g = StateGraph(State)
g.add_node("research", node_research)
g.add_node("analyze", node_analyze)
g.add_node("verdict", node_verdict)
g.add_edge(START, "research")
g.add_edge("research", "analyze")
g.add_edge("analyze", "verdict")
g.add_edge("verdict", END)
app = g.compile()

t1 = time.perf_counter()
result = app.invoke({"research": "", "analysis": "", "verdict": ""})
RUN_MS = (time.perf_counter() - t1) * 1000

print(f"IMPORT_MS={IMPORT_MS:.0f}")
print(f"RUN_MS={RUN_MS:.0f}")
print(f"TOKENS={TOKENS['in']}+{TOKENS['out']}")
print(f"TOOL_CALLS={TOOL_CALLS['n']}")
print("OUTPUT=" + json.dumps(result["verdict"]))
