// Static quick-reference docs served by the console itself. The full
// guides live in the repository (docs/GUIDE.md, docs/PYTHON.md, ...);
// this page covers the surfaces you can try against the running server,
// with copy buttons on every snippet and plain-language notes.

import { Shell } from "@/components/Shell";
import { Badge, Card, Notice, PageHead } from "@/components/ui";
import { CodeBlock } from "@/components/CodeBlock";

const FIRST_SIXTY = `# 1. scaffold a project (mock agent — no API key needed)
ernest init myapp
cd myapp

# 2. check your environment + config
ernest doctor

# 3. run it once
ernest run -input "what is 6*7?" --json

# 4. boot this console (the UI you are reading right now)
ernest playground --port 9090

# 5. add a real model: edit ernest.json -> provider "compatible",
#    baseUrl https://openrouter.ai/api/v1, apiKeyEnv OPENROUTER_API_KEY
#    (or "openai" / "anthropic" / "gemini" / "groq" with your key)`;

const QUICKSTART = `ernest init [dir]       # writes ernest.json (mock agent, no key)
ernest doctor           # validate config + connectivity
ernest run -input "..." # one-shot run (add --json for machine output)
ernest run -team <name> -input "..."      # run a team from ernest.json
ernest run -workflow <name> -input "..."  # run a workflow DAG
ernest mcp list | add <name>              # curated MCP tool servers
ernest eval | replay   # scenario evals + drift replay
ernest playground       # this console`;

const CONFIG = `{
  "agents": [
    {
      "name": "assistant",
      "provider": "compatible",
      "model": "openai/gpt-4o-mini",
      "baseUrl": "https://openrouter.ai/api/v1",
      "apiKeyEnv": "OPENROUTER_API_KEY",
      "instructions": "You are a helpful assistant.",
      "tools": ["calculator", "web_search", "file_read"],
      "toolSandbox": "sandbox"
    }
  ],
  "teams": [
    { "name": "editorial", "process": "sequential",
      "leader": "lead", "members": ["researcher", "writer"] }
  ],
  "workflows": [
    { "name": "pipeline", "steps": [
      { "name": "research", "agent": "researcher", "prompt": "Research {{input}}" },
      { "name": "write", "agent": "writer", "prompt": "Write from {{research}}",
        "dependsOn": ["research"] }
    ]}
  ]
}`;

const TEAM_RUN = `ernest run -team editorial -input "plan the release"
ernest run -workflow pipeline -input "quantum chips" --json

# same surfaces over HTTP (SSE):
#   GET  /api/teams            GET  /api/workflows
#   POST /api/teams/{name}/run POST /api/workflows/{name}/run`;

const PYTHON = `# crew.py — author in Python, run on the Go engine
# pip install ernest is self-contained: the SDK auto-downloads the
# engine binary on first run (ERNEST_BIN overrides, ERNEST_NO_DOWNLOAD=1 opts out)
from ernest import Agent, Task, Crew

researcher = Agent("researcher", provider="mock",
                   instructions="You research topics.")
writer = Agent("writer", provider="mock",
               instructions="You write clearly.")

crew = Crew("py-crew", tasks=[
    Task(researcher, "Research {{input}}", name="research"),
    Task(writer, "Write from {{research}}", name="write",
         depends_on=["research"], condition='{{research}} != ""'),
], memory=True)   # crew-level shared memory (add embeddings for real models)

# python -m ernest doctor crew.py --json
# python -m ernest run crew.py --input "quantum chips" --json`;

const TOOLS: { tool: string; what: string; policy: string }[] = [
  { tool: "calculator / http_fetch / now", what: "Arithmetic, URL fetch, UTC time", policy: "runs freely" },
  { tool: "web_search", what: "DuckDuckGo HTML search (no API key)", policy: "runs freely" },
  { tool: "file_read / file_list", what: "Read / list inside the agent's toolSandbox", policy: "sandbox only" },
  { tool: "file_write", what: "Write / append inside the agent's toolSandbox", policy: "approval (autoApprove opt-out)" },
  { tool: "shell_exec", what: "Shell command inside the agent's toolSandbox", policy: "enableShell + always approval" },
  { tool: "browser_navigate / read / click / type / screenshot", what: "Drive a shared headless browser (CDP)", policy: "approval (autoApprove opt-out)" },
  { tool: "remember / recall", what: "Vector-backed semantic memory (per agent)", policy: "enable via semanticMemory: true" },
  { tool: "delegate / delegate_batch", what: "Hand tasks to members — batch runs them concurrently", policy: "auto-injected into hierarchical team leaders" },
  { tool: "artifact_read", what: "Fetch full content of a large delegated output", policy: "injected when the team sets artifacts: true" },
  { tool: "session_history", what: "Model reads its own conversation log positionally", policy: "enable via sessionHistory: true" },
  { tool: "shared_write / read / list", what: "Team blackboard with writer + version provenance", policy: "team sharedContext: true" },
];

