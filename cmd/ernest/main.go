// Command ernest is the ernest CLI: scaffold projects (init), run agents
// (run), boot the playground (playground) and diagnose environments
// (doctor).
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/config"
	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/eval"
	"github.com/nemo715/Ernest/internal/mcp"
	"github.com/nemo715/Ernest/internal/server"
	"github.com/nemo715/Ernest/internal/storage"
	"github.com/nemo715/Ernest/internal/team"
)

const version = "0.2.2"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ernest:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "init":
		return cmdInit(args[1:])
	case "new":
		return cmdNew(args[1:])
	case "run":
		return cmdRun(args[1:])
	case "playground":
		return cmdPlayground(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "eval":
		return cmdEval(args[1:])
	case "replay":
		return cmdReplay(args[1:])
	case "verify":
		return cmdVerify(args[1:])
	case "models":
		return cmdModels(args[1:])
	case "mcp-serve":
		return cmdMCPServe(args[1:])
	case "mcp":
		return cmdMCP(args[1:])
	case "version", "--version", "-v":
		fmt.Println("ernest " + version)
		return nil
	case "help", "--help", "-h", "":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown command %q (init|new|run|eval|replay|verify|models|mcp-serve|mcp|playground|doctor)", args[0])
	}
}

func usage() {
	fmt.Print(`ernest — the fastest multi-agent framework

Usage:
  ernest init [dir]          scaffold an agent project (ernest.json, .env.example, main.go)
  ernest new <template> [dir]  scaffold a project from a template (agent|team|workflow|server)
  ernest run [flags]         run an agent from ernest.json
  ernest eval [flags]        run scenario evals against an agent
  ernest replay [flags]      replay the eval suite against a live server (nightly drift)
  ernest verify [flags]      machine-check a stored session's integrity
  ernest models [flags]      run the eval suite against several models (time travel)
  ernest mcp-serve [flags]   expose agents as MCP tools over stdio
  ernest mcp list [flags]    list the curated MCP server catalog
  ernest mcp add <name>      add a curated MCP server to ernest.json
  ernest playground [flags]  boot the playground server (web UI backend)
  ernest doctor [flags]      diagnose the environment and configuration
  ernest version             print the version
  ernest help                show this help

Run "ernest <command> -h" for command flags.
`)
}

// ---------------------------------------------------------------------------
// init
// ---------------------------------------------------------------------------

const scaffoldConfig = `{
  "agents": [
    {
      "name": "assistant",
      "description": "General assistant",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You are a helpful assistant.",
      "tools": ["calculator", "http_fetch", "now"],
      "memory": true
    }
  ],
  "store": { "type": "sqlite", "dsn": "ernest.db" }
}
`

const scaffoldEnv = `# Copy to .env and fill in the providers you use.
# ernest reads keys from these variables at runtime.
OPENAI_API_KEY=
ANTHROPIC_API_KEY=
GEMINI_API_KEY=
GROQ_API_KEY=
`

const scaffoldMain = `package main

import (
	"context"
	"fmt"

	"github.com/nemo715/Ernest/agent"
	"github.com/nemo715/Ernest/core"
	"github.com/nemo715/Ernest/llm"
)

// A minimal programmatic agent. Swap the mock provider for a real one:
//
//	p := llm.OpenAI(os.Getenv("OPENAI_API_KEY"), "gpt-4o-mini")
func main() {
	p := llm.NewMock(llm.MockConfig{})
	a := agent.New("assistant", p)
	a.Instructions = "You are a helpful assistant."
	a.Tools = core.BuiltinTools
	res, err := a.Chat(context.Background(), "Say hello")
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Output)
}
`

// scaffoldMod is the go.mod written by init and every `ernest new`
// template: the project is its own module and imports ernest from the
// published module path, so scaffolds compile outside the ernest repo.
const scaffoldMod = "module myapp\n\ngo 1.26.5\n\nrequire github.com/nemo715/Ernest v0.1.7\n"

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Println("Usage: ernest init [dir]")
		fmt.Println("Scaffolds ernest.json, .env.example and main.go in dir (default .).")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := map[string]string{
		"ernest.json":  scaffoldConfig,
		".env.example": scaffoldEnv,
		"main.go":      scaffoldMain,
		"go.mod":       scaffoldMod,
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			fmt.Printf("skip %s (already exists)\n", name)
			continue
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
		fmt.Printf("created %s\n", path)
	}
	fmt.Println("\nNext: edit ernest.json, then `go mod tidy && go run .` or `ernest run` / `ernest playground`.")
	return nil
}

// ---------------------------------------------------------------------------
// new (templates)
// ---------------------------------------------------------------------------

