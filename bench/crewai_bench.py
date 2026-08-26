"""CrewAI framework-overhead benchmark with a deterministic in-process mock LLM
(no network, no API keys) - the counterpart of ernest's mock bench.

Run: bench\\venv\\Scripts\\python.exe bench\\crewai_bench.py
"""
import statistics
import sys
import time

t0 = time.perf_counter()
from crewai import Agent, Crew, Task
from crewai.llms.base_llm import BaseLLM
IMPORT_S = time.perf_counter() - t0


CALLS = {"n": 0}


class MockLLM(BaseLLM):
    """Deterministic, zero-latency stand-in: returns a fixed string."""

    model: str = "mock-model"

    def call(self, messages, tools=None, callbacks=None, available_functions=None,
             from_task=None, from_agent=None, response_model=None):
        CALLS["n"] += 1
        return "Hello from the ernest crewai mock."

    def get_context_window_size(self):
        return 128000

    def supports_function_calling(self):
        return False


llm = MockLLM(model="mock-model")

agent = Agent(
    role="assistant",
    goal="Answer briefly.",
    backstory="You are a helpful assistant.",
    llm=llm,
    verbose=False,
)
task = Task(
    description="Say hello.",
    expected_output="A greeting.",
    agent=agent,
)
crew = Crew(agents=[agent], tasks=[task], verbose=False)

# Warmup (first kickoff builds caches/executors).
crew.kickoff()

N, W = 30, 1
ts = []
for _ in range(W):
    crew.kickoff()
for _ in range(N):
    a = time.perf_counter()
    crew.kickoff()
    ts.append(time.perf_counter() - a)
ts.sort()
mean = statistics.mean(ts) * 1e3
p = lambda x: ts[int(x * (N - 1))] * 1e3
print(
    f"{'crewai Crew.kickoff (1 agent, 1 task, mock)':<46s} "
    f"mean {mean:8.1f} ms  p50 {p(0.5):8.1f} ms  p95 {p(0.95):8.1f} ms  "
    f"{N / sum(ts):6.1f} runs/s"
)
print(f"crewai import time: {IMPORT_S * 1e3:.0f} ms")
print(f"modules loaded after imports: {len(sys.modules)}")