const MCP_SNIPPET = `// ernest.json — attach MCP server tools to an agent (stdio or HTTP)
"mcpServers": [
  { "name": "filesystem", "transport": "stdio", "command": "npx",
    "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"] },
  { "name": "weather", "transport": "http", "url": "http://localhost:8000/mcp" }
],
"agents": [
  { "name": "assistant", "mcpServers": ["filesystem", "weather"],
    "semanticMemory": true, "tools": ["remember", "recall"] }
]

// curated catalog: one command adds a working server to ernest.json
//   ernest mcp list                          — the catalog
//   ernest mcp add filesystem --attach assistant --arg C:\\data
//   ernest mcp add github --attach-all       — idempotent, merges only
// ernest mcp-serve — expose your agents as MCP tools to other apps
// Go custom tools: core.MustTool[T]("name", "desc", fn) + tc.RequestApproval(...)`;

const MEMORY_SNIPPET = `// memory layers, each opt-in: per-agent session memory, per-agent
// semantic memory, and crew-level shared memory for teams/workflows
"store": { "type": "sqlite", "dsn": "ernest.db" },
"agents": [
  { "name": "assistant", "memory": true,              // multi-turn sessions
    "semanticMemory": true,                           // remember / recall tools
    "knowledge": { "sources": ["docs/"], "topK": 4 }, // RAG grounding
    "tools": ["remember", "recall"] }
],
"teams": [
  { "name": "editorial", "leader": "lead", "members": ["researcher"],
    "memory": true }   // one shared remember/recall for the whole crew
],
"embeddings": { "provider": "compatible", "model": "openai/text-embedding-3-small",
  "baseUrl": "https://openrouter.ai/api/v1", "apiKeyEnv": "OPENROUTER_API_KEY" }

// ernest run -session <id> -input "..."   ·   -no-memory = stateless call
// workflow-level: "workflows": [{ "memory": true, ... }]`;

const HEAL_SNIPPET = `// self-healing: LLM-judged quality gates + retry in workflows
"workflows": [{
  "name": "pipeline", "maxRetries": 2,
  "steps": [{
    "name": "research", "agent": "researcher", "prompt": "Research {{input}}",
    "retries": 1,
    "guard": { "rubric": "Must cite a source and stay on-topic.", "minScore": 0.7 }
  }]
}]

// team reliability surface (hierarchical teams)
"teams": [{
  "name": "crew", "leader": "lead",
  "members": ["researcher", "writer"],
  "maxParallel": 4,          // delegate_batch fan-out cap
  "artifacts": true,          // big member outputs -> refs + artifact_read
  "verifier": "judge",        // evaluator-optimizer loop
  "verifyMinScore": 0.7,      // revise when the rubric score falls short
  "sharedContext": true       // provenance blackboard for all members
}]

// agent guardrails
{ "name": "assistant", "maxCostCents": 0.5, "sessionHistory": true,
  "redact": ["\\\\b\\\\d{3}-\\\\d{2}-\\\\d{4}\\\\b"] }

// …plus the eval loop: failures feed -> ernest eval --learn ->
// generated regression scenarios -> --baseline gate (--elo rates it) ->
// ernest replay`;

