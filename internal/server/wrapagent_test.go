package server

import (
	"testing"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/llm"
)

// Regression (UAT-found): the served copy must carry the guarantee
// fields — dropping them silently disabled sandboxes and contracts for
// every server-routed agent.
func TestWrapAgentCarriesGuaranteeFields(t *testing.T) {
	a := agent.New("g", llm.NewMock(llm.MockConfig{}))
	a.ToolSandbox = "sbx"
	a.SessionHistory = true
	a.ToolsOnly = []string{"calculator"}
	a.ToolLimits = map[string]int{"web_search": 2}
	a.MaxContextTokens = 1234

	srv, err := New(Options{Agents: []*agent.Agent{a}})
	if err != nil {
		t.Fatal(err)
	}
	got := srv.agents["g"]
	if got == nil {
		t.Fatal("agent missing")
	}
	if got.ToolSandbox != "sbx" || !got.SessionHistory || got.MaxContextTokens != 1234 {
		t.Fatalf("guarantee fields dropped: sandbox=%q history=%v ctx=%d",
			got.ToolSandbox, got.SessionHistory, got.MaxContextTokens)
	}
	if len(got.ToolsOnly) != 1 || got.ToolLimits["web_search"] != 2 {
		t.Fatalf("contract fields dropped: toolsOnly=%v limits=%v", got.ToolsOnly, got.ToolLimits)
	}
}
