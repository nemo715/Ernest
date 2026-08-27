package config

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/core"
)

// orchestrationConfig returns a minimal valid config with three mock
// agents and a memory store (no keys, no network).
func orchestrationConfig() *Config {
	return &Config{
		Agents: []AgentConfig{
			{Name: "lead", Provider: "mock", Model: "mock-1"},
			{Name: "researcher", Provider: "mock", Model: "mock-1"},
			{Name: "writer", Provider: "mock", Model: "mock-1"},
		},
		Store: StoreConfig{Type: "memory"},
	}
}

func TestValidateTeamsOK(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "editorial", Leader: "lead", Members: []string{"researcher", "writer"}, Process: "sequential"},
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTeamsErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"missing leader", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "ghost", Members: []string{"writer"}}}
		}, "unknown leader"},
		{"missing member", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"ghost"}}}
		}, "unknown member"},
		{"no members", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead"}}
		}, "at least one member"},
		{"bad process", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Process: "matrix"}}
		}, "unknown process"},
		{"memory conflicts with agent memory", func(c *Config) {
			c.Agents[0].SemanticMemory = true
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Memory: true}}
		}, "shared memory conflicts"},
		{"memory needs embeddings", func(c *Config) {
			c.Agents[0].Provider = "openai"
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Memory: true}}
		}, "\"embeddings\" block"},
		{"duplicate team", func(c *Config) {
			c.Teams = []TeamConfig{
				{Name: "t", Leader: "lead", Members: []string{"writer"}},
				{Name: "t", Leader: "lead", Members: []string{"writer"}},
			}
		}, "duplicate team"},
		{"negative maxParallel", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, MaxParallel: -1}}
		}, "maxParallel must be >= 0"},
		{"maxParallel on sequential team", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Process: "sequential", MaxParallel: 2}}
		}, "maxParallel only applies to hierarchical"},
		{"artifacts on sequential team", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Process: "sequential", Artifacts: true}}
		}, "artifacts only applies to hierarchical"},
		{"negative artifactThreshold", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Artifacts: true, ArtifactThreshold: -5}}
		}, "artifactThreshold must be >= 0"},
		{"artifactThreshold without artifacts", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, ArtifactThreshold: 500}}
		}, "requires \"artifacts\": true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := orchestrationConfig()
			tc.mutate(c)
			err := c.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateWorkflowsOK(t *testing.T) {
	c := orchestrationConfig()
	c.Workflows = []WorkflowConfig{{
		Name: "pipeline",
		On:   "researcher",
		Steps: []WorkflowStepConfig{
			{Name: "research", Agent: "researcher"},
			{Name: "write", Agent: "writer", DependsOn: []string{"research"},
				Condition: `{{research}} contains "x"`},
		},
	}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateWorkflowsErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"unknown agent", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", Steps: []WorkflowStepConfig{{Name: "s", Agent: "ghost"}}}}
		}, "unknown agent"},
		{"unknown dependency", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "writer", DependsOn: []string{"ghost"}},
			}}}
		}, "depends on unknown step"},
		{"duplicate step", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "writer"},
				{Name: "s", Agent: "writer"},
			}}}
		}, "duplicate step"},
		{"guard without rubric", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "writer", Guard: &GuardConfig{}},
			}}}
		}, "guard requires a rubric"},
		{"cycle", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", Steps: []WorkflowStepConfig{
				{Name: "a", Agent: "writer", DependsOn: []string{"b"}},
				{Name: "b", Agent: "writer", DependsOn: []string{"a"}},
			}}}
		}, "cycle"},
		{"invalid condition", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "writer", Condition: "x > 5"},
			}}}
		}, "invalid condition"},
		{"self-trigger", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", On: "w", Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "writer"},
			}}}
		}, "self-trigger"},
		{"unknown trigger", func(c *Config) {
			c.Workflows = []WorkflowConfig{{Name: "w", On: "ghost", Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "writer"},
			}}}
		}, "\"on\" references unknown"},
		{"memory conflicts with agent memory", func(c *Config) {
			c.Agents[0].SemanticMemory = true
			c.Workflows = []WorkflowConfig{{Name: "w", Memory: true, Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "lead"},
			}}}
		}, "shared memory conflicts"},
		{"memory agent shared across two crews", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"researcher"}, Memory: true}}
			c.Workflows = []WorkflowConfig{{Name: "w", Memory: true, Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "researcher"},
			}}}
		}, "already participates in"},
		{"memory needs embeddings", func(c *Config) {
			c.Agents[0].Provider = "openai"
			c.Workflows = []WorkflowConfig{{Name: "w", Memory: true, Steps: []WorkflowStepConfig{
				{Name: "s", Agent: "lead"},
			}}}
		}, "\"embeddings\" block"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := orchestrationConfig()
			tc.mutate(c)
			err := c.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestBuildCreatesTeamsAndWorkflows(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "editorial", Leader: "lead", Members: []string{"researcher", "writer"}, Process: "sequential"},
	}
	c.Workflows = []WorkflowConfig{{
		Name: "pipeline",
		On:   "researcher",
		Steps: []WorkflowStepConfig{
			{Name: "research", Agent: "researcher", Prompt: "research {{input}}"},
			{Name: "write", Agent: "writer", Prompt: "write from {{research}}", DependsOn: []string{"research"},
				Condition: `{{research}} contains "provider"`},
		},
	}}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	tm := rt.Teams["editorial"]
	if tm == nil {
		t.Fatal("team not built")
	}
	if tm.Process != "sequential" {
		t.Fatalf("team process = %q", tm.Process)
	}
	if tm.Name != "editorial" || len(tm.Members) != 2 {
		t.Fatalf("team shape wrong: %+v", tm)
	}

	wf := rt.Workflows["pipeline"]
	if wf == nil {
		t.Fatal("workflow not built")
	}
	if len(wf.Steps) != 2 {
		t.Fatalf("workflow steps = %d", len(wf.Steps))
	}
	if wf.On != "researcher" {
		t.Fatalf("workflow on = %q, want researcher", wf.On)
	}
	if wf.Steps[1].Condition != `{{research}} contains "provider"` {
		t.Fatalf("write condition = %q", wf.Steps[1].Condition)
	}

	// The built workflow actually runs on the mock agents.
	res, err := wf.Run(t.Context(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "completed" {
		t.Fatalf("workflow status = %s (%s)", res.Status, res.Error)
	}
	if !strings.Contains(res.Output, "\"research\"") || !strings.Contains(res.Output, "\"write\"") {
		t.Fatalf("workflow output missing steps: %s", res.Output)
	}
}

func TestBuildSequentialTeamRunsWithoutLeaderCall(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "chain", Leader: "lead", Members: []string{"researcher", "writer"}, Process: "sequential"},
	}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	res, err := rt.Teams["chain"].Chat(t.Context(), "start")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "completed" {
		t.Fatalf("status = %s (%s)", res.Status, res.Error)
	}
	if res.Metadata["process"] != "sequential" {
		t.Fatalf("metadata = %+v", res.Metadata)
	}
}

