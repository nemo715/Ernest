"""LangChain real end-to-end task: agent + real HTTP fetch tool + real model.

Same task as ernest bench/real-task: read https://example.com/ with the tool
and summarize in one sentence. Prints markers the coordinator parses.

Run: bench\\venv\\Scripts\\python.exe bench\\real_task_langchain.py
"""
import json
import os
import time
import urllib.request

t0 = time.perf_counter()
from langchain_openai import ChatOpenAI
from langchain_core.tools import tool as lc_tool
from langchain.agents import create_agent
IMPORT_MS = (time.perf_counter() - t0) * 1000

TASK = "Use the fetch tool to read https://example.com/ and reply with exactly one sentence describing what the page is about."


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
agent = create_agent(llm, tools=[fetch], system_prompt="You are a helpful assistant. Use the fetch tool when asked to read a URL.")

t1 = time.perf_counter()
result = agent.invoke({"messages": [{"role": "user", "content": TASK}]})
RUN_MS = (time.perf_counter() - t1) * 1000

messages = result["messages"]
out = messages[-1].content
in_t = out_t = 0
for m in messages:
    um = getattr(m, "usage_metadata", None) or {}
    in_t += um.get("input_tokens", 0)
    out_t += um.get("output_tokens", 0)
tool_calls = sum(1 for m in messages if getattr(m, "tool_calls", None))

print(f"IMPORT_MS={IMPORT_MS:.0f}")
print(f"RUN_MS={RUN_MS:.0f}")
print(f"TOKENS={in_t}+{out_t}")
print(f"TOOL_CALLS={tool_calls}")
print("OUTPUT=" + json.dumps(out))
