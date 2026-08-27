# ernest User Guide

This guide follows the workflow a real user follows after installing ernest:
build → scaffold → configure → validate → run. Everything here uses the public
CLI (`ernest init`, `ernest new`, `ernest run`, `ernest playground`,
`ernest doctor`, `ernest eval`, `ernest replay`, `ernest mcp-serve`, `ernest mcp`)
and the declarative `ernest.json` format.

---

## 1. Install

Requirements: **Go 1.26+**.

```bash
git clone https://github.com/nemo715/Ernest.git
cd Ernest
go build -o ernest.exe ./cmd/ernest
```

Verify:

```bash
./ernest.exe version
```

## 2. Scaffold your first project

```bash
mkdir myapp && cd myapp
../Ernest/ernest.exe init
```

`ernest init` writes an `ernest.json` with one **mock** agent — no API key
needed. Try it immediately:

```bash
ernest.exe doctor
ernest.exe run -input "6*7?"
```

The mock provider answers instantly and deterministically, which makes it
perfect for tests, demos, and CI.

### Project templates

| Command | Creates |
|---|---|
| `ernest new agent [dir]` | Single agent: `ernest.json` + `main.go` + `go.mod` |
| `ernest new team [dir]` | Leader + members with delegation (`team.New` in Go) |
| `ernest new workflow [dir]` | Sequential workflow skeleton |
| `ernest new server [dir]` | HTTP server wiring (SSE + WS + static UI) |
| `ernest new knowledge [dir]` | RAG assistant: `docs/` + ingestion + retrieval chat |
| `ernest new quantum [dir]` | Multi-agent research pipeline with `orchestrate.py` |

> **Note**: every scaffold is its own Go module (`go.mod`) that requires
> `github.com/nemo715/Ernest` from the public module path, so it compiles
> **anywhere** — no need to be inside the ernest repo. First run needs one
> `go mod tidy` to fetch the module; the bundled mock providers need no API
> key.

## 3. Configure a real model

`ernest.json` root fields:

| Field | Meaning |
|---|---|
| `agents` | Required. One or more agent definitions |
| `teams` | Optional. Config-driven teams (leader + members + process) |
| `workflows` | Optional. Config-driven workflows (steps with agents/prompts/deps) |
| `mcpServers` | Optional. MCP servers exposed to agents as tools |
| `store` | Optional. `{"type": "memory"|"sqlite", "dsn": "path.db"}` |

Agent fields:

| Field | Meaning |
|---|---|
| `name` | Required, unique. Referenced by the CLI and API |
| `description` | Shown in `/api/agents`, playground, A2A cards |
| `provider` | `mock`, `openai`, `compatible`, `anthropic`, `gemini`, `groq`, `ollama` |
| `model` | Model id (not needed for `mock`) |
| `baseUrl` | For `compatible` / custom endpoints (e.g. `https://openrouter.ai/api/v1`) |
| `apiKeyEnv` | Env var holding the key. Defaults to the provider's usual var (e.g. `OPENAI_API_KEY`) when unset |
| `instructions` | System prompt |
| `temperature` | Sampling temperature |
| `maxTokens` | Max output tokens per model call |
| `maxIterations` | Tool-loop cap (default 8). Guards against runaway tool loops |
| `tools` | Built-in tool names to enable |
| `mcpServers` | Names from `mcpServers` to attach as tools |
| `memory` | `true` to persist sessions (requires `store`) |
| `semanticMemory` | `true` for the per-agent `remember` / `recall` tools |

### OpenRouter example

```json
{
  "agents": [
    {
      "name": "assistant",
      "description": "General assistant",
      "provider": "compatible",
      "model": "openai/gpt-4o-mini",
      "baseUrl": "https://openrouter.ai/api/v1",
      "apiKeyEnv": "OPENROUTER_API_KEY",
      "instructions": "You are a helpful assistant.",
      "tools": ["calculator", "http_fetch", "now"],
      "maxIterations": 8
    }
  ],
  "store": { "type": "sqlite", "dsn": "ernest.db" }
}
```

Keys are read from the process environment — ernest does **not** auto-load
`.env` files:

```powershell
# PowerShell
$env:OPENROUTER_API_KEY = "sk-or-v1-..."
```
```bash
# bash/zsh
export OPENROUTER_API_KEY="sk-or-v1-..."
```

Validate everything before running:

```bash
ernest.exe doctor
```

## 4. Run

```bash
# Single shot, default (first) agent
ernest.exe run -input "what time is it in UTC?"

# Pick an agent
ernest.exe run -agent researcher -input "summarize https://example.com"

# JSON output (one RunResult object)
ernest.exe run -agent assistant -input "hi" -json

# Resume a session (multi-turn memory)
ernest.exe run -session <session-id> -input "and now double that"

# Skip memory for stateless calls
ernest.exe run -no-memory -input "hi"
```

Run flags: `-config` (default `ernest.json`), `-agent`, `-input`, `-session`,
`-json`, `-no-memory`. With `teams`/`workflows` in the config you can also run
orchestration directly from the CLI:

```bash
ernest.exe run -team editorial -input "plan the release"
ernest.exe run -workflow pipeline -input "Go concurrency" --json
```

### The playground (web UI)

```bash
ernest.exe playground --config ernest.json --port 9090
# http://127.0.0.1:9090
```

