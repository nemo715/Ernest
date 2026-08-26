"""CrewAI real end-to-end task: agent + real HTTP fetch tool + real model.

Same task as ernest bench/real-task: read https://example.com/ with the tool
and summarize in one sentence. Prints markers the coordinator parses.

Run: bench\\venv\\Scripts\\python.exe bench\\real_task_crewai.py
"""
import json
import os
import time
import urllib.request

os.environ.setdefault("CREWAI_DISABLE_TELEMETRY", "1")

t0 = time.perf_counter()
from crewai import Agent, Crew, Task, LLM
from crewai.tools import tool
IMPORT_MS = (time.perf_counter() - t0) * 1000

TASK_TEXT = "Use the fetch tool to read https://example.com/ and reply with exactly one sentence describing what the page is about."


@tool("fetch")
def fetch(url: str) -> str:
    """Fetch a URL and return its plain text content."""
    with urllib.request.urlopen(url, timeout=30) as r:
        return r.read().decode("utf-8", "replace")[:4000]


llm = LLM(
    model="openrouter/openai/gpt-4o-mini",
    api_key=os.environ["OPENROUTER_API_KEY"],
    base_url="https://openrouter.ai/api/v1",
    max_tokens=512,
)
agent = Agent(
    role="web analyst",
    goal="Read a URL with your tools and summarize precisely.",
    backstory="You are a helpful assistant. Use the fetch tool when asked to read a URL.",
    llm=llm,
    tools=[fetch],
    verbose=False,
)
task = Task(description=TASK_TEXT, expected_output="One sentence about the page.", agent=agent)
crew = Crew(agents=[agent], tasks=[task], verbose=False)

t1 = time.perf_counter()
result = crew.kickoff()
RUN_MS = (time.perf_counter() - t1) * 1000

usage = getattr(crew, "usage_metrics", None)
in_t = getattr(usage, "prompt_tokens", 0) if usage else 0
out_t = getattr(usage, "completion_tokens", 0) if usage else 0
reqs = getattr(usage, "successful_requests", 0) if usage else 0

print(f"IMPORT_MS={IMPORT_MS:.0f}")
print(f"RUN_MS={RUN_MS:.0f}")
print(f"TOKENS={in_t}+{out_t}")
print(f"TOOL_CALLS={reqs}")
print("OUTPUT=" + json.dumps(str(result)))
