# ernest v0.2.2 — full user-acceptance test (UAT)

*Dated 2026-08 · binary: `dist/ernest-windows-amd64.exe` 0.2.2 · real model: `openai/gpt-4o-mini` via OpenRouter · all commands executed as a fresh user, not via test harness*

## Results

| # | Journey | Verdict |
|---|---|---|
| 01 | CLI surface (`version`, `help`) | PASS — **finding: help omitted `verify`/`models` → fixed in same wave** |
| 02 | `ernest new agent` scaffold → files + next-steps hint | PASS |
| 03 | `ernest doctor` on scaffold | PASS (config/agent/store all OK) |
| 04 | Mock run `--json` → status + full receipt (7 checks) + hash | PASS |
| 05 | Real-model `calculator` + receipt line | PASS (399 ✓, all ✓) |
| 06 | `now` tool via real model | PASS |
| 07 | `http_fetch` example.com via real model | PASS ("Example Domain") |
| 08 | `web_search` via real model | FLAKY-ENV — DDG anti-bot intermittently challenges non-browser UAs; tool errors honestly, agent adapts, receipt truthful |
| 09 | `file_write`→`file_read` roundtrip + on-disk check | PASS |
| 10 | Contract (`toolsOnly`) live block → `contract_allowlist` fact, model adapts | PASS |
| 11 | `ernest verify --session` on real-model session | PASS (4/4 integrity checks) |
| 12 | `session_history` tool | PARTIAL — memory recovered via in-context history; mini-model skipped the explicit tool (tool itself unit-verified) |
| 13 | Sequential team (mock chain) | PASS |
| 14 | Workflow DAG conditional routing — skip path | PASS (`write:""`) |
| 15 | Workflow DAG conditional routing — run path | PASS |
| 16 | Hierarchical team real-model `delegate_batch` fan-out (calc + time in parallel) | PASS (batch used, both results, receipt) |
| 17 | **Server: auth gate** (401 no key / 200 with key / A2A card) | PASS |
| 18 | **Server HITL journey**: chat → `awaiting_approval` + id → `/api/approve` → completes | PASS |
| 19 | **Tenant isolation** (B reading A's session → 404; spoofed userId overridden) | PASS |
| 20 | receipts.jsonl durable trail (2 lines: awaiting + completed) | PASS |
| 21 | Runs list `guaranteed` badge | PASS **after fix** (see bug) |
| 22 | `ernest verify` on fresh CLI session | PASS |
| 23 | MCP: catalog `list`, **live registry `search`** | PASS (after flag-parsing fix) |
| 24 | Python DSL compile + `python -m ernest run --help` | PASS |
| 25 | Docs cross-check: all 12 GUIDE commands present in `--help` | PASS (after help fix) |

## Two real bugs found and fixed by this UAT

1. **`wrapAgent` dropped guarantee fields** (`ToolSandbox`, `SessionHistory`,
   `ToolsOnly`, `ToolLimits`, `MaxContextTokens`) — every server-routed agent
   silently lost its sandbox/contracts. Symptom: server HITL file-write ran
   without sandbox (`sandboxed:false` receipt, badge `violation`). Fixed +
   regression test (`wrapagent_test.go`); re-proven end-to-end: approval →
   file in sandbox → `guaranteed:true` → trail all-held.
2. **MCP stdio on Windows**: `exec.Command("npx",…)` can't spawn `.cmd`
   shims → all npx-based catalog servers failed (`spawn EPERM`). Fixed with
   LookPath-based `cmd /C` routing. Live-verified: claw booted with
   `CLAW_MCP=memory` and served 22 tools (14 ernest + 8 MCP).

## Bonus shipped with this sweep: claw upgrade

`examples/claw` now covers the full brief — internet (`http_fetch`,
`web_search`), files (`file_*` pack + custom read/write/list), terminal
(`shell_exec` + `run_shell`, approval-gated), browser, **MCP tools via
`CLAW_MCP="memory,filesystem,fetch"` (catalog name list)**, receipts
trail, replies through ernest. Live-verified: one real chat used
`http_fetch` **and** the memory server's `create_entities` with a
receipt attached. Public `mcp` package added so any Go project can
`mcp.Attach(ctx, entry, opts)` in 3 lines.

## Post-UAT state

- Full Go suite: zero FAIL (incl. 2 new regressions)
- Python: 169 passed
- Known flaky, documented: DDG anti-bot (T8-class); tool-limit user-path
  covered by unit test only