// newTemplates are the `ernest new <template>` scaffolds. Every template
// writes a valid ernest.json (config.Validate), a compiling main.go and a
// .env.example; providers default to mock so projects run without keys.
var newTemplates = map[string]struct {
	summary string
	files   map[string]string
}{
	"agent": {
		summary: "single agent with tools + memory",
		files: map[string]string{
			"go.mod": scaffoldMod,
			"ernest.json": `{
  "agents": [
    {
      "name": "assistant",
      "description": "General assistant with calculator, fetch, search and sandboxed file tools",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You are a helpful assistant. Use tools when they help.",
      "tools": ["calculator", "http_fetch", "now", "web_search", "file_read", "file_list"],
      "toolSandbox": "sandbox",
      "memory": true
    }
  ],
  "store": { "type": "sqlite", "dsn": "ernest.db" }
}
`,
			"main.go": `package main

import (
	"context"
	"fmt"

	"github.com/nemo715/Ernest/agent"
	"github.com/nemo715/Ernest/core"
	"github.com/nemo715/Ernest/llm"
)

// A minimal programmatic agent. Swap the mock provider for a real one:
//
//	p := llm.OpenAI(os.Getenv("OPENAI_API_KEY"), "gpt-4o-mini")
func main() {
	p := llm.NewMock(llm.MockConfig{Stream: true})
	a := agent.New("assistant", p)
	a.Instructions = "You are a helpful assistant."
	a.Tools = core.BuiltinTools

	// Stream the run event by event.
	ch, err := a.Stream(context.Background(), "Say hello", agent.RunOptions{})
	if err != nil {
		panic(err)
	}
	for ev := range ch {
		if ev.Type == core.EventMessageDelta {
			fmt.Print(ev.Delta)
		}
	}
	fmt.Println()
}
`,
		},
	},
	"team": {
		summary: "leader agent delegating to specialist members",
		files: map[string]string{
			"go.mod": scaffoldMod,
			"ernest.json": `{
  "agents": [
    {
      "name": "lead",
      "description": "Team leader that delegates to specialists",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You coordinate the team and delegate tasks.",
      "tools": ["calculator", "http_fetch", "now"],
      "memory": true
    },
    {
      "name": "researcher",
      "description": "Finds facts and figures",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You research topics and report findings.",
      "tools": ["http_fetch", "now"]
    },
    {
      "name": "writer",
      "description": "Turns notes into polished text",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You write clear, concise prose.",
      "tools": []
    }
  ],
  "teams": [
    {
      "name": "editorial",
      "description": "Leader delegates to specialist members",
      "leader": "lead",
      "members": ["researcher", "writer"],
      "process": "hierarchical"
    }
  ],
  "store": { "type": "sqlite", "dsn": "ernest.db" }
}
`,
			"main.go": `package main

import (
	"context"
	"fmt"
	"os"

	"github.com/nemo715/Ernest/agent"
	"github.com/nemo715/Ernest/config"
	"github.com/nemo715/Ernest/core"
)

// Config-driven team: this main.go loads ernest.json through the public
// config API and runs the "editorial" team declared there. The same
// team also runs with no Go code at all:
//
//	ernest run --team editorial --input "Research Go concurrency"
//
// The leader delegates through the delegate tool that the team engine
// injects automatically. With OPENROUTER_API_KEY set, agents run on a
// real model (gpt-4o-mini via OpenRouter) and the model decides when to
// delegate. Without a key they fall back to mock providers, so the
// scaffold also runs offline and deterministically for demos and CI.
func main() {
	cfg, err := config.Load("ernest.json")
	if err != nil {
		panic(err)
	}
	rt, err := config.Build(cfg, nil)
	if err != nil {
		panic(err)
	}
	defer rt.Close()

	t := rt.Teams["editorial"]
	if t == nil {
		fmt.Fprintln(os.Stderr, "team \"editorial\" not declared in ernest.json")
		os.Exit(1)
	}

	ch, err := t.Stream(context.Background(), "Research Go concurrency and write a short summary.", agent.RunOptions{})
	if err != nil {
		panic(err)
	}
	for ev := range ch {
		switch ev.Type {
		case core.EventDelegateStart:
			fmt.Printf("· delegate → %s: %s\n", ev.Agent, ev.Data)
		case core.EventDelegateEnd:
			fmt.Printf("· delegate ← %s done\n", ev.Agent)
		case core.EventMessageDelta:
			fmt.Print(ev.Delta)
		case core.EventRunComplete:
			fmt.Printf("\n· run.complete: %s\n", ev.Result.Status)
		}
	}
}
`,
		},
	},
	"workflow": {
		summary: "explicit step DAG with guards, retries and agents",
		files: map[string]string{
			"go.mod": scaffoldMod,
			"ernest.json": `{
  "agents": [
    {
      "name": "assistant",
      "description": "Workflow worker agent",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You are a precise worker.",
      "tools": ["calculator", "http_fetch", "now"],
      "memory": true
    }
  ],
  "workflows": [
    {
      "name": "pipeline",
      "description": "Two-step DAG: research, then write from the findings",
      "steps": [
        {
          "name": "research",
          "agent": "assistant",
          "prompt": "Research: {{input}}. Return two or three concrete facts.",
          "retries": 2
        },
        {
          "name": "write",
          "agent": "assistant",
          "prompt": "Write a one-paragraph summary based on these findings:\n{{research}}",
          "dependsOn": ["research"]
        }
      ]
    }
  ],
  "store": { "type": "sqlite", "dsn": "ernest.db" }
}
`,
			"main.go": `package main

import (
	"context"
	"fmt"
	"os"

	"github.com/nemo715/Ernest/config"
)

// Config-driven workflow: this main.go loads ernest.json through the
// public config API and runs the "pipeline" workflow declared there
// (research -> write; prompts share state via {{...}} variables).
// The same workflow also runs with no Go code at all:
//
//	ernest run --workflow pipeline --input "Go concurrency"
//
// Steps support guards: an LLM judge scores a step's output against a
// rubric. Add "guard": {"rubric": "...", "minScore": 0.7} to a step in
// ernest.json. The mock provider cannot judge, so guarded steps need a
// real (or scripted) model.
func main() {
	cfg, err := config.Load("ernest.json")
	if err != nil {
		panic(err)
	}
	rt, err := config.Build(cfg, nil)
	if err != nil {
		panic(err)
	}
	defer rt.Close()

	wf := rt.Workflows["pipeline"]
	if wf == nil {
		fmt.Fprintln(os.Stderr, "workflow \"pipeline\" not declared in ernest.json")
		os.Exit(1)
	}

	res, err := wf.Run(context.Background(), "a two-paragraph intro to Go")
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Output)
}
`,
		},
	},
	"server": {
		summary: "HTTP API + playground backend (SSE, WS, HITL)",
		files: map[string]string{
			"go.mod": scaffoldMod,
			"ernest.json": `{
  "agents": [
    {
      "name": "assistant",
      "description": "General assistant served over HTTP",
      "provider": "mock",
      "model": "mock-1",
      "instructions": "You are a helpful assistant. Use tools when they help.",
      "tools": ["calculator", "http_fetch", "now"],
      "memory": true
    }
  ],
  "store": { "type": "sqlite", "dsn": "ernest.db" }
}
`,
			"main.go": `package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/nemo715/Ernest/agent"
	"github.com/nemo715/Ernest/core"
	"github.com/nemo715/Ernest/llm"
	"github.com/nemo715/Ernest/server"
	"github.com/nemo715/Ernest/storage"
)

// An embedded HTTP server exposing the full API: /api/chat (SSE),
// /ws/chat (realtime transport), approvals, sessions, runs/trace.
func main() {
	p := llm.NewMock(llm.MockConfig{})
	a := agent.New("assistant", p)
	a.Instructions = "You are a helpful assistant."
	a.Tools = core.BuiltinTools
	a.Store = storage.NewInMemoryStore()

	srv, err := server.New(server.Options{Agents: []*agent.Agent{a}, Store: a.Store})
	if err != nil {
		panic(err)
	}
	defer srv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:9090")
	if err != nil {
		panic(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	fmt.Println("ernest server: http://" + ln.Addr().String())
	httpServer := &http.Server{Handler: srv.Handler()}
	if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
}
`,
		},
	},
}

func cmdNew(args []string) error {
	fs := flag.NewFlagSet("new", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Println("Usage: ernest new <template> [dir]")
		fmt.Println("Scaffolds a project from a template into dir (default .).")
		fmt.Println("Templates:")
		for name, t := range newTemplates {
			fmt.Printf("  %-9s %s\n", name, t.summary)
		}
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return nil
	}
	tpl, ok := newTemplates[fs.Arg(0)]
	if !ok {
		names := make([]string, 0, len(newTemplates))
		for n := range newTemplates {
			names = append(names, n)
		}
		return fmt.Errorf("unknown template %q (available: %s)", fs.Arg(0), strings.Join(names, ", "))
	}
	dir := "."
	if fs.NArg() > 1 {
		dir = fs.Arg(1)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, content := range tpl.files {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			fmt.Printf("skip %s (already exists)\n", path)
			continue
		}
		if parent := filepath.Dir(path); parent != "." {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return err
			}
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
		fmt.Printf("created %s\n", path)
	}
	fmt.Println("\nNext: cd " + dir + " && go mod tidy && go run .  (or ernest playground; mock provider needs no keys)")
	return nil
}

