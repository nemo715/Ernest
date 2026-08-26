"""CrewAI real multi-agent benchmark: sequential crew of 3 agents with a real
fetch tool, real OpenRouter model. No mocks anywhere.

Prints markers for the coordinator.

Run: bench\\venv\\Scripts\\python.exe bench\\real_multi_crewai.py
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

TOOL_CALLS = {"n": 0}
FETCH_TEXT = "Use the fetch tool to read https://example.com/ and report one sentence of what the page says."


@tool("fetch")
def fetch(url: str) -> str:
    """Fetch a URL and return its plain text content."""
    TOOL_CALLS["n"] += 1
    with urllib.request.urlopen(url, timeout=30) as r:
        return r.read().decode("utf-8", "replace")[:4000]


llm = LLM(
    model="openrouter/openai/gpt-4o-mini",
    api_key=os.environ["OPENROUTER_API_KEY"],
    base_url="https://openrouter.ai/api/v1",
    max_tokens=512,
)

researcher = Agent(role="researcher", goal="Read the URL and report facts from it.", backstory="You use the fetch tool when asked.", llm=llm, tools=[fetch], verbose=False)
analyst = Agent(role="analyst", goal="Judge summaries against the source.", backstory="Never invent details.", llm=llm, verbose=False)
reviewer = Agent(role="reviewer", goal="Issue a verdict citing evidence.", backstory="End with VERDICT: ACCEPT or VERDICT: REJECT.", llm=llm, verbose=False)

crew = Crew(
    agents=[researcher, analyst, reviewer],
    tasks=[
        Task(description=FETCH_TEXT, expected_output="One sentence from the fetched page.", agent=researcher),
        Task(description="Check this summary for accuracy: {{result}}", expected_output="An accuracy verdict sentence.", agent=analyst),
        Task(description="Final decision citing evidence. End with VERDICT: ACCEPT or VERDICT: REJECT.", expected_output="A verdict line.", agent=reviewer),
    ],
    process="sequential",
    verbose=False,
)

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
print(f"TOOL_CALLS={TOOL_CALLS['n']}")
print(f"REQUESTS={reqs}")
print("OUTPUT=" + json.dumps(str(result)))
