package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/llm"
	"github.com/nemo715/Ernest/internal/storage"
)

func verifyAgent(t *testing.T, script []llm.MockTurn) *Agent {
	t.Helper()
	a := New("verified", llm.NewMock(llm.MockConfig{Script: script}))
	a.Store = storage.NewInMemoryStore()
	a.Tools = []*core.Tool{core.Calculator}
	return a
}

// runToolSession drives one tool-using run with a real session id so
// the durable log can be verified afterwards.
func runToolSession(t *testing.T, a *Agent) (string, *core.RunResult) {
	t.Helper()
	res, err := a.Chat(context.Background(), "compute 2+2",
		RunOptions{SessionID: "sess-verify", SkipMemory: false})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted && res.Status != core.RunStatusAwaitingApproval {
		t.Fatalf("status = %s (%s)", res.Status, res.Error)
	}
	return "sess-verify", res
}

func TestVerifyCleanToolSessionPasses(t *testing.T) {
	a := verifyAgent(t, []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "v1", Name: "calculator", Arguments: []byte(`{"expression":"2+2"}`)}}, FinishReason: "tool_calls"},
		{Content: "4", FinishReason: "stop"},
	})
	sid, _ := runToolSession(t, a)

	rp, err := a.VerifySession(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if !rp.Pass {
		t.Fatalf("clean session must pass; violations=%v", rp.Violations)
	}
	for _, c := range []string{CheckToolResultsPaired, CheckCacheConsistent, CheckPolicyConsistent, CheckNoSilentLeftovers} {
		if !rp.Checks[c] {
			t.Fatalf("check %s = false", c)
		}
	}
	if rp.Facts.ToolCalls != 1 || rp.Facts.Results != 1 {
		t.Fatalf("facts = %+v", rp.Facts)
	}
}

func TestVerifyDetectsTamperedCache(t *testing.T) {
	a := verifyAgent(t, []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "v1", Name: "calculator", Arguments: []byte(`{"expression":"2+2"}`)}}, FinishReason: "tool_calls"},
		{Content: "4", FinishReason: "stop"},
	})
	sid, _ := runToolSession(t, a)

	// Tamper with the cached execution of the result.
	mem, _ := a.memory(&RunOptions{SessionID: sid})
	sess, _ := mem.Session(context.Background())
	sess.ToolCache["v1"] = json.RawMessage(`{"result": 999}`)
	_ = a.Store.Save(context.Background(), sess)

	rp, err := a.VerifySession(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if rp.Pass {
		t.Fatal("tampered cache must fail verification")
	}
	found := false
	for _, v := range rp.Violations {
		if strings.Contains(v, "differs from its cached execution") {
			found = true
		}
	}
	if !found {
		t.Fatalf("tamper violation missing: %v", rp.Violations)
	}
}

func TestVerifyFlagsPolicyDrift(t *testing.T) {
	a := verifyAgent(t, []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "v1", Name: "calculator", Arguments: []byte(`{"expression":"2+2"}`)}}, FinishReason: "tool_calls"},
		{Content: "4", FinishReason: "stop"},
	})
	sid, _ := runToolSession(t, a)

	// The guard was silently loosened after the run: policy drift.
	a.ToolsOnly = []string{"http_fetch"}

	rp, err := a.VerifySession(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if rp.Pass || rp.Checks[CheckPolicyConsistent] {
		t.Fatalf("policy drift must be flagged: %+v", rp)
	}
}

func TestVerifyRejectsUnknownSession(t *testing.T) {
	a := verifyAgent(t, nil)
	if _, err := a.VerifySession(context.Background(), "nope"); err == nil {
		t.Fatal("unknown session must error")
	}
}

func TestFitContextBudgetTrimsAndKeepsPairing(t *testing.T) {
	big := strings.Repeat("x", 800)
	history := []core.Message{
		core.NewUserMessage(big),
		{Role: core.RoleAssistant, Content: "", ToolCalls: []core.ToolCall{{ID: "t1", Name: "calc"}}},
		core.NewToolMessage("r1", "calc", json.RawMessage(`{"ok":true}`)),
		core.NewAssistantMessage("answer one", nil),
		core.NewUserMessage("small final question"),
	}
	out, dropped := fitContextBudget(history, 120) // far below the big first turn
	if dropped == 0 {
		t.Fatal("expected trimming to occur")
	}
	// Pairing invariant after trim: every assistant call still answered.
	for _, m := range out {
		for _, tc := range m.ToolCalls {
			answered := false
			for _, r := range out {
				if r.Role == core.RoleTool && r.ToolCallID == tc.ID {
					answered = true
				}
			}
			if !answered {
				t.Fatalf("trim broke pairing for %s", tc.ID)
			}
		}
	}
	est := 0
	for _, m := range out {
		est += estimateTokens(m)
	}
	if est > 400+estimateTokens(core.Message{}) {
		t.Fatalf("budget not honored: estimated %d", est)
	}
}
