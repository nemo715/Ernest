# ernest v0.2.0

The multi-agent reliability release: what was orchestration plumbing is now a
self-correcting, crash-tolerant agent platform — one static binary, config-first.

## Highlights

**Teams that don't fail the same way twice**

- `delegate_batch` — hand several independent tasks to members in one call;
  they run concurrently (`maxParallel`, default 4) with per-member error
  isolation. One member failing never fails the batch.
- Structured delegation contracts — `objective`, `outputFormat`, `context`,
  `boundaries` on every delegation, rendered into member prompts. Targets the
  dominant multi-agent failure mode: vague delegation causing duplicate work.
- Evaluator-optimizer loop — set a `verifier` agent + `verifyMinScore`; every
  synthesis is LLM-scored against its rubric and revised when it falls short.
  Best score wins; verification failures never fail the run.
- Shared provenance blackboard — `sharedContext: true` gives all members
  `shared_write` / `shared_read` / `shared_list`. Every entry carries writer +
  version, so correlated evidence is never counted as independent votes.

**Context that survives the window**

- Artifacts — outputs above `artifactThreshold` persist; leaders receive a
  preview + reference plus an injected `artifact_read` tool.
- `session_history` tool (`sessionHistory: true`) — the model reads its own
  conversation log positionally instead of redoing work.

**Durability & safety**

- Crash-proof HITL — approvals live in the durable session.
  `Agent.WakeSession` recovers interrupted runs after process death;
  `Agent.ResolvePending` answers approvals by session id.
- Credential isolation — sandboxed shells receive an allowlisted environment;
  agent-generated commands can no longer reach API keys held by the process.
- Approval risk tiers — every `approval.requested` carries
  critical/high/medium/low so review queues triage by blast radius.

**Evals as an instrument panel**

- MAST-aligned failure tags on failed scenarios (system-design,
  inter-agent-misalignment, task-verification, tool-failure, context-gap).
- `ernest eval --baseline <file> --elo` — pairwise LLM-judged tournament vs
  your baseline, reported as a standard Elo rating.

**Also in this push**: MCP server catalog (`ernest mcp list/add`),
Postgres session store, guardrails in `ernest.json`
(`maxCostCents`, `redact`, `sessionHistory`), console redesign,
Python DSL parity for the full team reliability surface.

## Install

```
go install github.com/nemo715/Ernest/cmd/ernest@v0.2.0
```

Python SDK / DSL:

```
pip install ernest==0.2.0   # or: pip install -e python/
```

## Assets

Prebuilt binaries are attached for windows/amd64, linux/amd64 and darwin/arm64
(see dist artifacts). From source: `go build ./cmd/ernest`.

## Full changelog

See the commit history since v0.1.7 — one comprehensive reliability push:
`multi-agent reliability push: delegate_batch parallel fan-out + structured
delegation contracts, delegated-work artifacts, evaluator-optimizer verifier
loop, shared provenance blackboard, session_history tool, crash-proof
WakeSession/ResolvePending, Elo vs baseline (--elo), MAST failure tags,
approval risk tiers, shell env allowlist; console redesign + MCP catalog +
python DSL parity + docs`