- Streams token deltas live over **WebSocket** with SSE fallback
- Shows tool calls, approvals, delegation, metrics, and the full trace
- Interrupt/steer mid-run is supported
- `--demo` boots a self-contained mock demo with no config at all
- `--static <dir>` serves a prebuilt UI bundle

The web UI is a full **dev console**, not just a chat window: runs & traces
(with the exact context the model saw — assembled system prompt, retrieved
knowledge chunks, history window), sessions, the HITL approvals queue,
the failures feed and the audit log. See the sidebar in the app.

## 5. Teams & workflows (config-driven)

`ernest.json` can declare teams and workflows directly — no Go code needed.
A **team** runs its members under a leader (delegation) or in a fixed
sequence; a **workflow** is a dependency-ordered pipeline of steps, each
step an agent + prompt.

```json
{
  "agents": [
    { "name": "lead", "provider": "mock", "model": "mock-1", "instructions": "You coordinate the team." },
    { "name": "researcher", "provider": "mock", "model": "mock-1", "instructions": "You research topics." },
    { "name": "writer", "provider": "mock", "model": "mock-1", "instructions": "You write clearly." }
  ],
  "teams": [
    {
      "name": "editorial",
      "leader": "lead",
      "members": ["researcher", "writer"],
      "process": "sequential"
    }
  ],
  "workflows": [
    {
      "name": "pipeline",
      "steps": [
        { "name": "research", "agent": "researcher", "prompt": "Research {{input}}" },
        { "name": "write", "agent": "writer", "prompt": "Write from {{research}}", "dependsOn": ["research"] }
      ]
    }
  ]
}
```

Team fields: `name`, `leader`, `members` (agent names), `process`
(`hierarchical` default — the leader delegates via a built-in `delegate`
tool, or `sequential` — members run in declaration order, each output
feeding the next), plus optional `maxIterations`, `instructions` and
`memory` (crew-level shared memory, see below).

Hierarchical teams get the reliability surface:

- **`delegate_batch`** — the leader can hand several *independent*
  tasks to members in one call; they run concurrently
  (`"maxParallel": 4` caps fan-out) with per-member error isolation:
  one member failing never fails the batch.
- **Structured contracts** — every delegation accepts optional
  `objective`, `outputFormat`, `context` and `boundaries` fields,
  rendered into the member's prompt. Vague delegation (members
  duplicating work) is the dominant multi-agent failure mode; fill
  the contract and it stops.
- **`"artifacts": true`** — outputs above `artifactThreshold`
  (default 2000 bytes) persist as artifacts; the leader gets a
  preview plus a reference and an `artifact_read` tool instead of
  every full text flowing through its context window.
- **`"verifier"` + `"verifyMinScore"`** — an evaluator-optimizer
  loop: after synthesis the verifier agent scores the answer against
  its instructions-as-rubric (0..1); below threshold the team
  revises once per round and keeps the better score. Verification
  failures never fail the run — results carry `verification`
  metadata either way.
- **`"sharedContext": true`** — a provenance-carrying blackboard:
  leader and members get `shared_write`/`shared_read`/`shared_list`
  tools so siblings publish findings under stable keys instead of
  re-deriving them. Every read shows writer + version, so correlated
  evidence is never counted as independent votes.

Workflow step fields: `name`, `agent`, `prompt` (with `{{input}}` and
`{{stepName}}` placeholders), `dependsOn`, `condition` (conditional
routing, see below), `guard`, `retries`. Workflow fields: `maxRetries`,
`on` (event trigger) and `memory`. Steps without dependencies may
run concurrently.

### Conditional routing & event-driven workflows

A step can carry a declarative `condition`: when false, the step is
skipped at runtime — its output becomes `""` and the run streams
`step.end` with `{"skipped":true}` so downstream steps (and you) can
branch on it. Conditions compare against the workflow's step outputs:

```json
{ "name": "write", "agent": "writer", "prompt": "Write from {{research}}",
  "dependsOn": ["research"], "condition": "{{research}} contains \"go\"" }
```

Supported forms:

| Form | Meaning |
|---|---|
| `{{key}}` | True when the step output is non-empty |
| `{{key}} contains "lit"` | True when the output contains the literal |
| `{{key}} !contains "lit"` | Negated `contains` |
| `{{key}} == "lit"` / `{{key}} != "lit"` | Exact equality / inequality |

Invalid conditions fail `ernest doctor` (and the Python DSL) at authoring
time, not at run time.

A whole workflow can be **event-driven**: on the playground server,
`"on": "<name>"` starts the workflow automatically whenever a run of the
named agent, team or workflow completes — its output becomes the
workflow input. Self-triggers are ignored (config and runtime).

```json
{ "name": "digest", "on": "editorial", "steps": [
    { "name": "summarize", "agent": "writer", "prompt": "Summarize {{input}}" } ] }
```

### Quality gates & retry (self-healing steps)

A step can carry an LLM-judged quality gate and a retry budget — the
workflow self-corrects instead of shipping bad output:

```json
{
  "name": "pipeline",
  "maxRetries": 2,
  "steps": [
    {
      "name": "research",
      "agent": "researcher",
      "prompt": "Research {{input}}",
      "retries": 1,
      "guard": {
        "rubric": "Must cite at least one source and stay on-topic.",
        "minScore": 0.7
      }
    }
  ]
}
```