// ---------------------------------------------------------------------------
// run
// ---------------------------------------------------------------------------

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	agentName := fs.String("agent", "", "agent name (default: first agent)")
	teamName := fs.String("team", "", "run the named team from ernest.json instead of a single agent")
	workflowName := fs.String("workflow", "", "run the named workflow from ernest.json instead of a single agent")
	input := fs.String("input", "", "one-shot input; without it ernest reads lines from stdin")
	session := fs.String("session", "", "session id for memory continuity")
	asJSON := fs.Bool("json", false, "print the full run result as JSON")
	noMemory := fs.Bool("no-memory", false, "skip session persistence")
	failuresOut := fs.String("failures-out", "", "append failed runs to this JSONL file (feed for `ernest eval --learn`)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	rt, err := cfg.Build(nil)
	if err != nil {
		return err
	}
	defer rt.Close()

	ctx := context.Background()
	if *teamName != "" {
		t := rt.Teams[*teamName]
		if t == nil {
			return fmt.Errorf("team %q not found (have: %s)", *teamName, teamNames(rt.Teams))
		}
		if *input == "" {
			return fmt.Errorf("--input is required with --team")
		}
		res, err := t.Chat(ctx, *input, agent.RunOptions{SessionID: *session, SkipMemory: *noMemory})
		if err != nil {
			return err
		}
		return printResult(res, *asJSON)
	}
	if *workflowName != "" {
		wf := rt.Workflows[*workflowName]
		if wf == nil {
			return fmt.Errorf("workflow %q not found (have: %s)", *workflowName, workflowNames(rt))
		}
		if *input == "" {
			return fmt.Errorf("--input is required with --workflow")
		}
		res, err := wf.Run(ctx, *input)
		if err != nil {
			return err
		}
		return printResult(res, *asJSON)
	}

	ag := pickAgent(rt.Agents, *agentName)
	if ag == nil {
		return fmt.Errorf("agent %q not found (have: %s)", *agentName, agentNames(rt.Agents))
	}

	if *input != "" {
		res, err := runOnce(ctx, ag, *input, *session, *noMemory)
		if err != nil {
			return err
		}
		if res.Status == core.RunStatusFailed && *failuresOut != "" {
			if err := appendFailureFile(*failuresOut, failureRecordFromResult(res, ag.Name)); err != nil {
				return fmt.Errorf("failures-out: %w", err)
			}
			fmt.Fprintf(os.Stderr, "failure recorded for eval --learn: %s\n", *failuresOut)
		}
		return printResult(res, *asJSON)
	}
	// Interactive: read lines from stdin, stream output per line.
	sc := bufio.NewScanner(os.Stdin)
	fmt.Printf("ernest> %s (ctrl-c to quit)\n", ag.Name)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		res, err := runOnce(ctx, ag, line, *session, *noMemory)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			continue
		}
		if res.Status == core.RunStatusFailed && *failuresOut != "" {
			_ = appendFailureFile(*failuresOut, failureRecordFromResult(res, ag.Name))
		}
		if res.Status == "awaiting_approval" {
			for _, ap := range res.Approvals {
				fmt.Printf("[approval needed] %s: %s (resume via UI or SDK)\n", ap.Action, ap.Summary)
			}
		}
		fmt.Println(res.Output)
	}
	return sc.Err()
}

// failureRecordFromResult builds a FailureRecord from a failed run
// result. Tool results are rebuilt from the tool messages (the CLI has
// no event stream); error strings are not persisted in messages, so
// shape inference mostly applies to the run-level failure.
func failureRecordFromResult(res *core.RunResult, agentName string) eval.FailureRecord {
	rec := eval.FailureRecord{
		RunID:  res.RunID,
		Agent:  agentName,
		Output: res.Output,
		Status: string(res.Status),
		Error:  res.Error,
		At:     time.Now(),
	}
	for _, m := range res.Messages {
		if rec.Input == "" && m.Role == core.RoleUser && m.Content != "" {
			rec.Input = m.Content
		}
		if m.Role == core.RoleAssistant {
			rec.ToolCalls = append(rec.ToolCalls, m.ToolCalls...)
		}
		if m.Role == core.RoleTool {
			content, _ := json.Marshal(m.Content)
			rec.ToolResults = append(rec.ToolResults, core.ToolResult{ID: m.ToolCallID, Name: m.Name, Content: content})
		}
	}
	return rec
}

// appendFailureFile appends one FailureRecord line to a JSONL file.
func appendFailureFile(path string, rec eval.FailureRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(data, '\n'))
	return err
}

func runOnce(ctx context.Context, ag *agent.Agent, input, session string, noMemory bool) (*core.RunResult, error) {
	opts := agent.RunOptions{SessionID: session, SkipMemory: noMemory}
	return ag.Chat(ctx, input, opts)
}

func printResult(res *core.RunResult, asJSON bool) error {
	if asJSON {
		data, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}
	if res.Status != core.RunStatusCompleted {
		fmt.Printf("[%s] ", res.Status)
	}
	fmt.Println(res.Output)
	// Receipt line: the run's guarantees, verifiable from the hash.
	if res.Receipt != nil {
		mark := func(ok bool, name string) string {
			if ok {
				return "✓" + name
			}
			return "✗" + name
		}
		line := fmt.Sprintf("receipt %s [%s %s %s %s %s]",
			shortHash(res.Receipt.Hash),
			mark(res.Receipt.Checks[core.CheckBudgetHeld], "budget"),
			mark(res.Receipt.Checks[core.CheckApprovalsOK], "approvals"),
			mark(res.Receipt.Checks[core.CheckSandboxed], "sandbox"),
			mark(res.Receipt.Checks[core.CheckAllowlistOK], "contract"),
			mark(res.Receipt.Checks[core.CheckIterationsOK], "iterations"))
		fmt.Println(line)
		for _, v := range res.Receipt.Violations {
			fmt.Println("  ✗ violation: " + v)
		}
	}
	if res.Error != "" {
		return fmt.Errorf("%s", res.Error)
	}
	return nil
}

// shortHash renders "sha256:<64 hex>" as 12 readable hex chars.
func shortHash(h string) string {
	s := strings.TrimPrefix(h, "sha256:")
	if len(s) > 12 {
		s = s[:12]
	}
	return s
}

func pickAgent(agents []*agent.Agent, name string) *agent.Agent {
	if name == "" && len(agents) > 0 {
		return agents[0]
	}
	for _, a := range agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}