func agentNamed(rt *Runtime, name string) *agent.Agent {
	for _, a := range rt.Agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}

func findTool(tools []*core.Tool, name string) *core.Tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	return nil
}

func TestTeamSharedMemory(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "editorial", Leader: "lead", Members: []string{"researcher", "writer"}, Process: "sequential", Memory: true},
	}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	lead := agentNamed(rt, "lead")
	researcher := agentNamed(rt, "researcher")
	writer := agentNamed(rt, "writer")
	if lead.SemanticMemory == nil ||
		lead.SemanticMemory != researcher.SemanticMemory ||
		lead.SemanticMemory != writer.SemanticMemory {
		t.Fatal("team memory must be one knowledge base shared by leader and members")
	}
	if lead.SemanticMemory.Collection != "ernest_team_editorial" {
		t.Fatalf("collection = %q", lead.SemanticMemory.Collection)
	}
	remember := findTool(researcher.Tools, "remember")
	recall := findTool(lead.Tools, "recall")
	if remember == nil || recall == nil {
		t.Fatal("remember/recall tools missing on shared-memory participants")
	}

	// A fact a member remembers is visible to the leader: crew-level
	// memory is one collection, not per-agent.
	tc := core.NewToolContext("researcher", "run_1")
	if _, err := remember.Run(context.Background(), tc, []byte(`{"text":"the api runs on port 9000"}`)); err != nil {
		t.Fatal(err)
	}
	out, err := recall.Run(context.Background(), core.NewToolContext("lead", "run_2"), []byte(`{"query":"api port"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "port 9000") {
		t.Fatalf("recall did not surface the member's memory: %s", data)
	}
}

func TestWorkflowSharedMemory(t *testing.T) {
	c := orchestrationConfig()
	c.Workflows = []WorkflowConfig{{
		Name:   "pipe",
		Memory: true,
		Steps: []WorkflowStepConfig{
			{Name: "research", Agent: "researcher"},
			{Name: "write", Agent: "writer", DependsOn: []string{"research"}},
		},
	}}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	researcher := agentNamed(rt, "researcher")
	writer := agentNamed(rt, "writer")
	if researcher.SemanticMemory == nil || researcher.SemanticMemory != writer.SemanticMemory {
		t.Fatal("workflow memory must be one knowledge base shared by every step's agent")
	}
	if researcher.SemanticMemory.Collection != "ernest_workflow_pipe" {
		t.Fatalf("collection = %q", researcher.SemanticMemory.Collection)
	}
	if findTool(researcher.Tools, "remember") == nil || findTool(writer.Tools, "recall") == nil {
		t.Fatal("remember/recall tools missing on workflow memory participants")
	}
}

func TestBuildTeamMaxParallel(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "crew", Leader: "lead", Members: []string{"researcher", "writer"}, MaxParallel: 2},
	}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	tm := rt.Teams["crew"]
	if tm == nil {
		t.Fatal("team not built")
	}
	if tm.MaxParallel != 2 {
		t.Fatalf("team maxParallel = %d, want 2", tm.MaxParallel)
	}
}

func TestBuildTeamArtifacts(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "crew", Leader: "lead", Members: []string{"researcher", "writer"}, Artifacts: true, ArtifactThreshold: 512},
		{Name: "plain", Leader: "lead", Members: []string{"researcher", "writer"}},
	}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	tm := rt.Teams["crew"]
	if tm == nil || tm.Artifacts == nil {
		t.Fatal("artifacts store not built")
	}
	if tm.ArtifactThreshold != 512 {
		t.Fatalf("threshold = %d, want 512", tm.ArtifactThreshold)
	}
	if rt.Teams["plain"].Artifacts != nil {
		t.Fatal("artifacts must default to off")
	}
}

func TestValidateReliabilityFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"unknown verifier", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Verifier: "ghost"}}
		}, "unknown verifier"},
		{"verifyMinScore out of range", func(c *Config) {
			c.Teams = []TeamConfig{{Name: "t", Leader: "lead", Members: []string{"writer"}, Verifier: "writer", VerifyMinScore: 1.5}}
		}, "within 0..1"},
		{"postgres without dsn", func(c *Config) {
			c.Store = StoreConfig{Type: "postgres"}
			c.Teams = nil
		}, `requires store.dsn`},
		{"negative maxCostCents", func(c *Config) {
			c.Agents[0].MaxCostCents = -1
		}, "maxCostCents must be >= 0"},
		{"invalid redact regex", func(c *Config) {
			c.Agents[0].Redact = []string{"([bad"}
		}, "redact pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := orchestrationConfig()
			tc.mutate(c)
			err := c.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestBuildTeamVerifier(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "crew", Leader: "lead", Members: []string{"researcher", "writer"}, Verifier: "researcher", VerifyMinScore: 0.8},
	}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	tm := rt.Teams["crew"]
	if tm == nil || tm.Verifier == nil {
		t.Fatal("verifier not built")
	}
	if tm.Verifier.Name != "researcher" {
		t.Fatalf("verifier = %q", tm.Verifier.Name)
	}
	if tm.VerifyMinScore != 0.8 {
		t.Fatalf("minScore = %f", tm.VerifyMinScore)
	}
}

func TestBuildAgentReliabilityFields(t *testing.T) {
	c := orchestrationConfig()
	c.Agents[0].SessionHistory = true
	c.Agents[0].MaxCostCents = 25
	c.Agents[0].Redact = []string{`secret-\d+`}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ag := agentNamed(rt, "lead")
	if ag == nil {
		t.Fatal("agent not built")
	}
	if !ag.SessionHistory || ag.MaxCostCents != 25 {
		t.Fatalf("fields not wired: history=%v cost=%f", ag.SessionHistory, ag.MaxCostCents)
	}
	if len(ag.RedactPatterns) != 1 {
		t.Fatalf("redact patterns = %v", ag.RedactPatterns)
	}
}

func TestBuildTeamSharedContext(t *testing.T) {
	c := orchestrationConfig()
	c.Teams = []TeamConfig{
		{Name: "crew", Leader: "lead", Members: []string{"researcher"}, SharedContext: true},
	}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	tm := rt.Teams["crew"]
	if tm == nil || tm.SharedContext == nil {
		t.Fatal("shared context not built")
	}
	found := 0
	for _, tl := range tm.Members[0].Tools {
		switch tl.Name {
		case "shared_write", "shared_read", "shared_list":
			found++
		}
	}
	if found != 3 {
		t.Fatalf("member shared tools = %d, want 3", found)
	}
}

func TestValidateAuth(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"required without keys", func(c *Config) {
			c.Auth.Required = true
		}, "needs at least one auth.apiKeys"},
		{"empty key", func(c *Config) {
			c.Auth.APIKeys = []APIKey{{Key: "", User: "u"}}
		}, "key is required"},
		{"bad env indirection", func(c *Config) {
			c.Auth.APIKeys = []APIKey{{Key: "env:", User: "u"}}
		}, "needs a variable name"},
		{"missing user", func(c *Config) {
			c.Auth.APIKeys = []APIKey{{Key: "sk-x", User: ""}}
		}, "user is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := orchestrationConfig()
			tc.mutate(c)
			err := c.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestBuildResolvesAuthEnvKeys(t *testing.T) {
	t.Setenv("ERNEST_KEY_ACME", "sk-acme-secret")
	c := orchestrationConfig()
	c.Auth = AuthConfig{Required: true, APIKeys: []APIKey{
		{Key: "env:ERNEST_KEY_ACME", User: "acme"},
		{Key: "sk-literal", User: "local"},
	}}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	if rt.Auth == nil || rt.Auth["sk-acme-secret"] != "acme" || rt.Auth["sk-literal"] != "local" {
		t.Fatalf("rt.Auth = %+v", rt.Auth)
	}
	// The unresolved indirection must never appear as a key itself.
	if _, exists := rt.Auth["env:ERNEST_KEY_ACME"]; exists {
		t.Fatal("env: indirection leaked into resolved keys")
	}
}

func TestBuildFailsOnUnsetAuthEnv(t *testing.T) {
	c := orchestrationConfig()
	c.Auth = AuthConfig{Required: true, APIKeys: []APIKey{{Key: "env:DEFINITELY_UNSET_VAR_XYZ", User: "u"}}}
	if _, err := c.Build(nil); err == nil || !strings.Contains(err.Error(), "resolved to empty") {
		t.Fatalf("err = %v, want empty-resolution error", err)
	}
}

func TestBuildAgentToolsOnly(t *testing.T) {
	c := orchestrationConfig()
	c.Agents[0].ToolsOnly = []string{"calculator"}
	rt, err := c.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ag := agentNamed(rt, "lead")
	if len(ag.ToolsOnly) != 1 || ag.ToolsOnly[0] != "calculator" {
		t.Fatalf("toolsOnly not wired: %v", ag.ToolsOnly)
	}
}