`guard` scores the step output against the rubric with a second model
call (the step's agent provider; default `minScore` 0.7) and fails the
step below the threshold. Provider and timeout errors are retried
(`retries` per step, `maxRetries` workflow-wide) before the workflow
aborts. Guard verdicts and retry attempts appear in the per-step run
trace, so a workflow never silently ships sub-threshold output. Mock
providers cannot judge — guarded steps need a real (or scripted) model.

Run them from the CLI or the server:

```bash
ernest.exe run -team editorial -input "plan the release" --json
ernest.exe run -workflow pipeline -input "Go concurrency" --json

# server: GET /api/teams, GET /api/workflows
#         POST /api/teams/{name}/run, POST /api/workflows/{name}/run  (SSE)
```

Team runs stream `delegate.start`/`delegate.end` events per member;
workflow runs stream `step.start`/`step.end` events. Team run metadata
carries `team`, `process` and the member list; workflow metadata carries
the workflow name and step count, and the result state maps step names
to their outputs.

> **Go API**: the same orchestration is available programmatically in
> `github.com/nemo715/Ernest/team` and `github.com/nemo715/Ernest/workflow`;
> the `ernest new team` / `ernest new workflow` templates scaffold that
> wiring as a standalone Go module.

> **Python**: define teams/workflows as plain Python with the DSL — see
> [docs/PYTHON.md](PYTHON.md) (`python -m ernest run crew.py`).

## 6. Tools

Built-in tools are enabled per agent via `"tools"`:

| Name | What it does | Default policy |
|---|---|---|
| `calculator` | Safe arithmetic expression evaluator | Runs freely |
| `http_fetch` | GET a URL and return the text | Runs freely |
| `now` | Current UTC time | Runs freely |
| `web_search` | DuckDuckGo HTML search (no API key) | Runs freely |
| `file_read`, `file_list` | Read / list files inside the agent's `toolSandbox` | Runs freely (sandbox only) |
| `file_write` | Write / append a file inside the agent's `toolSandbox` | Requires approval (opt out via `toolPolicy.autoApprove`) |
| `shell_exec` | Run a shell command inside the agent's `toolSandbox` | Disabled by default (`toolPolicy.enableShell`); **always** requires approval, never auto-approvable, audit-logged |
| `browser_navigate`, `browser_read`, `browser_click`, `browser_type`, `browser_screenshot` | Drive a shared headless Edge/Chrome window (CDP, lazy launch) | Requires approval by default (opt out via `toolPolicy.autoApprove`) |
| `browser` | Legacy single-tool browser (action enum) | Runs freely |
| `a2a_call` | Call another agent (used by teams) | — |
| `remember`, `recall` | Vector-backed semantic memory per agent | Enabled via `"semanticMemory": true` |
| `delegate` | Hand a task to a team member | Auto-injected into team leaders |

```json
"tools": ["calculator", "http_fetch", "now", "file_read", "file_write", "web_search"]
```

### Sandbox + policy

File and shell tools only touch the agent's `toolSandbox` directory
(relative paths resolve inside it; absolute paths and `..` escapes are
rejected). Tune approvals per agent with `toolPolicy`:

```json
{
  "name": "worker",
  "tools": ["file_read", "file_write", "file_list", "web_search", "shell_exec"],
  "toolSandbox": "sandbox",
  "toolPolicy": {
    "enableShell": true,
    "autoApprove": ["file_write"],
    "requireApproval": ["web_search"]
  }
}
```

`enableShell` gates `shell_exec` (off by default); `autoApprove` exempts
tools from the default approval set (but can never include `shell_exec`);
`requireApproval` adds extra approval-gated tools. `ernest doctor` warns
when `shell_exec` is enabled. Everything else — databases, SaaS APIs,
anything — attaches via **MCP servers** (next section).

### Semantic memory

Set `"semanticMemory": true` on an agent to add the `remember` / `recall`
tools backed by a per-agent vector collection (in-memory by default,
Qdrant when `store.type` is qdrant). The agent decides what to store
and when to recall; retrieval is by semantic similarity.

```json
{ "name": "assistant", "semanticMemory": true, "...": "..." }
```

### MCP servers

Attach any MCP server's tools to an agent — or pick one from the
curated catalog and wire it up in one command:

```bash
ernest mcp list                                   # the catalog
ernest mcp add filesystem --attach assistant --arg C:\data
ernest mcp add github --attach-all                # every agent
```

`ernest mcp add` merges only the `mcpServers` array (idempotent —
re-adding replaces the same server in place) and leaves everything else
in `ernest.json` untouched. Attach with `--attach a,b` / `--attach-all`,
append extra arguments with repeatable `--arg`, or override the endpoint
with `--url` / `--command`. For servers that need tokens (github, slack,
brave-search, exa) the command reminds you which env vars to set.

The catalog covers the most popular servers out of the box:

| Name | What it does |
|---|---|
| `filesystem` | Read/write files in an allowed directory |
| `fetch` | Fetch web pages as markdown |
| `memory` | Knowledge-graph memory across sessions |
| `time` | Time and timezone conversions |
| `git` | Git operations on a local repository |
| `sqlite` / `postgres` | Query local databases |
| `puppeteer` | Headless Chrome: browse, click, screenshot |
| `sequential-thinking` | Structured multi-step reasoning |
| `github` | Repos, issues and PRs |
| `slack` | Channels, messages and users |
| `brave-search` / `exa` | Web search |
| `context7` | Up-to-date library docs (HTTP) |
| `everything` | Reference server for testing |

Declared manually, the same servers look like this:

```json
{
  "agents": [
    { "name": "assistant", "...": "...", "mcpServers": ["filesystem"] }
  ],
  "mcpServers": [
    {
      "name": "filesystem",
      "transport": "stdio",
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"]
    },
    {
      "name": "weather",
      "transport": "http",
      "url": "http://localhost:8000/mcp"
    }
  ]
}
```

### Custom tools (Go)

Register your own tools with the public Go API — typed args, JSON
schema generated from the struct, and human approval from inside the
tool:

```go
type stockArgs struct {
	Symbol string `json:"symbol"`
}

tool := core.MustTool[stockArgs]("stock_price",
	"Current price for a stock symbol.",
	func(ctx context.Context, tc *core.ToolContext, args stockArgs) (any, error) {
		// Pause the run until a human approves or rejects.
		if err := tc.RequestApproval("buy", "Order 10 shares of "+args.Symbol, nil); err != nil {
			return nil, err
		}
		return fetchPrice(args.Symbol)
	})

agent := agent.New("trader", provider)
agent.Tools = append(agent.Tools, tool)
```

Every tool — built-in, custom, or MCP — shares the same lifecycle:
the model emits `tool.call`, the tool runs (or pauses on approval),
and the result streams back as `tool.result`.

### Memory & knowledge

Four layers:

1. **Session memory** — multi-turn continuity. `"memory": true` (requires
   `store`) persists sessions; resume any session by id, or skip memory
   for stateless calls:

   ```bash
   ernest.exe run -session <session-id> -input "and now double that"
   ernest.exe run -no-memory -input "hi"
   ```

2. **Semantic memory** — the `remember` / `recall` tools (above).

3. **Knowledge (RAG)** — ground answers in your own files. Chunks are
   embedded at startup and the most relevant are injected into every run
   (audited via `contextContains`):

   ```json
   {
     "name": "assistant",
     "knowledge": { "sources": ["docs/"], "topK": 4 },
     "embeddings": {
       "provider": "compatible",
       "model": "openai/text-embedding-3-small",
       "baseUrl": "https://openrouter.ai/api/v1",
       "apiKeyEnv": "OPENROUTER_API_KEY"
     }
   }
   ```

   `sources` are files or directories (`*.md` / `*.txt`, recursive);
   relative paths resolve against the config file's directory. `topK`
   clamps 1..20 (default 4). `embeddings` is required for non-mock
   providers (mock agents get a deterministic local embedder). The exact
   assembled prompt — instructions plus retrieved chunks — is visible
   per run in the console (Context tab) and via `GET /api/runs/{id}/trace`.

4. **Crew-level shared memory** — one `remember` / `recall` store shared
   by every member of a team or workflow. Set `"memory": true` on the
   team (or workflow): every participant gets the same tools bound to
   one collection (`ernest_team_<name>` / `ernest_workflow_<name>`), so
   what one member learns, the next run of the crew recalls:

   ```json
   {
     "teams": [
       { "name": "editorial", "leader": "lead", "members": ["researcher", "writer"],
         "memory": true }
     ],
     "embeddings": {
       "provider": "compatible",
       "model": "openai/text-embedding-3-small",
       "baseUrl": "https://openrouter.ai/api/v1",
       "apiKeyEnv": "OPENROUTER_API_KEY"
     }
   }
   ```

   Requirements: participants must not already set agent-level
   `semanticMemory` (a crew has one shared store, `ernest doctor`
   rejects the conflict), and non-mock participants need the
   `embeddings` block (mock crews embed deterministically without it).

## 7. Human-in-the-loop approvals

Two kinds of tool call blocking:

1. **Always require approval** — the agent's tool list marks tools that pause
   every run (`RequireApprovalTools` in Go).
2. **Per-run** — approve or deny from the playground UI, the REST API, or the
   Python SDK.

```python
for event in client.stream_approve("assistant", "send the email?"):
    print(event.type, event.approval.id, event.approval.tool_call.name)

client.approve("assistant", approval_id, approved=True, note="looks fine")
```

Denied tools never execute — the agent sees the denial and must adapt.

Every `approval.requested` event carries a **`risk` tier** derived from
the tool name (`critical`: shell/send/delete · `high`: writes ·
`medium`: browser/network · `low`): the approvals page sorts by blast
radius first, age second, so under load you review what can hurt
before what merely waits.

## 8. Guardrails

Most guardrails are now `ernest.json` fields per agent:

```json
{
  "name": "assistant",
  "provider": "openai", "model": "gpt-4o-mini",
  "maxCostCents": 0.5,
  "redact": ["\\b\\d{3}-\\d{2}-\\d{4}\\b"],
  "sessionHistory": true
}
```

- `maxCostCents` — hard cap on estimated spend per run; the run stops
  with a budget-exceeded message when reached.
- `redact` — regex patterns replaced in user input before it enters
  history or the model (patterns are compile-checked at load).
- `sessionHistory` — injects a `session_history` tool so the model can
  read its own conversation log positionally: earlier requirements and
  tool results stay recoverable instead of lost to the context window.

The full programmatic surface (deny lists, approval policies, token
budgets, replacement strings) remains on `agent.Agent`:

```go
a := agent.New("assistant", provider)
a.MaxTotalTokens = 20_000      // hard cap on tokens per run
a.MaxCostCents = 0.5           // hard cap on estimated spend
a.DenyTools = []string{"browser"}            // never allowed
a.RequireApprovalTools = []string{"http_fetch"} // always HITL
a.RedactPatterns = []string{`\b\d{3}-\d{2}-\d{4}\b`} // redacted in input
a.RedactReplacement = "[SSN]"
```

## 9. Evals

`ernest eval` is a regression harness: declarative scenarios check an
agent's behaviour, and a saved baseline turns quality drift into a
non-zero CI exit. Two layers per scenario:

- **Deterministic assertions** (free, run anywhere, mock in CI): status,
  output substrings, tool calls and their arguments.
- **LLM-as-judge** (scores quality on 0..1 against a rubric): a second
  model call grades the output. Uses the agent's provider — mock keeps
  it deterministic, real models judge real answers. `judge.model`
  overrides the judging model.

Scenario files are JSON — a `{"scenarios": [...]}` document, or a single
scenario; point at a file or a directory:

```json
{
  "scenarios": [
    {
      "name": "math-exact",
      "input": "What is 17 * 23? Use the calculator tool.",
      "expect": {
        "status": "completed",
        "toolCalls": [
          { "name": "calculator", "argsContains": { "expression": "17*23" } }
        ],
        "outputContains": ["391"]
      }
    },
    {
      "name": "quality-explains-math",
      "input": "Explain in 2-3 sentences why 17 * 23 = 391.",
      "expect": { "status": "completed" },
      "judge": {
        "rubric": "Must state 391, show 17*23, and explain the multiplication clearly.",
        "minScore": 0.7
      }
    }
  ]
}
```

Expectations: `status` (`completed` | `awaiting_approval` | `failed`),
`outputContains`, `noToolCalls`, `toolCalls` (with `argsContains` —
string arguments are compared whitespace-insensitively, so real-model
formatting like `"17 * 23"` still matches `"17*23"`). Judge requires
`rubric`; `minScore` defaults to 0.7. Tool-argument matches and judge
scores are reported per scenario, together with tokens and estimated
cost, so evals double as a cost ledger.

Failed scenarios carry MAST-aligned **tags** (`system-design`,
`inter-agent-misalignment`, `task-verification`, `tool-failure`,
`context-gap`) — the failures feed and `--learn` act on classes of
breakage, not raw strings.

### Elo vs baseline (`--elo`)

Regression gates tell you *that* quality moved; the Elo report tells
you *which side is better*. Run evals with a baseline plus `--elo`:

```
ernest eval --baseline eval-baseline.json --elo
```

Each scenario becomes a head-to-head: an LLM judge reads the task and
both outputs and picks a winner. Wins/losses update a standard Elo
rating (start 1000, K=32) against the baseline as a fixed opponent —
the number reads directly as "are we better than the last accepted
version?" Judge errors are counted and skipped, never fatal. In
`--json` mode the full tournament (per-pair winners and reasons)
lands in the `elo` field.

### Context assertions (what the model actually saw)

Every run records the context that was assembled for it: the system
prompt (instructions + retrieved knowledge chunks) and how much history
was sent. `contextContains` asserts on that — it catches the failure
mode where instructions or knowledge silently stop reaching the model:

```json
{
  "name": "instructions-reach-the-model",
  "input": "What are the refund rules?",
  "expect": {
    "status": "completed",
    "contextContains": ["You are a helpful assistant.", "refund policy"]
  }
}
```

Each entry must appear in the assembled system prompt; a run that
captured no context, or a prompt missing a required substring, fails
with the reason. You can see the exact assembled prompt per run in the
console (Runs & traces → a run → Context tab) and via
`GET /api/runs/{id}/trace` (`context` field).

```bash
# run scenarios (exits non-zero on any failure)
ernest eval --config ernest.json --agent assistant --scenarios eval-cases

# record the current results as a baseline (per config/provider!)
ernest eval --config ernest.json --scenarios eval-cases --update-baseline

# CI gate: diff against the baseline, exit non-zero on regressions
ernest eval --config ernest.json --scenarios eval-cases --baseline eval-baseline.json
```

Regression rules: a scenario that passed in the baseline and fails now
is a regression (exit non-zero); so is a scenario that vanished from the
suite. Judge-score moves of >= 0.25 are reported as quality deltas even
when the scenario still passes. `--json` prints the full summary (agent,
model, per-scenario tokens/cost/judge, regressions) for dashboards.

Keep separate baseline files per provider: a mock-mode baseline cannot
be compared against real-model runs (the scenarios differ). The mock
provider makes `ernest eval` fully deterministic in CI — same provider
family as the agent, so judge scenarios script cleanly.

### Tool-result shape checks (the "silent 200 OK" catcher)

A tool that returns an empty array or an empty string looks like a 200
OK to monitoring — the next node just types around the void. Shape
checks make those deterministic eval assertions, not vibes:

```json
{
  "name": "search-returns-results",
  "input": "Find recent pricing pages.",
  "expect": {
    "status": "completed",
    "toolResults": [
      { "name": "search", "shape": { "minItems": 1 } },
      { "name": "fetch", "shape": { "requiredFields": ["title"], "fieldTypes": { "title": "string" } } },
      { "name": "db_query", "errorContains": "sql" }
    ]
  }
}
```

`shape` supports `requiredFields`, `fieldTypes` (`string | number |
int | bool | array | object`), `minItems` (arrays) and `minLength`
(strings). `errorContains` asserts the tool **failed** with a matching
error — the expected-failure flip side. Both apply to the tool result
content (double-encoded JSON is unwrapped automatically). No matching
tool result for a named expectation is itself a failure.

### Self-updating suite: learn scenarios from production failures

Your golden dataset should grow from real user behaviour, not manual
curation. Point the server at a failures feed and every failed run is
appended automatically — no SDK changes, no manual step:

```json
{ "agent": "assistant", "failures": "failures.jsonl" }
```

What gets captured per failed run: the input, output, status, error and
the tool calls/results leading up to the failure. (`ernest run
--failures-out file.jsonl` appends the same records from the CLI.) Then:

```bash
# turn failures into scenarios, merged into scenarios/generated.json
ernest eval --config ernest.json --learn failures.jsonl

# …and optionally generate an LLM judge rubric per scenario (costs tokens)
ernest eval --config ernest.json --learn failures.jsonl --learn-judge
```

Learning is deterministic and idempotent: each failure is fingerprinted
(input + failing tool), deduped against the current suite and against
already-learned records, capped at `--learn-max` (default 50) per run,
and merged into `generated.json` next to your hand-written scenarios —
so re-running `--learn` never duplicates. The generated scenarios use
only deterministic assertions (status, `errorContains`, shape `minItems`
/ `minLength`), so the suite stays runnable in CI on the mock provider.
The same run then evaluates the grown suite, and the merged file counts
as a regression suite for the baseline gate.

### The self-healing loop

Put it together and ernest heals itself across deploys: workflow guards
reject sub-threshold output at runtime, failed runs land in the failures
feed, `--learn` converts them into regression scenarios, the `--baseline`
gate blocks regressions in CI, and `ernest replay` re-checks the same
suite against production:

```text
runtime guards ──> failures feed ──> ernest eval --learn ──> regression gate
      ^                                                           |
      └──────────── ernest replay (nightly, against live server) ─┘
```

Each link is deterministic (fingerprinted, deduped) so the loop is safe
to run unattended in CI.

### Nightly replay against live production

Evals don't have to wait for a deploy. `ernest replay` runs the same
suite (same assertions, same baseline engine) against a **live** ernest
server over HTTP, so golden datasets act as monitoring assets against
runtime drift:

```bash
# replay the suite against the deployed agent
ernest replay --endpoint http://prod.internal:9090 --agent assistant --scenarios eval-cases

# diff against the saved baseline and alert on drift
ernest replay --endpoint http://prod.internal:9090 --baseline eval-baseline.json

# post the drift report to a webhook (Slack/ops) when the replay finishes
ernest replay --endpoint http://prod.internal:9090 --baseline eval-baseline.json --webhook https://hooks.example.com/report

# machine-readable report for dashboards
ernest replay --endpoint http://prod.internal:9090 --json
```

Exit codes mirror `ernest eval`: non-zero on failed scenarios or
baseline regressions, so the same command works as a nightly cron job
and as a deploy-time gate. The report adds the endpoint, per-scenario
status, and a drift section vs the baseline (new failures, new
regressions, judge-score moves). Judge scoring runs through the **local**
config's provider, so the suite evaluates the deployed agent in your own
model family without calling the server's model twice. `--update-baseline`
records the live run as the new baseline. Each scenario runs
`skipMemory: true` with a per-scenario timeout (default 120s,
`--timeout`).

## 10. Python: authoring + SDK

ernest is Python-first too. Write crews, teams and workflows in plain
Python (DSL), compile them to `ernest.json`, and run them through the
same Go engine. `pip install ernest` is **self-contained**: the first
`python -m ernest run` downloads the engine binary for your platform
into `~/.ernest/bin` (override with `ERNEST_BIN`, opt out with
`ERNEST_NO_DOWNLOAD=1`) — no Go toolchain needed.

```python
# crew.py
from ernest import Agent, Task, Crew

researcher = Agent("researcher", provider="mock", instructions="You research topics.")
writer = Agent("writer", provider="mock", instructions="You write clearly.")
research = Task(researcher, "Research {{input}}", name="research")
write = Task(writer, "Write from {{research}}", name="write", depends_on=["research"])
crew = Crew(name="py-crew", tasks=[research, write])
```

```bash
pip install ./python
python -m ernest run crew.py --input "quantum chips" --json
python -m ernest doctor crew.py
```

Full authoring reference (DSL shapes, teams, workflows, validation,
`ERNEST_BIN` discovery): [docs/PYTHON.md](PYTHON.md).

### SDK clients

```bash
pip install ./python
```

Sync and async clients mirror the HTTP API:

```python
from ernest import ErnestClient, AsyncErnestClient

# sync
client = ErnestClient("http://127.0.0.1:9090")
for ev in client.stream_chat("assistant", "hello"):
    print(ev.type, ev.delta)

# async
async def main():
    ac = AsyncErnestClient("http://127.0.0.1:9090")
    agents = await ac.list_agents()
    sessions = await ac.list_sessions("assistant")
    trace = await ac.get_run_trace(run_id)
```

### Push traces from any framework

ernest isn't the only agent runtime in your stack. `POST /api/traces`
accepts traces from any framework — LangChain, CrewAI, your own
harness — and stores them in the same store as native runs, so
`GET /api/traces/{id}` (and the legacy `/api/runs/{id}/trace`) returns
them identically (spans carry `"source": "ingested"`). A stdlib-only
snippet (no SDK required):

```python
import json
import urllib.request

trace = {
    "traceId": "tr-abc123",
    "name": "langchain-agent",
    "agent": "support",
    "status": "failed",
    "startedAt": "2026-08-02T00:00:00Z",
    "durationMs": 3420,
    "spans": [
        {"id": "sp-1", "runId": "tr-abc123", "name": "llm", "kind": "llm",
         "status": "ok", "startedAt": "2026-08-02T00:00:00Z", "durationMs": 2100},
        {"id": "sp-2", "runId": "tr-abc123", "name": "tool:search", "kind": "tool",
         "status": "error", "input": "{\"q\": \"pricing\"}",
         "output": "{\"error\": \"empty result\"}",
         "startedAt": "2026-08-02T00:00:00Z", "durationMs": 400},
    ],
    "metrics": {"iterations": 3, "tokens": 842, "costCents": 0.9},
}
req = urllib.request.Request(
    "http://127.0.0.1:9090/api/traces",
    data=json.dumps(trace).encode(),
    headers={"Content-Type": "application/json"},
)
with urllib.request.urlopen(req) as resp:
    assert resp.status == 202
```

Ingestion is capped at 4 MB and 2000 spans per trace (HTTP 202 on
accept, 400 on a malformed payload).

## 11. Expose agents to other tools

```bash
ernest.exe mcp-serve --config ernest.json
# stdio transport — Claude Desktop, Cursor, any MCP client

ernest.exe mcp-serve --config ernest.json --http :8123
# streamable HTTP transport (2025-06-18) — curl, remote clients
```

Serves every configured agent as a **tool** over MCP. `--name` sets the
server name. The server advertises tools, resources and prompts:
`resources/list` is honestly empty (no static resources), and
`prompts/list` exposes a `chat` template (input required, optional
agent override) that expands to a user message — handy for MCP hosts
that surface prompts to users. Clients can read the same surface: the
Go API (and the Python SDK's HTTP client) can list tools, call them,
list resources, read resources, list prompts and fetch a prompt.

## 12. Production checklist

- [ ] `ernest doctor` passes on the target machine
- [ ] API key only in the process environment, never in `ernest.json`
- [ ] `store: sqlite` enabled if you want sessions to survive restarts
- [ ] Token/cost caps and deny-lists set in Go for untrusted tool surfaces
- [ ] Approval flow wired for anything destructive (`http_fetch` to internal
      services, file writes, email)
- [ ] Audit log reviewed (`GET /api/audit`), traces exported
      (`GET /api/runs/{id}/trace`)
- [ ] `ernest eval` scenarios in CI for every agent prompt change

### Auth & multi-tenancy (SaaS mode)

Declare an `auth` block and every route except `/healthz` requires an
API key; sessions isolate per tenant:

```json
"auth": {
  "required": true,
  "apiKeys": [
    { "key": "env:ERNEST_KEY_ACME", "user": "acme", "name": "Acme Corp" },
    { "key": "sk-local-dev",        "user": "local" }
  ]
}
```

- Keys support `"env:VAR"` indirection, resolved at load; an unset var
  fails the build loudly — secrets never live in ernest.json.
- Present the key via `Authorization: Bearer …`, `X-API-Key`, or
  `?api_key=` (WebSocket path).
- The authenticated tenant **overrides any client-supplied userId**, is
  stamped on runs/sessions, and can only see its own sessions;
  cross-tenant reads return 404.
- The web console prompts once for the key on first 401 and remembers
  it (localStorage).
- No `auth` block = fully open server; local dev unchanged.

**Durable proof trail** — `"receipts": "receipts.jsonl"` (top level)
appends every terminal run's guarantee receipt to an append-only JSONL
file: sha256-stamped, tamper-evident, auditable months later alongside
`ernest verify --session …`.

## 13. Guarantees: run receipts, verification & contracts

### `ernest verify` — machine-checked session integrity

The durable session is a protocol log; `verify` proves it is coherent —
no model call, pure facts:

```
ernest verify --config ernest.json --agent mathy --session sess-1

session sess-1 (4 messages, 1 tool calls, 1 results, 0 blocked)
  ✓ toolResultsPaired
  ✓ cacheConsistent
  ✓ policyConsistent
  ✓ noSilentLeftovers
PASS: session integrity pass
```

| Check | Attests |
|---|---|
| `toolResultsPaired` | every assistant tool call has its result message (or sits deliberately in pending approvals) |
| `cacheConsistent` | every executed result equals the cached execution — **tampering with stored results breaks this** |
| `policyConsistent` | everything that executed satisfies the agent's *current* policy — silent guard-loosening is flagged |
| `noSilentLeftovers` | completed sessions carry no unresolved pending calls |

Non-zero exit on any violation → CI-ready. Verified live: edit a cached
result directly in sqlite, and verify names the exact call id and tool
that no longer matches.

### Context budget (`maxContextTokens`)

Bounds the assembled request structurally — oldest turns are trimmed in
whole groups (an assistant-with-calls message never leaves without its
results; the system prompt is never dropped) until the ~4-chars/token
estimate fits. The receipt attests the fit (`contextFit`) and counts
what was trimmed (`contextTrimmed`).

```json
{ "name": "long-runner", "maxContextTokens": 24000 }
```

```json
"receipts": { "contextFit": true, "contextTrimmed": 6 }
```

### Time travel: compare model candidates (`ernest models`)

Every agent is one deprecation away from a model swap. `models` re-runs
your scenario suite against several candidates on the same provider —
N runs each, medians only (single-run diffs lie) — and adds the column
no leaderboard has: **guarantee preservation**, straight from receipts.

```
ernest models --config ernest.json --scenarios scenarios \
  --models "openai/gpt-4o-mini,meta-llama/llama-3.1-70b-instruct" --runs 3

time travel — 11 scenario(s) × 3 run(s) per model
openai/gpt-4o-mini                  pass 100%  judge 0.95  ~1340tok  2140ms  guarantees ✓
meta-llama/llama-3.1-70b-instruct   pass  91%  judge 0.81  ~1490tok  3810ms  guarantees ✓
   ✗ gaia-l2-web-plus-compute       2/3
```

Read it as: *"can I downgrade to cheaper and keep every receipt green?"*
The matrix also names the exact scenario(s) a candidate drops.

### The per-tool budget grid (`toolLimits`)

Least-privilege, quantified. One cell per spendy tool; a tool over its
per-run call budget is structurally blocked (receipt reason
`tool_limit`) and usage is attributed per tool in every receipt
(`toolUsage`):

```json
{ "name": "researcher",
  "tools": ["web_search", "calculator"],
  "toolLimits": { "web_search": { "maxCalls": 3 } } }
```

The grid composes with `toolsOnly` (what may run) — limits answer
*how much may run*.

### Receipt checks on every run

Every terminal run carries a **receipt**: machine-checkable guarantees
derived from what actually executed — never from prompts or self-reports.

```
The result of ( 17 x 23 ) is 391.
receipt 9200becdb069 [✓budget ✓approvals ✓sandbox ✓contract ✓iterations]
```

| Check | Attests |
|---|---|
| `budgetHeld` | token/cost caps were respected during the whole run |
| `approvalsOk` | every gated tool ran only with a recorded human decision |
| `sandboxed` | file/shell access stayed inside the configured sandbox |
| `contract` | with `toolsOnly` set, nothing outside the list executed |
| `denyListOk` | denied tools never executed |
| `iterationsOk` | loop stayed within maxIterations |

Blocked attempts are recorded as facts (`blocked: true`,
`reason: contract_allowlist | deny_list | rejected_by_human | …`), so an
audit can see both enforcement *and* attempted policy violations.

The receipt is bound to a **sha256 over its canonical content**
(`receipt.hash`) — logs cannot be quietly edited: any change to checks,
calls, tokens or cost changes the hash. In `--json` mode the full
receipt (facts + checks + hash) rides on the result; in evals it lands
on every scenario `Result`.

### Contracts (`toolsOnly`)

Positive-form policy for high-assurance agents:

```json
{ "name": "calc-only",
  "tools": ["calculator", "http_fetch", "file_write"],
  "toolsOnly": ["calculator"] }
```

Schemas of non-contracted tools stay visible (the model can try), but
their execution is structurally blocked the same way deny-listed tools
are — and the attempt is written into the receipt. Combine with
`maxCostCents`, `redact` and approval policies for complete per-agent
guarantees:

```json
"toolPolicy": { "autoApprove": [] },
"toolsOnly": ["calculator"],
"maxCostCents": 0.5,
"redact": ["\\b\\d{3}-\\d{2}-\\d{4}\\b"]
```

## HTTP API reference

| Endpoint | Purpose |
|---|---|
| `GET /healthz` | Liveness |
| `GET /api/agents` | Agent list |
| `GET /api/teams`, `GET /api/workflows` | Orchestration registry |
| `POST /api/teams/{name}/run`, `POST /api/workflows/{name}/run` | Team / workflow runs (SSE) |
| `POST /api/chat` | Streaming chat (SSE) |
| `POST /api/approve` | Approve/deny a pending tool call |
| `GET /api/sessions`, `GET/DELETE /api/sessions/{id}` | Session store |
| `GET /api/runs` | Run summary list (newest first) |
| `GET /api/runs/{id}/trace` | Per-run trace (spans, metrics, context) |
| `POST /api/traces` | Ingest a trace from any framework (202) |
| `GET /api/failures?limit=N` | Failure feed (JSONL tail, max 200) |
| `GET /api/audit` | Audit log |
| `GET /ws/chat` | WebSocket chat |
| `GET /.well-known/agent.json` | A2A discovery document |
| `POST /a2a/{agent}`, `GET /a2a/{agent}/card` | A2A JSON-RPC & agent card |
