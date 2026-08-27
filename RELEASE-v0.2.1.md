# ernest v0.2.1 — the trust release

Builds on v0.2.0's reliability surface and closes it into a *contract*:
runs don't just finish — they end with **proof**.

## New

**Proof-carrying run receipts** — every terminal run carries machine-checked
guarantees derived from recorded execution facts (never prompts):
`budgetHeld · approvalsOk · sandboxed · contract · denyListOk · iterationsOk · contextFit`,
bound by sha256. Blocked attempts are preserved with reasons
(`contract_allowlist`, `deny_list`, `rejected_by_human`). CLI prints the
receipt line; `--json`, evals and the server event stream carry it whole.

**`ernest verify`** — machine-checks a stored session's integrity:
tool-call pairing, results-vs-cached-execution (tamper detection),
policy-drift (guards silently loosened after the fact), terminal
coherence. Non-zero exit → CI-ready. Verified live: direct sqlite
mutation is caught and named.

**Agent contracts (`toolsOnly`)** — positive-form structural allowlist;
non-contracted tools keep visible schemas but provably cannot execute.

**Context budget (`maxContextTokens`)** — structural context
engineering: oldest turns trimmed in pairing-safe whole groups, system
prompt never dropped, fit attested in the receipt.

**Memory citation graph** — shared blackboard entries link the keys
they build on; dangling references are machine-detected and surfaced.

**SaaS hardening + durable audit** — API-key auth with per-tenant
session isolation (v0.2.0 addendum), now with `"receipts": <file>` for
an append-only proof trail, and `maxParallel`/`artifacts`/`verifier`/
`sharedContext`/`toolsOnly`/`maxContextTokens` all first-class in
`ernest.json` **and** the Python DSL.

## Install

```
go install github.com/nemo715/Ernest/cmd/ernest@v0.2.1
```

Python: `pip install ernest==0.2.1` (DSL parity included)

## Assets

windows/amd64, linux/amd64, darwin/arm64 — see release artifacts.
