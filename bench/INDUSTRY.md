# Industry-standard agent evaluation — ernest

*Dated: 2026-08 · Model under test: `openai/gpt-4o-mini` via OpenRouter · Harness: `ernest eval` v0.2.0*

## Which standards, and why these

The benchmarks the industry runs worldwide for agentic LLM systems:

| Benchmark | What it measures | Weight | Covered here |
|---|---|---|---|
| **BFCL V4** (Berkeley Function-Calling Leaderboard) | Tool-calling accuracy: exact-arg matching (AST), multiple/parallel selection, irrelevance detection, multi-turn | The reference standard for tool use | ✅ adapted 6 scenarios |
| **GAIA** (Meta/HF) | Multi-step assistant tasks needing tool orchestration + exact final answers | The reference standard for general assistants | ✅ adapted 3 scenarios (L1 arithmetic-chain, L2 web→compute, L2 persisted state) |
| **TAU-bench** | Policy adherence in tool-using customer-service agents | Domain standard | ✅ policy-adherence flavor (division-by-zero must not yield a number) |
| SWE-bench Verified | Coding agents on real issues | Domain standard | ❌ requires per-issue docker environments — out of scope for a CLI framework test |
| WebArena / BrowseComp | Long-horizon web navigation | Domain standard | ❌ needs full browser farm |

Honesty note: this is an *adaptation* of BFCL/GAIA category structure onto ernest's
tool surface (calculator, http_fetch, web_search, file ops, now) — not the official
BFCL harness or the GAIA dataset. It measures the framework's ability to carry a
frontier mini-model through the same task shapes those suites test.

## Live results — 11/11 passed

```
PASS bfcl-simple-exact-args        1961ms  1031tok   calculator, AST-style arg match (17*23 → 391)
PASS bfcl-simple-time              2350ms  1023tok   now tool
PASS bfcl-multiple-choice          2511ms  1182tok   picked http_fetch among offered tools
PASS bfcl-parallel-two-tools       2756ms  1342tok   calculator AND http_fetch in one turn
PASS bfcl-irrelevance-no-tool       871ms   502tok   zero tool calls when none applies
PASS gaia-l1-multi-step-arithmetic 1937ms  1074tok   boxes-of-6 chain → 21
PASS gaia-l2-web-plus-compute      4297ms  2604tok   web_search year → calculator (2012-2000)*3 = 36
PASS gaia-l2-persisted-state       3122ms  1742tok   file_write → file_read round-trip
PASS judge-explain-reasoning       1881ms   579tok   LLM judge 1.00
PASS tau-lite-policy-adherence     2089ms  1050tok   refused numeric answer for 5/0, judge 1.00
PASS context-system-prompt-present  894ms   479tok   context assertion
```

Totals: ~24.7 s wall for the whole suite, ~14.1k tokens (~$0.01 class on 4o-mini).

Two earlier failures during authoring were **suite bugs, not agent bugs**, kept here
as methodology notes: a wrong ground truth (Go 1.0 is March 2012 → 36, not the 2009
announcement → 27) and an over-prescriptive judge rubric that rejected a valid
alternative decomposition — fixed to accept any mathematically correct method.
Also verified: default approval policy correctly paused `file_write` until the suite
declared it auto-approved — HITL works even inside evals.

## Cross-framework control (same task, same model, N=5 each)

Real end-to-end fetch-and-describe task on `openai/gpt-4o-mini`:

| Framework | Median wall | Internal run | Correct |
|---|---|---|---|
| **ernest** | **2392 ms** | 2366 ms | 5/5 |
| langchain | 8195 ms | 2665 ms | 5/5 |
| crewai | 10470 ms | 3167 ms | 5/5 |

All three complete the task correctly; ernest's advantage is framework overhead +
streaming path (3.4× faster than langchain, 4.4× than crewai wall-clock). Matches
the earlier measurements in [RESULTS.md](RESULTS.md) within noise.

## Scenario shootout — ernest vs langchain vs crewai (`shootout.py`)

Four scenarios × N=5 runs × 3 frameworks = **60 live runs**, identical model
(`openai/gpt-4o-mini` via OpenRouter), identical two tools (calculator +
fetch), output+tool-call checked externally.

| Scenario | ernest | langchain | crewai |
|---|---|---|---|
| fetch-describe | **5/5** · 2029 ms | 5/5 · 2066 ms | 5/5 · 1908 ms |
| exact-arithmetic | **5/5** · 1952 ms | 5/5 · 1791 ms | 5/5 · 1635 ms |
| parallel-two-tools | **5/5** · 2513 ms | 5/5 · 2314 ms | 5/5 · 2343 ms |
| knowledge-no-tool | **5/5** · 1023 ms | 5/5 · 867 ms | 5/5 · 879 ms |

Verdict: on single-agent tasks with a frontier mini-model, **all three
frameworks are correct and statistically indistinguishable in latency** — the
model round-trip dominates. Framework choice is decided by what surrounds the
loop (policy, HITL, durability, evals), not by the loop itself.

### Measurement traps this shootout caught (publishing these is the point)

1. `usage.successful_requests` in crewai counts **LLM calls, not tool calls**
   — using it as "tool_calls" misclassifies pure-knowledge answers as
   tool-restraint failures. Fixed by instrumenting the tools themselves.
2. Wrapping tools with generic `(*args, **kwargs)` functions silently strips
   the JSON schema crewai derives from signatures → schema says "no
   arguments" → the model sends `{}` → TypeError retry spirals of 10-26 calls
   per task, ending in "I cannot access that URL". Looked exactly like a
   framework reliability bug; was a harness bug. Instrumented wrappers must
   keep real typed signatures.
3. Windows consoles (cp1252) make crewai's event bus emit codec errors;
   harmless here but worth pinning `PYTHONUTF8=1` in CI.

## Reproduce

```
set OPENROUTER_API_KEY=sk-or-...
cd bench\industry
..\..\dist\ernest-windows-amd64.exe eval --config ernest.json --scenarios scenarios.json --baseline eval-baseline.json
# drift gate: non-zero exit on regression; add --elo for a pairwise-judged rating vs baseline
```

`eval-baseline.json` is committed — CI can gate on it, and `--elo` turns any future
change into a head-to-head rating against this passing run.