const FLOW_SNIPPET = `// conditional routing: a step runs only when its guard is true.
// forms: {{key}} · {{key}} contains "lit" · !contains · == · !=
"workflows": [{
  "name": "pipeline",
  "steps": [
    { "name": "research", "agent": "researcher", "prompt": "Research {{input}}" },
    { "name": "write", "agent": "writer", "prompt": "Write from {{research}}",
      "dependsOn": ["research"], "condition": "{{research}} contains \\"go\\"" }
  ]
}]

// event-driven: on the playground, a workflow can start automatically
// whenever a named agent/team/workflow completes (self-triggers ignored)
"workflows": [
  { "name": "digest", "on": "editorial", "steps": [
    { "name": "summarize", "agent": "writer", "prompt": "Summarize {{input}}" } ] }
]

// skipped steps stream step.end {skipped:true} and their output is ""`;

const CONDITION_FORMS: { form: string; means: string }[] = [
  { form: '{{key}} != ""', means: "run only when the step output is non-empty" },
  { form: '{{key}} contains "go"', means: "run only when the output mentions the word" },
  { form: '{{key}} !contains "draft"', means: "run only when the output does NOT mention it" },
  { form: '{{key}} == "ready"', means: "run only on an exact match" },
];

const ENDPOINTS: { path: string; what: string }[] = [
  { path: "POST /api/chat", what: "Streaming chat over SSE (message.delta, tool.call, approval.requested, ...)" },
  { path: "GET /ws/chat", what: "Same event stream over WebSocket (interrupt/steer)" },
  { path: "POST /api/approvals/{id}", what: "Approve / deny a pending tool call" },
  { path: "GET /api/teams · /api/workflows", what: "Config-driven orchestration registry" },
  { path: "GET /api/runs · /api/runs/{id}/trace", what: "Runs, traces and the exact model context" },
  { path: "GET /api/audit · /api/failures", what: "Append-only audit log, failure feed" },
  { path: "GET /api/agents · /api/sessions", what: "Agent registry, session store" },
];

const PITFALLS: string[] = [
  'Run `ernest doctor` first when anything looks wrong — it checks config, API keys, MCP commands and the store in one pass.',
  "Windows shell tip: quote the whole input, e.g. `ernest run -input \"what is 6*7?\"` — the * inside quotes avoids glob expansion.",
  "semanticMemory (remember/recall) needs an `embeddings` block in ernest.json when the agent uses a real provider; the mock provider works without one.",
  "MCP stdio servers must be installed on PATH — `ernest doctor` flags missing commands before runtime.",
  "workflow steps reference each other via {{stepName}}; a step with `condition` that fails still publishes an empty output so downstream steps don't hang.",
  "Every side effect (tool call, approval, run outcome) lands in the append-only audit log — check /audit when debugging.",
];

