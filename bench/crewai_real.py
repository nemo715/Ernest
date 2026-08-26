"""CrewAI real-model benchmark - same model, same endpoint, same prompt
as ernest bench -real and lc_real.py (openai/gpt-4o-mini via OpenRouter).

Run: $env:OPENROUTER_API_KEY=...; bench\\venv\\Scripts\\python.exe bench\\crewai_real.py
"""
import os
import statistics
import time

from crewai import Agent, Crew, Task, LLM

key = os.environ["OPENROUTER_API_KEY"]
llm = LLM(
    model="openrouter/openai/gpt-4o-mini",
    api_key=key,
    base_url="https://openrouter.ai/api/v1",
    max_tokens=512,
)

agent = Agent(
    role="assistant",
    goal="Answer with exactly the requested word.",
    backstory="You are a helpful assistant.",
    llm=llm,
    verbose=False,
)
task = Task(
    description="Reply with the single word: ok",
    expected_output="The word ok.",
    agent=agent,
)
crew = Crew(agents=[agent], tasks=[task], verbose=False)

N, W = 20, 1
crew.kickoff()  # warmup

ts = []
for _ in range(N):
    a = time.perf_counter()
    r = crew.kickoff()
    ts.append(time.perf_counter() - a)
ts.sort()
mean = statistics.mean(ts) * 1e3
p = lambda x: ts[int(x * (N - 1))] * 1e3
print(
    f"{'crewai Crew.kickoff (real gpt-4o-mini)':<46s} "
    f"mean {mean:6.1f} ms  p50 {p(0.5):6.1f} ms  p95 {p(0.95):6.1f} ms  "
    f"{N / sum(ts):6.2f} runs/s"
)
usage = getattr(crew, "usage_metrics", None)
if usage:
    print(f"token usage: {usage}")
