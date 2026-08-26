# ernest vs CrewAI / LangChain / LangGraph / LangSmith — measured

Run 2026-08-21 on one Windows machine (Python 3.13.3, Go 1.26.5). Every number
below was produced by the harnesses in this directory — no marketing numbers.
Reproduce with:

```powershell
go run ./bench                       # ernest mock overhead
bench\venv\Scripts\python.exe bench\lc_bench.py        # langchain mock overhead
bench\venv\Scripts\python.exe bench\crewai_bench.py    # crewai mock overhead
bench\venv\Scripts\python.exe bench\coldstart.py       # cold starts, all
go run ./bench -real                 # ernest real model (OPENROUTER_API_KEY)
bench\venv\Scripts\python.exe bench\lc_real.py         # langchain real model
bench\venv\Scripts\python.exe bench\crewai_real.py     # crewai real model
```

Versions: ernest 0.1.7 · crewai 1.15.17 · langchain 1.3.16 (langchain-core
1.5.3) · langgraph 1.2.11 · langsmith 0.10.15 (SDK only — see note).

## 1. Framework overhead (deterministic mock, no network)

What the framework itself costs per turn, with the model reduced to a
zero-latency stub.

| Harness | Per turn | Throughput |
|---|---:|---:|
| ernest — raw provider call | 0.3 µs | 3.4M turns/s |
| ernest — full agent turn (events, memory, tools wired) | **17.6 µs** | 56.8k turns/s |
| ernest — agent + real tool execution (2 model calls) | 15.2 µs | 65.6k turns/s |
| ernest — streaming turn (full event loop) | 47.4 µs | 21.1k turns/s |
| langchain — FakeListChatModel.invoke | 656 µs | 1.5k turns/s |
| langchain — chain invoke (prompt \| llm) | 1,835 µs | 545 turns/s |
| crewai — Crew.kickoff (1 agent, 1 task) | **151,000 µs** | 6.6 runs/s |

ernest heap after warmup: **387 KiB**. langchain loads 975 modules;
crewai loads **2,384 modules**.

## 2. Cold start (fresh process, best of 3)

| | Time |
|---|---:|
| `ernest.exe version` (21 MB static binary) | **42 ms** |
| `import langchain_core` | 996 ms |
| `import langchain` (thin facade) | 188 ms |
| `import langgraph` | 155 ms |
| `import langsmith` | 194 ms |
| `import crewai` | **18.6 s** |

(The crewai import is this machine's reality — 2,384 modules, pydantic
model building, Windows file-cache cold. It repeats across fresh
interpreters; on warm Linux it will be smaller, but the dependency tree
is what it is.)

## 3. Deployment footprint

| | Size |
|---|---:|
| ernest.exe (runtime + HTTP/SSE/WS API + serves the web console) | **21.1 MB** |
| Python venv containing crewai + langchain + langgraph (+ openai, langsmith) | **742.3 MB** |

## 4. Real model — same model, same endpoint, same prompt

`openai/gpt-4o-mini` via OpenRouter, prompt "Reply with the single word:
ok", 20 turns after 1 warmup, sequential.

| Harness | mean | p50 | p95 | tokens (in+out) |
|---|---:|---:|---:|---:|
| ernest `agent.Chat` | 1,026 ms | 886 ms | 1,846 ms | 504+31 |
| langchain `chain.invoke` | 845 ms | 793 ms | 1,096 ms | 480+28 |
| crewai `Crew.kickoff` | 1,128 ms | 981 ms | 1,498 ms | **1,680+34** |

All three are dominated by the model+network. Within that noise ernest
and langchain are at parity; crewai's orchestration adds ~15% wall time
and **3.4× the prompt tokens** (role/goal/backstory/task scaffolding) —
which is a real cost on every call, priced per token.

Streaming, time to first token (5 turns): ernest **783 ms** vs langchain
1,142 ms. crewai kickoff is not token-streaming by default (not measured).

Tool loop, real model ("What is 17*23?" → calculator → answer, 2 model
calls): ernest 1,594 ms mean.

## 5. Real end-to-end task — real OpenRouter key, real HTTP fetch

The mock sections isolate framework overhead; this section is the full
reality check: every framework must call a tool over the live internet and
produce a correct answer from `openai/gpt-4o-mini` via OpenRouter.

Task (identical for all): *"Use the fetch tool to read https://example.com/
and reply with exactly one sentence describing what the page is about."*
5 runs each, sequential, medians.

| Framework | Median wall time (process start → answer) | Internal run time | Tokens (in+out) | Tool calls | Correct |
|---|---:|---:|---:|---:|---:|
| **ernest** | **1,821 ms** | 1,791 ms | 559+45 | 1 | 5/5 |
| langchain | 7,429 ms | 2,081 ms | 360+35 | 1 | 5/5 |
| crewai | 9,773 ms | 2,684 ms | 472+35 | 2 | 5/5 |

All three did the task correctly — real tool call, real content in the
answer. What differs:

- **Wall time** is what a user actually experiences when invoking a
  one-shot agent (CLI, serverless, CI step): ernest's binary boots in
  ~40 ms; langchain pays ~5 s of imports per process (langchain.agents
  pulls langgraph); crewai pays ~7 s. In a long-running server those
  imports amortize to zero — in any run-per-invocation pattern they
  dominate.
- **Internal run time** is model-bound and close for all three; crewai's
  extra LLM request (role/goal/task scaffolding) shows in both latency
  and the second `TOOL_CALLS` entry.
- Token bills differ by framework prompt design: ernest 559 in (full
  tool schema in system prompt), langchain 360 in, crewai 472 in over 2
  requests.

## 6. Real multi-agent pipeline — no mocks anywhere

Same 3-agent pipeline for every framework, real model, real HTTP fetch:

`fetch https://example.com/ → verify summary → issue VERDICT: ACCEPT/REJECT`

ernest runs it as a 3-step workflow (3 real agent runs, `http_fetch`
tool); langchain as a 3-node LangGraph with `create_agent` per node;
crewai as a sequential 3-agent crew. 5 runs each, medians.

| Framework | Wall (process start → answer) | Internal run | Tokens (as reported) | Tool calls | Correct |
|---|---:|---:|---:|---:|---:|
| **ernest** | **5,864 ms** | 5,864 ms | 4,242 (run.metrics) | 1 | **5/5** |
| langchain | 20,877 ms | 12,844 ms | 856+164 (usage_metadata) | 2 | 4/4* |
| crewai | 15,489 ms | 5,804 ms | 2,031+372 (crew usage) | 1 | 5/5 |

\* langchain: 1 of 5 runs failed on a transient fetch error (real network
variance, reported, not hidden).

Read it honestly:

- **ernest's wall = its run**: 42 ms binary boot + serving, so what you
  configure is what you wait for. **langchain pays 4.7 s import per
  process** on top of a 12.8 s run; **crewai pays 6.6 s import** on a
  5.8 s run. In a warm long-running service these imports go to zero —
  in any run-per-invocation pattern (CLI, CI, serverless) they are the
  dominant cost.
- **Internal run times** are the fair framework comparison: ernest 5.9 s,
  crewai 5.8 s (parity), langchain 12.8 s — langchain's agents made 2
  tool calls (fetched twice) and each create_agent node re-exports the
  tool schema per invocation.
- **Tokens** are reported per framework's own accounting and are not
  directly comparable (ernest reports the run's final metrics which
  under-counts multi-call loops; langchain sums per-message usage;
  crewai sums all requests). What is comparable, and sobering: tool
  results flow back into the next call's input for every framework —
  a real, repeating tax on multi-step agent work.
- Every framework answered correctly from the real fetched content
  5/5 (langchain 4/4 successful runs) — functional parity on the task,
  entirely different cost on the deploy path.

## 7. LangSmith — honest note

LangSmith is a hosted observability/eval *platform*, not a runtime — it
wraps whatever framework you use. Without cloud credentials it cannot be
benchmarked here, and its overhead is tracing-config-dependent, not
architectural. Capability comparison instead:

| | ernest built-in | LangSmith |
|---|---|---|
| Tracing | Every run, **captured by default** (spans, tool calls, exact model context) | Opt-in `@traceable`/env auto-tracing, rich UI |
| Retention | Local (your disk), in-memory today, SQLite sessions | Cloud SaaS, retention tiers |
| Evals | CLI (`ernest eval`), assertions + LLM judge + **baseline CI gate** + learn-from-failures + live replay | Datasets, annotation queues, experiment tracking, online monitors |
| Drift alerts | `ernest replay --webhook` | Built-in monitors/alerts |
| Privacy | Nothing leaves the machine | Data goes to the SaaS (self-host enterprise option) |

ernest's eval gate (deterministic assertions, judge, baselines, replay)
covers the CI end of what LangSmith covers; LangSmith's scale
dashboards/annotation workflows are ahead. ernest also *ingests* foreign
traces (`POST /api/traces`), so you can run LangSmith-traced apps and
still keep ernest's context audit.

## 8. What the numbers mean

- **Framework overhead**: ernest ~0.002% of a real turn; langchain ~0.2%;
  crewai ~13–15%. At real-model latencies only crewai's share is
  user-visible.
- **CrewAI's cost is tokens, not just latency**: 3.4× prompt overhead on
  every call is a permanent per-request tax at API prices.
- **Ops surface**: 21 MB static binary vs a 742 MB dependency tree is the
  deployment story — ernest ships as one artifact, cold-starts in 42 ms,
  and its console/UI come inside the same binary.
- **Where the others still win**: ecosystem (CrewAI/LangChain), provider
  breadth via litellm, LangGraph's expressive graph runtime, LangSmith's
  scale observability. Framework speed is not the reason to pick ernest —
  the reason is the operational contract (streaming-everything, enforced
  HITL, deterministic mock testing, eval gate) at near-zero overhead.

Fairness caveats: one machine, sequential runs, network variance in
section 4 (±100 ms swing run-to-run); mock benches measure the framework
only, never model quality; crewai kickoff does more scaffolding by
design (roles/tasks/context objects) — that scaffolding is exactly what
its token bill buys.
