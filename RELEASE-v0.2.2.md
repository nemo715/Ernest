# ernest v0.2.2 — time travel & the tool grid

## New

**Time travel: `ernest models`** — run your scenario suite against
several model candidates on the same provider, N runs each (noise-safe
medians), and get the matrix no leaderboard gives you:

```
openai/gpt-4o-mini                 pass 100%  ~492tok  1805ms  guarantees ✓
meta-llama/llama-3.3-70b-instruct  pass 100%  ~1110tok 2363ms  guarantees ✓
```

Pass rates, judge medians, token/cost medians per scenario — plus the
column only receipts can provide: **guarantee preservation**. Read it
as "can I downgrade to cheaper and keep every receipt green?" before
you swap, not after.

**Per-tool budget grid (`toolLimits`)** — least-privilege, quantified:

```json
"toolLimits": { "web_search": { "maxCalls": 3 } }
```

A tool over its per-run budget is structurally blocked (receipt reason
`tool_limit`); every receipt now attributes `toolUsage` per tool.
Composes with `toolsOnly` (what may run) — the grid answers how much.

**Console receipts** — the Runs table gains a guaranteed/violation
badge and run detail gains a Receipt tab: live checks, violations,
per-tool usage, context-trim counts, the sha256.

## Also in this release

- Receipt passthrough in eval results and the receipts JSONL audit
  trail (`"receipts": <file>`)
- Python DSL parity: `tools_only`, `max_context_tokens` on `Agent`

## Install

```
go install github.com/nemo715/Ernest/cmd/ernest@v0.2.2
```

Python: `pip install ernest==0.2.2`