export default function DocsPage() {
  return (
    <Shell>
      <PageHead
        title="Docs"
        desc="Quick reference with copy buttons on every snippet. Full guides: docs/GUIDE.md · docs/PYTHON.md · docs/ARCHITECTURE.md · docs/COMPARISON.md in the repository."
      />

      <div style={{ display: "grid", gap: 12 }}>
        <Card title="First 60 seconds" desc="The shortest path from zero to a running agent — no API key required for the mock provider.">
          <CodeBlock code={FIRST_SIXTY} label="quickstart walkthrough" />
          <Notice tone="info">
            <span>
              <b>Why it works with no key:</b> <span className="mono">ernest init</span> scaffolds an agent on the
              deterministic mock provider, so you can exercise the whole loop (run, sessions, traces, the console)
              offline. Swap <span className="mono">provider</span> in ernest.json when you have a key.
            </span>
          </Notice>
        </Card>

        <Card title="Quickstart commands" desc="One static binary — no Python runtime required.">
          <CodeBlock code={QUICKSTART} label="commands" />
        </Card>

        <Card title="ernest.json" desc="Agents, config-driven teams and workflow DAGs. Prompts use {{templates}} filled from step outputs or the run input.">
          <CodeBlock code={CONFIG} label="ernest.json" />
          <Notice>
            <span>
              <b>Field notes:</b> <span className="mono">provider</span> picks the model backend (mock, openai, anthropic,
              gemini, groq, ollama, compatible); <span className="mono">apiKeyEnv</span> names the environment variable the
              key is read from; <span className="mono">toolSandbox</span> is the directory file tools are confined to;
              team <span className="mono">process</span> is sequential or hierarchical; workflow steps run concurrently
              unless linked by <span className="mono">dependsOn</span>.
            </span>
          </Notice>
        </Card>

        <Card title="Teams & workflows" desc="Sequential teams stream delegate.start/end per member; workflows stream step.start/end and run independent steps concurrently.">
          <CodeBlock code={TEAM_RUN} label="team and workflow runs" />
        </Card>

        <Card title="Conditional & event-driven workflows" desc="Declarative step guards skip steps at runtime; workflows can trigger automatically when another run completes.">
          <CodeBlock code={FLOW_SNIPPET} label="conditions and events" />
          <div className="table-wrap" style={{ marginTop: 10 }}>
            <table className="data">
              <thead>
                <tr><th>Condition form</th><th>Meaning</th></tr>
              </thead>
              <tbody>
                {CONDITION_FORMS.map((c) => (
                  <tr key={c.form}>
                    <td className="mono">{c.form}</td>
                    <td>{c.means}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>

        <Card title="Built-in tools" desc="Attach per agent via tools: [...]; everything else via MCP (mcpServers). Sensitive tools are approval-gated by default.">
          <div className="table-wrap">
            <table className="data">
              <thead>
                <tr><th>Tool</th><th>What it does</th><th>Default policy</th></tr>
              </thead>
              <tbody>
                {TOOLS.map((t) => (
                  <tr key={t.tool}>
                    <td className="mono">{t.tool}</td>
                    <td>{t.what}</td>
                    <td>{t.policy}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Notice tone="info">
            <span>
              <b>Approvals:</b> tools marked “approval” pause the run and wait for a human approve/deny —
              watch the /approvals page, or stream the <span className="mono">approval.requested</span> event.
              <span className="mono">autoApprove</span> opts specific tools out per agent.
            </span>
          </Notice>
        </Card>

        <Card title="MCP & custom tools" desc="ernest mcp list/add wires curated MCP servers into ernest.json in one command; agents speak back over ernest mcp-serve; write your own tools in Go with built-in approval.">
          <CodeBlock code={MCP_SNIPPET} label="MCP configuration" />
          <Notice>
            <span>
              <b>Catalog:</b> <span className="mono">ernest mcp add</span> merges idempotently into ernest.json —
              re-adding the same server replaces it in place, and <span className="mono">--attach</span> (or{" "}
              <span className="mono">--attach-all</span>) connects it to agents. Override transport/URL/command with
              flags if the curated default doesn't fit.
            </span>
          </Notice>
        </Card>

        <Card title="Memory & knowledge" desc="Session memory, semantic remember/recall, crew-level shared memory, and RAG knowledge grounding — four opt-in layers.">
          <CodeBlock code={MEMORY_SNIPPET} label="memory layers" />
          <Notice>
            <span>
              <b>Layers:</b> <span className="mono">memory: true</span> = multi-turn session history;{" "}
              <span className="mono">semanticMemory: true</span> = the agent gets remember/recall tools backed by
              embeddings; team/workflow <span className="mono">memory: true</span> = one shared memory for the whole
              crew; <span className="mono">knowledge.sources</span> = RAG grounding chunks injected into the prompt.
            </span>
          </Notice>
        </Card>

        <Card title="Self-healing & evals" desc="LLM-judged quality gates with retry in workflows; failures feed the eval suite via --learn and gate every push.">
          <CodeBlock code={HEAL_SNIPPET} label="guards and evals" />
        </Card>

        <Card title="Python" desc="Author crews in Python, run them on the Go engine; or drive this server with the SDK.">
          <CodeBlock code={PYTHON} label="Python crew" />
        </Card>

        <Card title="HTTP API" desc="Everything the console renders is a public endpoint speaking the RunEvent wire format.">
          <div style={{ display: "grid", gap: 6 }}>
            {ENDPOINTS.map((e) => (
              <div key={e.path} className="row">
                <Badge tone="accent">{e.path}</Badge>
                <span className="muted">{e.what}</span>
              </div>
            ))}
          </div>
        </Card>

        <Card title="Pitfalls & tips" desc="The gotchas we hit most often.">
          <div style={{ display: "grid", gap: 8 }}>
            {PITFALLS.map((p) => (
              <div key={p} className="notice">
                <span>{p}</span>
              </div>
            ))}
          </div>
        </Card>
      </div>
    </Shell>
  );
}