func agentNames(agents []*agent.Agent) string {
	names := make([]string, 0, len(agents))
	for _, a := range agents {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

// teamNames joins the configured team names for error messages.
func teamNames(teams map[string]*team.Team) string {
	names := make([]string, 0, len(teams))
	for n := range teams {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// workflowNames joins the configured workflow names for error messages.
func workflowNames(rt *config.Runtime) string {
	names := make([]string, 0, len(rt.Workflows))
	for n := range rt.Workflows {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// teamsToServerSpecs converts config team declarations to server specs
// (the server rebuilds teams from its own audit-wrapped agents).
func teamsToServerSpecs(cfg *config.Config) []server.TeamSpec {
	if cfg == nil {
		return nil
	}
	out := make([]server.TeamSpec, 0, len(cfg.Teams))
	for _, t := range cfg.Teams {
		out = append(out, server.TeamSpec{
			Name:          t.Name,
			Description:   t.Description,
			Leader:        t.Leader,
			Members:       t.Members,
			Process:       t.Process,
			MaxIterations: t.MaxIterations,
			Instructions:  t.Instructions,
			Memory:        t.Memory,
		})
	}
	return out
}

// workflowsToServerSpecs converts config workflow declarations to
// server specs (steps keep agent/prompt/guard so the server can build
// runnable workflows).
func workflowsToServerSpecs(cfg *config.Config) []server.WorkflowSpec {
	if cfg == nil {
		return nil
	}
	out := make([]server.WorkflowSpec, 0, len(cfg.Workflows))
	for _, w := range cfg.Workflows {
		steps := make([]server.WorkflowStepSpec, 0, len(w.Steps))
		for _, s := range w.Steps {
			sp := server.WorkflowStepSpec{
				Name:      s.Name,
				Agent:     s.Agent,
				Prompt:    s.Prompt,
				DependsOn: s.DependsOn,
				Retries:   s.Retries,
				Condition: s.Condition,
			}
			if s.Guard != nil {
				sp.Guard = &server.GuardSpec{Rubric: s.Guard.Rubric, MinScore: s.Guard.MinScore}
			}
			steps = append(steps, sp)
		}
		out = append(out, server.WorkflowSpec{Name: w.Name, Description: w.Description, Steps: steps, MaxRetries: w.MaxRetries, On: w.On, Memory: w.Memory})
	}
	return out
}

// ---------------------------------------------------------------------------
// eval
// ---------------------------------------------------------------------------

func cmdEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	agentName := fs.String("agent", "", "agent name (default: first agent)")
	scenarios := fs.String("scenarios", "scenarios", "scenario file or directory")
	asJSON := fs.Bool("json", false, "print the full summary as JSON")
	baseline := fs.String("baseline", "", "compare against a saved baseline; regressions exit non-zero")
	updateBaseline := fs.Bool("update-baseline", false, "save this run as the baseline (default file: eval-baseline.json)")
	learn := fs.String("learn", "", "learn scenarios from a failures JSONL file (the server's failures feed); generated scenarios are added to the scenarios dir and evaluated in the same run")
	learnMax := fs.Int("learn-max", 50, "max scenarios to learn in one run")
	learnJudge := fs.Bool("learn-judge", false, "generate an LLM judge rubric per learned scenario (costs tokens)")
	elo := fs.Bool("elo", false, "with --baseline: pairwise-judge current vs baseline outputs and report an Elo rating (costs one judge call per scenario)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	rt, err := cfg.Build(nil)
	if err != nil {
		return err
	}
	defer rt.Close()

	ag := pickAgent(rt.Agents, *agentName)
	if ag == nil {
		return fmt.Errorf("agent %q not found (have: %s)", *agentName, agentNames(rt.Agents))
	}

	ctx := context.Background()
	if *learn != "" {
		if err := learnScenarios(ctx, ag, *learn, *scenarios, *learnMax, *learnJudge); err != nil {
			return err
		}
	}

	scs, err := eval.LoadScenarios(*scenarios)
	if err != nil {
		return fmt.Errorf("scenarios: %w", err)
	}
	if len(scs) == 0 {
		return fmt.Errorf("no scenarios found in %s", *scenarios)
	}

	results, err := eval.RunAll(ctx, eval.AgentRunner{Agent: ag}, scs)
	if err != nil {
		return err
	}
	sum := eval.Summarize(ag.Name, results)
	sum.Model = ag.Provider.Model()

	// Regression gate: compare against a saved baseline.
	var regs []eval.Regression
	var base []*eval.Result
	var eloReport *eval.EloReport
	baselinePath := *baseline
	if *updateBaseline {
		if baselinePath == "" {
			baselinePath = "eval-baseline.json"
		}
		if err := eval.SaveBaseline(baselinePath, results); err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
		fmt.Printf("baseline written to %s (%d scenarios)\n\n", baselinePath, len(results))
	}
	if baselinePath != "" && !*updateBaseline {
		base, err = eval.LoadBaseline(baselinePath)
		if err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
		regs = eval.Regress(results, base)
	}
	if *elo && len(base) > 0 {
		pairs := eval.BuildPairs(scs, results, base)
		if len(pairs) == 0 {
			return fmt.Errorf("elo: no scenarios overlap the baseline")
		}
		eloReport, err = eval.CompareElo(ctx, ag.Provider, pairs, 1000, 32)
		if err != nil {
			return fmt.Errorf("elo: %w", err)
		}
	}

	if *asJSON {
		type report struct {
			*eval.Summary
			Regressions []eval.Regression `json:"regressions,omitempty"`
			Elo         *eval.EloReport   `json:"elo,omitempty"`
		}
		out := report{Summary: sum, Regressions: regs, Elo: eloReport}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
	} else {
		fmt.Printf("ernest eval — agent %s (%s), %d scenarios\n", sum.Agent, sum.Model, sum.Scenarios)
		for _, r := range results {
			mark := "PASS"
			if !r.Pass {
				mark = "FAIL"
			}
			line := fmt.Sprintf("  %-4s %-30s %5dms", mark, r.Name, r.DurationMS)
			if r.TokensIn+r.TokensOut > 0 {
				line += fmt.Sprintf("  %dtok", r.TokensIn+r.TokensOut)
			}
			if r.CostCents > 0 {
				line += fmt.Sprintf("  $%.4f", r.CostCents/100)
			}
			if r.JudgeScore > 0 {
				line += fmt.Sprintf("  judge %.2f [%s]", r.JudgeScore, r.JudgeVerdict)
			}
			fmt.Println(line)
			if !r.Pass {
				for _, f := range r.Failures {
					fmt.Printf("        - %s\n", f)
				}
			}
		}
		fmt.Printf("\n%d/%d passed  %.2fms total  $%.4f\n", sum.Passed, sum.Scenarios, float64(sum.TotalDurationMS), sum.TotalCostCents/100)
		if eloReport != nil {
			fmt.Printf("\nelo vs %s: %.0f (start %.0f, K=%.0f)  %dW/%dL/%dT", baselinePath,
				eloReport.Rating, eloReport.StartRating, eloReport.K,
				eloReport.Wins, eloReport.Losses, eloReport.Ties)
			if eloReport.JudgeErrors > 0 {
				fmt.Printf("  %d judge error(s) skipped", eloReport.JudgeErrors)
			}
			fmt.Println()
		}
		if len(regs) > 0 {
			fmt.Printf("\nregression vs %s:\n", baselinePath)
			for _, r := range regs {
				if r.New {
					fmt.Printf("  + %-30s new scenario (pass=%v)\n", r.Name, r.NowPass)
					continue
				}
				line := fmt.Sprintf("  %s %-30s was %s now %s", "=", r.Name, markOf(r.WasPass), markOf(r.NowPass))
				if r.ScoreDelta != 0 {
					line += fmt.Sprintf("  judge %+.2f", r.ScoreDelta)
				}
				if r.Note != "" {
					line += "  <-- " + r.Note
				}
				fmt.Println(line)
			}
		}
		if n := eval.CountRegressions(regs); n > 0 {
			return fmt.Errorf("%d regression(s) vs baseline %s", n, baselinePath)
		}
	}
	// The gate applies in both output modes: failed scenarios or
	// regressions always exit non-zero so CI sees a failed eval.
	if sum.Failed > 0 {
		return fmt.Errorf("%d scenario(s) failed", sum.Failed)
	}
	if n := eval.CountRegressions(regs); n > 0 {
		return fmt.Errorf("%d regression(s) vs baseline %s", n, baselinePath)
	}
	return nil
}

func markOf(pass bool) string {
	if pass {
		return "PASS"
	}
	return "FAIL"
}

// learnScenarios turns production failures into scenarios: reads the
// failures JSONL, dedupes against the current suite, optionally writes
// LLM judge rubrics, merges into <scenarios-dir>/generated.json and
// reports what was learned.
func learnScenarios(ctx context.Context, ag *agent.Agent, failuresPath, scenariosPath string, max int, withJudge bool) error {
	recs, err := eval.LoadFailures(failuresPath)
	if err != nil {
		return fmt.Errorf("learn: %w", err)
	}
	if len(recs) == 0 {
		return fmt.Errorf("learn: no failure records in %s", failuresPath)
	}
	existing, err := eval.LoadScenarios(scenariosPath)
	if err != nil {
		return fmt.Errorf("learn: scenarios: %w", err)
	}
	learned := eval.LearnFailure(recs, existing, max)
	if len(learned) == 0 {
		fmt.Printf("learn: %d failure record(s) already covered by the suite — nothing new\n", len(recs))
		return nil
	}
	scs := make([]eval.Scenario, 0, len(learned))
	if withJudge {
		for i := range learned {
			rubric, err := eval.GenerateRubric(ctx, ag.Provider, learned[i].Record)
			if err != nil {
				return fmt.Errorf("learn: rubric for %q: %w", learned[i].Scenario.Name, err)
			}
			learned[i].Scenario.Judge = &eval.JudgeConfig{Rubric: rubric}
			scs = append(scs, learned[i].Scenario)
		}
	} else {
		for i := range learned {
			scs = append(scs, learned[i].Scenario)
		}
	}
	if err := appendGeneratedScenarios(scenariosPath, scs); err != nil {
		return fmt.Errorf("learn: write generated scenarios: %w", err)
	}
	fmt.Printf("learn: %d new scenario(s) from %d failure record(s) → %s (evaluated below)\n", len(scs), len(recs), generatedPath(scenariosPath))
	return nil
}

// appendGeneratedScenarios merges learned scenarios into the
// generated.json next to the scenarios file/dir, keeping prior learned
// scenarios (re-learning dedupes against them).
func appendGeneratedScenarios(scenariosPath string, scs []eval.Scenario) error {
	out := generatedPath(scenariosPath)
	var existing []eval.Scenario
	if data, err := os.ReadFile(out); err == nil {
		var doc struct {
			Scenarios []eval.Scenario `json:"scenarios"`
		}
		if err := json.Unmarshal(data, &doc); err == nil {
			existing = doc.Scenarios
		}
	}
	all := append(existing, scs...)
	data, err := json.MarshalIndent(map[string]any{"scenarios": all}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}

// generatedPath is where learned scenarios live: inside the scenarios
// directory when the suite is a directory (so the same run's
// LoadScenarios picks it up), or next to a single scenario file.
func generatedPath(scenariosPath string) string {
	if info, err := os.Stat(scenariosPath); err == nil && info.IsDir() {
		return filepath.Join(scenariosPath, "generated.json")
	}
	dir := filepath.Dir(scenariosPath)
	return filepath.Join(dir, "generated.json")
}

// ---------------------------------------------------------------------------
// verify
// ---------------------------------------------------------------------------

// cmdVerify machine-checks a stored session: tool-call pairing, result
// vs cached-execution consistency (tamper detection), current-policy
// drift, terminal coherence. Non-zero exit on any violation — CI-ready.
func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	agentName := fs.String("agent", "", "agent that owns the session (default: first)")
	sessionID := fs.String("session", "", "session id to verify (required)")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sessionID == "" {
		return fmt.Errorf("verify: --session is required")
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	rt, err := cfg.Build(nil)
	if err != nil {
		return err
	}
	defer rt.Close()
	ag := pickAgent(rt.Agents, *agentName)
	if ag == nil {
		return fmt.Errorf("agent %q not found", *agentName)
	}

	rp, err := ag.VerifySession(context.Background(), *sessionID)
	if err != nil {
		return err
	}
	if *asJSON {
		data, err := json.MarshalIndent(rp, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
	} else {
		mark := func(ok bool) string {
			if ok {
				return "✓"
			}
			return "✗"
		}
		fmt.Printf("session %s (%d messages, %d tool calls, %d results, %d blocked)\n",
			rp.SessionID, rp.Facts.Messages, rp.Facts.ToolCalls, rp.Facts.Results, rp.Facts.Blocked)
		for _, c := range []string{agent.CheckToolResultsPaired, agent.CheckCacheConsistent, agent.CheckPolicyConsistent, agent.CheckNoSilentLeftovers} {
			fmt.Printf("  %s %s\n", mark(rp.Checks[c]), c)
		}
		for _, v := range rp.Violations {
			fmt.Println("  ✗ violation: " + v)
		}
		verdict := "PASS"
		if !rp.Pass {
			verdict = "FAIL"
		}
		fmt.Printf("%s: session integrity %s\n", verdict, strings.ToLower(verdict))
	}
	if !rp.Pass {
		return fmt.Errorf("%d integrity violation(s)", len(rp.Violations))
	}
	return nil
}

// ---------------------------------------------------------------------------
// models (time travel)
// ---------------------------------------------------------------------------

// cmdModels runs the scenario suite against several model candidates
// (same provider config, swapped model id), N runs each, and reports
// the aggregate matrix including the receipt-preservation verdict.
func cmdModels(args []string) error {
	fs := flag.NewFlagSet("models", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json (base agent/provider)")
	agentName := fs.String("agent", "", "base agent (default: first)")
	scenarios := fs.String("scenarios", "scenarios", "scenario file or directory")
	models := fs.String("models", "", "comma-separated model ids to compare (required)")
	runs := fs.Int("runs", 3, "runs per model (medians over runs; noise-safe)")
	asJSON := fs.Bool("json", false, "print the full diff as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *models == "" {
		return fmt.Errorf("models: --models \"m1,m2\" is required")
	}
	modelList := strings.Split(*models, ",")
	for i := range modelList {
		modelList[i] = strings.TrimSpace(modelList[i])
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	base := *cfg
	baseAgentIdx := -1
	for i := range base.Agents {
		if *agentName == "" || base.Agents[i].Name == *agentName {
			baseAgentIdx = i
			if *agentName == "" {
				break
			}
		}
	}
	if baseAgentIdx < 0 {
		return fmt.Errorf("agent %q not found", *agentName)
	}
	baseModel := base.Agents[baseAgentIdx].Model
	_ = baseModel

	scs, err := eval.LoadScenarios(*scenarios)
	if err != nil {
		return fmt.Errorf("scenarios: %w", err)
	}
	if len(scs) == 0 {
		return fmt.Errorf("no scenarios found in %s", *scenarios)
	}

	ctx := context.Background()
	candidates := make([]eval.NamedRunner, 0, len(modelList))
	deferCloses := &struct{ fns []func() }{}
	defer func() {
		for _, f := range deferCloses.fns {
			f()
		}
	}()
	for _, m := range modelList {
		clone := base
		clone.Agents = make([]config.AgentConfig, len(base.Agents))
		copy(clone.Agents, base.Agents)
		clone.Agents[baseAgentIdx].Model = m
		rt, berr := clone.Build(nil)
		if berr != nil {
			return fmt.Errorf("model %q: %w", m, berr)
		}
		deferCloses.fns = append(deferCloses.fns, func() { rt.Close() })
		ag := pickAgent(rt.Agents, *agentName)
		if ag == nil {
			return fmt.Errorf("agent %q missing after build for model %q", *agentName, m)
		}
		candidates = append(candidates, eval.NamedRunner{Model: m, Runner: eval.AgentRunner{Agent: ag}})
	}

	diff, err := eval.CompareModels(ctx, candidates, scs, *runs)
	if err != nil {
		return err
	}

	if *asJSON {
		data, jerr := json.MarshalIndent(diff, "", "  ")
		if jerr != nil {
			return jerr
		}
		fmt.Println(string(data))
		return nil
	}

	fmt.Printf("time travel — %d scenario(s) × %d run(s) per model\n\n", len(scs), diff.RunsPerModel)
	for _, m := range diff.Models {
		g := "guarantees ✓"
		if m.GuaranteesHeld < 1.0 {
			g = "GUARANTEE LOSS"
		}
		fmt.Printf("%-34s pass %3.0f%%  judge %.2f  ~%dtok  %dms  %s\n",
			m.Model, m.PassRate*100, m.JudgeMedian, m.TokensMedian, m.DurationMS, g)
		for _, s := range m.Scenarios {
			mark := "✓"
			if s.Passes < s.Runs {
				mark = "✗"
			}
			line := fmt.Sprintf("   %s %-32s %d/%d", mark, s.Name, s.Passes, s.Runs)
			if s.JudgeMedian > 0 {
				line += fmt.Sprintf("  judge %.2f", s.JudgeMedian)
			}
			fmt.Println(line)
		}
		fmt.Println()
	}
	return nil
}

// ---------------------------------------------------------------------------
// replay
// ---------------------------------------------------------------------------

// cmdReplay runs the eval suite against a LIVE ernest server (nightly
// drift monitoring): same assertions and baselines as `ernest eval`,
// but every scenario executes over HTTP against the deployed agent.
// Judge scoring uses the local config's provider, so the suite still
// runs offline evals in the deployment's model family.
func cmdReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json (judge provider)")
	agentName := fs.String("agent", "", "agent name on the server (default: first agent)")
	scenarios := fs.String("scenarios", "scenarios", "scenario file or directory")
	endpoint := fs.String("endpoint", "", "live ernest server base URL (required)")
	baseline := fs.String("baseline", "", "compare against a saved baseline; regressions exit non-zero")
	updateBaseline := fs.Bool("update-baseline", false, "save this run as the baseline (default file: eval-baseline.json)")
	webhook := fs.String("webhook", "", "POST the drift report to this URL when the replay finishes")
	timeoutSec := fs.Int("timeout", 120, "per-scenario timeout in seconds")
	asJSON := fs.Bool("json", false, "print the full report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *endpoint == "" {
		return fmt.Errorf("replay: --endpoint is required (e.g. http://prod:9090)")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	rt, err := cfg.Build(nil)
	if err != nil {
		return err
	}
	defer rt.Close()

	ag := pickAgent(rt.Agents, *agentName)
	if ag == nil {
		return fmt.Errorf("agent %q not found (have: %s)", *agentName, agentNames(rt.Agents))
	}

	scs, err := eval.LoadScenarios(*scenarios)
	if err != nil {
		return fmt.Errorf("scenarios: %w", err)
	}
	if len(scs) == 0 {
		return fmt.Errorf("no scenarios found in %s", *scenarios)
	}

	ctx := context.Background()
	runner := eval.HTTPRunner{
		Endpoint:      *endpoint,
		Agent:         ag.Name,
		JudgeProvider: ag.Provider,
		Timeout:       time.Duration(*timeoutSec) * time.Second,
	}
	results, err := eval.RunAll(ctx, runner, scs)
	if err != nil {
		return fmt.Errorf("replay: %w", err)
	}
	sum := eval.Summarize(ag.Name, results)
	sum.Model = runner.Model(ctx)

	// Regression gate: compare against a saved baseline.
	var regs []eval.Regression
	baselinePath := *baseline
	if *updateBaseline {
		if baselinePath == "" {
			baselinePath = "eval-baseline.json"
		}
		if err := eval.SaveBaseline(baselinePath, results); err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
		fmt.Printf("baseline written to %s (%d scenarios)\n\n", baselinePath, len(results))
	}
	if baselinePath != "" && !*updateBaseline {
		base, err := eval.LoadBaseline(baselinePath)
		if err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
		regs = eval.Regress(results, base)
	}

	type report struct {
		*eval.Summary
		Endpoint    string            `json:"endpoint"`
		Regressions []eval.Regression `json:"regressions,omitempty"`
	}
	out := report{Summary: sum, Endpoint: *endpoint, Regressions: regs}
	if *asJSON {
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
	} else {
		model := sum.Model
		if model == "" {
			model = "?"
		}
		fmt.Printf("ernest replay — agent %s (%s) @ %s, %d scenarios\n", sum.Agent, model, *endpoint, sum.Scenarios)
		for _, r := range results {
			mark := "PASS"
			if !r.Pass {
				mark = "FAIL"
			}
			line := fmt.Sprintf("  %-4s %-30s %5dms", mark, r.Name, r.DurationMS)
			if r.TokensIn+r.TokensOut > 0 {
				line += fmt.Sprintf("  %dtok", r.TokensIn+r.TokensOut)
			}
			if r.CostCents > 0 {
				line += fmt.Sprintf("  $%.4f", r.CostCents/100)
			}
			if r.JudgeScore > 0 {
				line += fmt.Sprintf("  judge %.2f [%s]", r.JudgeScore, r.JudgeVerdict)
			}
			fmt.Println(line)
			if !r.Pass {
				for _, f := range r.Failures {
					fmt.Printf("        - %s\n", f)
				}
			}
		}
		fmt.Printf("\n%d/%d passed  %.2fms total  $%.4f\n", sum.Passed, sum.Scenarios, float64(sum.TotalDurationMS), sum.TotalCostCents/100)
		if len(regs) > 0 {
			fmt.Printf("\ndrift vs %s:\n", baselinePath)
			for _, r := range regs {
				if r.New {
					fmt.Printf("  + %-30s new scenario (pass=%v)\n", r.Name, r.NowPass)
					continue
				}
				line := fmt.Sprintf("  %s %-30s was %s now %s", "=", r.Name, markOf(r.WasPass), markOf(r.NowPass))
				if r.ScoreDelta != 0 {
					line += fmt.Sprintf("  judge %+.2f", r.ScoreDelta)
				}
				if r.Note != "" {
					line += "  <-- " + r.Note
				}
				fmt.Println(line)
			}
		}
	}

	// Drift webhook: best-effort POST of the report to the configured
	// URL (alerting: PagerDuty, Slack, a Lambda, ...).
	if *webhook != "" {
		data, err := json.Marshal(out)
		if err == nil {
			if err := postJSON(*webhook, data, 10*time.Second); err != nil {
				fmt.Fprintf(os.Stderr, "replay: webhook failed: %v\n", err)
			}
		}
	}

	// The gate applies in both output modes.
	if sum.Failed > 0 {
		return fmt.Errorf("%d scenario(s) failed against %s", sum.Failed, *endpoint)
	}
	if n := eval.CountRegressions(regs); n > 0 {
		return fmt.Errorf("%d regression(s) vs baseline %s", n, baselinePath)
	}
	return nil
}

// postJSON sends a JSON payload to a URL (webhook delivery).
func postJSON(url string, data []byte, timeout time.Duration) error {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned %s", resp.Status)
	}
	return nil
}

// ---------------------------------------------------------------------------
// mcp-serve
// ---------------------------------------------------------------------------

func cmdMCPServe(args []string) error {
	fs := flag.NewFlagSet("mcp-serve", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	name := fs.String("name", "ernest", "server name reported to clients")
	httpAddr := fs.String("http", "", "serve over streamable HTTP on this address (e.g. :8123) instead of stdio")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	rt, err := cfg.Build(nil)
	if err != nil {
		return err
	}
	defer rt.Close()

	srv := mcp.NewServer(rt.Agents, mcp.ServerOptions{Name: *name, Version: version})
	if *httpAddr != "" {
		fmt.Fprintln(os.Stderr, "ernest mcp-serve: streamable HTTP on", *httpAddr, "— agents as tools:", agentNames(rt.Agents))
		httpSrv := &http.Server{
			Addr:              *httpAddr,
			Handler:           srv,
			ReadHeaderTimeout: 10 * time.Second,
		}
		return httpSrv.ListenAndServe()
	}
	fmt.Fprintln(os.Stderr, "ernest mcp-serve: agents as tools:", agentNames(rt.Agents))
	return srv.ServeStdio(context.Background(), os.Stdin, os.Stdout)
}

// ---------------------------------------------------------------------------
// playground
// ---------------------------------------------------------------------------

func cmdPlayground(args []string) error {
	fs := flag.NewFlagSet("playground", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	host := fs.String("host", "127.0.0.1", "listen host")
	port := fs.String("port", "9090", "listen port")
	static := fs.String("static", "", "built UI directory (optional)")
	demo := fs.Bool("demo", false, "boot a self-contained demo (mock agent, no config needed)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var rt *config.Runtime
	var cfg *config.Config
	var failuresPath string
	var err error
	if *demo {
		// Self-contained demo: mock agent + in-memory store, no keys.
		temp := 0.7
		demoCfg := &config.Config{
			Agents: []config.AgentConfig{
				{
					Name:         "demo",
					Description:  "A self-contained demo agent (mock provider, no API keys)",
					Provider:     "mock",
					Model:        "mock-1",
					Instructions: "You are the ernest demo agent. Be brief, friendly and use tools when they help.",
					Tools:        []string{"calculator", "http_fetch", "now"},
					Memory:       true,
					Temperature:  &temp,
				},
			},
			Store: config.StoreConfig{Type: "memory"},
		}
		rt, err = demoCfg.Build(nil)
		if err != nil {
			return err
		}
	} else {
		cfg, err = config.Load(*cfgPath)
		if err != nil {
			return err
		}
		rt, err = cfg.Build(nil)
		if err != nil {
			return err
		}
		failuresPath = cfg.Failures
	}
	defer rt.Close()

	srvOpts := server.Options{
		Agents:       rt.Agents,
		Store:        rt.Store,
		Static:       *static,
		FailuresPath: failuresPath,
		Teams:        teamsToServerSpecs(cfg),
		Workflows:    workflowsToServerSpecs(cfg),
	}
	if rt.Auth != nil {
		srvOpts.Auth = server.NewAuth(rt.Auth)
	}
	if cfg.Receipts != "" {
		srvOpts.ReceiptsPath = cfg.Receipts
	}
	srv, err := server.New(srvOpts)
	if err != nil {
		return err
	}
	defer srv.Close()

	addr := net.JoinHostPort(*host, *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	fmt.Printf("ernest playground: http://%s  (agents: %s)\n", ln.Addr(), agentNames(rt.Agents))
	fmt.Println("press ctrl-c to stop")
	server := &http.Server{Handler: srv.Handler()}
	err = server.Serve(ln)
	if err == http.ErrServerClosed || ctx.Err() != nil {
		return nil
	}
	return err
}

// ---------------------------------------------------------------------------
// doctor
// ---------------------------------------------------------------------------

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ok := true
	check := func(name, status string, err error) {
		if err != nil {
			status = "FAIL " + err.Error()
			ok = false
		}
		fmt.Printf("  %-14s %s\n", name, status)
	}

	fmt.Println("ernest doctor")
	fmt.Printf("  %-14s %s %s/%s\n", "runtime", runtime.Version(), runtime.GOOS, runtime.GOARCH)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		check("config", "", err)
	} else {
		check("config", fmt.Sprintf("OK %s (%d agents, %d teams, %d workflows, %d mcp servers)", *cfgPath, len(cfg.Agents), len(cfg.Teams), len(cfg.Workflows), len(cfg.MCPServers)), nil)
		for _, ac := range cfg.Agents {
			// Honest guardrail reminder: shell_exec is approval-gated and
			// audit-logged by design — a WARN, not a failure.
			for _, t := range ac.Tools {
				if t == core.ToolShellExec {
					check("agent "+ac.Name+" policy", "WARN shell_exec enabled — every command always requires human approval and is audit-logged in the run trace", nil)
					break
				}
			}
			if strings.EqualFold(ac.Provider, "mock") {
				check("agent "+ac.Name, "OK mock provider (no key needed)", nil)
				continue
			}
			if strings.EqualFold(ac.Provider, "ollama") {
				check("agent "+ac.Name, "OK ollama (no key needed)", nil)
				continue
			}
			keyEnv := ac.APIKeyEnv
			if keyEnv == "" {
				keyEnv = defaultKeyEnvForDoctor(ac.Provider)
			}
			if keyEnv == "" || os.Getenv(keyEnv) == "" {
				check("agent "+ac.Name, "WARN "+ac.Provider+": "+keyEnv+" not set", fmt.Errorf("missing %s", keyEnv))
				continue
			}
			check("agent "+ac.Name, "OK "+ac.Provider+" ("+keyEnv+" set)", nil)
		}
		for _, t := range cfg.Teams {
			process := t.Process
			if process == "" {
				process = "hierarchical"
			}
			check("team "+t.Name, fmt.Sprintf("OK %s -> [%s] (%s)", t.Leader, strings.Join(t.Members, ", "), process), nil)
		}
		for _, w := range cfg.Workflows {
			check("workflow "+w.Name, fmt.Sprintf("OK %d steps", len(w.Steps)), nil)
		}
		for _, mc := range cfg.MCPServers {
			if mc.Transport == "http" {
				check("mcp "+mc.Name, "OK http "+mc.URL, nil)
				continue
			}
			if _, err := exec.LookPath(mc.Command); err != nil {
				check("mcp "+mc.Name, "", fmt.Errorf("command %q not found on PATH", mc.Command))
				continue
			}
			check("mcp "+mc.Name, "OK command "+mc.Command, nil)
		}
		// The store must open (sqlite file writable).
		if strings.EqualFold(cfg.Store.Type, "sqlite") {
			dsn := cfg.Store.DSN
			if dsn == "" {
				dsn = "ernest.db"
			}
			st, err := storage.NewSQLiteStore(dsn)
			if err != nil {
				check("store", "", err)
			} else {
				check("store", "OK sqlite "+dsn, nil)
				_ = st.Close()
			}
		}
	}

	if !ok {
		return fmt.Errorf("doctor found issues")
	}
	fmt.Println("all checks passed")
	return nil
}

func defaultKeyEnvForDoctor(provider string) string {
	switch strings.ToLower(provider) {
	case "openai":
		return "OPENAI_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "gemini":
		return "GEMINI_API_KEY"
	case "groq":
		return "GROQ_API_KEY"
	}
	return ""
}

// ---------------------------------------------------------------------------
// mcp (curated catalog)
// ---------------------------------------------------------------------------

// stringList is a repeatable flag value.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func cmdMCP(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("mcp: expected a subcommand (list|add|search)")
	}
	switch args[0] {
	case "list":
		return cmdMCPList(args[1:])
	case "add":
		return cmdMCPAdd(args[1:])
	case "search":
		return cmdMCPSearch(args[1:])
	default:
		return fmt.Errorf("unknown mcp subcommand %q (list|add|search)", args[0])
	}
}

// cmdMCPSearch queries the official MCP registry live, so any
// registered server is discoverable beyond the curated catalog.
func cmdMCPSearch(args []string) error {
	// Hand-rolled scan so `ernest mcp search time --limit 3` works with
	// the positional query before the flags.
	limit := 20
	registry := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--limit" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n <= 0 {
				return fmt.Errorf("mcp search: --limit must be a positive integer")
			}
			limit = n
			i++
		case strings.HasPrefix(args[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil || n <= 0 {
				return fmt.Errorf("mcp search: --limit must be a positive integer")
			}
			limit = n
		case args[i] == "--registry" && i+1 < len(args):
			registry = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--registry="):
			registry = strings.TrimPrefix(args[i], "--registry=")
		default:
			rest = append(rest, args[i])
		}
	}
	query := strings.Join(rest, " ")
	if query == "" {
		return fmt.Errorf("mcp search: what are you looking for? e.g. ernest mcp search postgres")
	}
	if registry == "" {
		registry = os.Getenv("ERNEST_MCP_REGISTRY")
	}
	ctx := context.Background()
	hits, err := mcp.SearchRegistry(ctx, query, limit, registry)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		fmt.Printf("no registry results for %q\n", query)
		return nil
	}
	for _, h := range hits {
		fmt.Printf("  %-32s %s\n", h.Name, firstLine(h.Description))
		if h.URL != "" {
			fmt.Printf("    %s\n", h.URL)
		}
	}
	fmt.Printf("\n%d result(s) — wire one in:  ernest mcp add <name-or-command> --attach <agent>\n", len(hits))
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if len(s) > 90 {
		s = s[:87] + "..."
	}
	return s
}

// cmdMCPList prints the curated catalog; with --config it also marks
// which servers are already configured.
func cmdMCPList(args []string) error {
	fs := flag.NewFlagSet("mcp list", flag.ExitOnError)
	cfgPath := fs.String("config", "", "path to ernest.json; marks configured servers")
	if err := fs.Parse(args); err != nil {
		return err
	}
	configured := map[string]bool{}
	if *cfgPath != "" {
		if data, err := os.ReadFile(*cfgPath); err == nil {
			var doc map[string]any
			if json.Unmarshal(data, &doc) == nil {
				if servers, ok := doc["mcpServers"].([]any); ok {
					for _, s := range servers {
						if m, ok := s.(map[string]any); ok {
							configured[fmt.Sprint(m["name"])] = true
						}
					}
				}
			}
		}
	}
	fmt.Printf("%-20s %-42s %s\n", "NAME", "HOW", "DESCRIPTION")
	for _, e := range mcp.Catalog() {
		how := "stdio " + e.Command
		if e.Transport == "http" {
			how = "http  " + e.URL
		}
		mark := ""
		if configured[e.Name] {
			mark = "  [configured]"
		}
		fmt.Printf("%-20s %-42s %s%s\n", e.Name, how, e.Description, mark)
	}
	fmt.Println("\nAdd one with: ernest mcp add <name> [--attach <agents>] [--arg <value>]")
	return nil
}

// cmdMCPAdd merges a curated server into ernest.json without touching
// anything else in the document (unknown keys survive the round-trip).
func cmdMCPAdd(args []string) error {
	fs := flag.NewFlagSet("mcp add", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultFile, "path to ernest.json")
	var extraArgs stringList
	fs.Var(&extraArgs, "arg", "extra argument appended to the server command (repeatable)")
	attach := fs.String("attach", "", "comma-separated agent names to attach the server to")
	attachAll := fs.Bool("attach-all", false, "attach the server to every agent")
	urlOverride := fs.String("url", "", "override the catalog url (switches transport to http)")
	cmdOverride := fs.String("command", "", "override the catalog command (switches transport to stdio)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: ernest mcp add <name> [--config ernest.json] [--attach a,b|--attach-all] [--arg value]")
	}
	entry, ok := mcp.LookupCatalog(fs.Arg(0))
	if !ok {
		return fmt.Errorf("unknown MCP server %q — run \"ernest mcp list\" for the catalog", fs.Arg(0))
	}
	if *urlOverride != "" {
		entry.Transport = "http"
		entry.URL = *urlOverride
		entry.Command = ""
		entry.Args = nil
	}
	if *cmdOverride != "" {
		entry.Transport = "stdio"
		entry.Command = *cmdOverride
	}

	data, err := os.ReadFile(*cfgPath)
	if err != nil {
		return fmt.Errorf("config %s: %w (run \"ernest init\" first?)", *cfgPath, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("config %s: %w", *cfgPath, err)
	}

	var existing json.RawMessage
	if raw, ok := doc["mcpServers"]; ok && raw != nil {
		if existing, err = json.Marshal(raw); err != nil {
			return err
		}
	}
	merged, err := mcp.MergeServers(existing, entry, extraArgs)
	if err != nil {
		return err
	}
	var mergedVal any
	if err := json.Unmarshal(merged, &mergedVal); err != nil {
		return err
	}
	doc["mcpServers"] = mergedVal

	attached := []string{}
	if *attachAll || *attach != "" {
		var names []string
		if *attach != "" {
			for _, n := range strings.Split(*attach, ",") {
				if n = strings.TrimSpace(n); n != "" {
					names = append(names, n)
				}
			}
		}
		var agentsRaw json.RawMessage
		if raw, ok := doc["agents"]; ok && raw != nil {
			if agentsRaw, err = json.Marshal(raw); err != nil {
				return err
			}
		}
		newAgents, err := mcp.AttachServer(agentsRaw, entry.Name, names)
		if err != nil {
			return err
		}
		var agentsVal any
		if err := json.Unmarshal(newAgents, &agentsVal); err != nil {
			return err
		}
		doc["agents"] = agentsVal
		if len(names) > 0 {
			attached = names
		} else {
			for _, a := range agentsVal.([]any) {
				if m, ok := a.(map[string]any); ok {
					attached = append(attached, fmt.Sprint(m["name"]))
				}
			}
		}
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := os.WriteFile(*cfgPath, out, 0o644); err != nil {
		return err
	}
	// The written document must still pass the full validator.
	if _, err := config.Load(*cfgPath); err != nil {
		return fmt.Errorf("config written but invalid: %w", err)
	}

	fmt.Printf("added mcp server %q (%s) to %s\n", entry.Name, entry.Transport, *cfgPath)
	if len(attached) > 0 {
		fmt.Printf("attached to agents: %s\n", strings.Join(attached, ", "))
	}
	if len(entry.Env) > 0 {
		fmt.Printf("remember to set: %s\n", strings.Join(entry.Env, ", "))
	}
	return nil
}
