package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/llm"
	"github.com/nemo715/Ernest/internal/storage"
)

func receiptAgent(t *testing.T, script []llm.MockTurn) *Agent {
	t.Helper()
	a := New("receipted", llm.NewMock(llm.MockConfig{Script: script}))
	a.Store = storage.NewInMemoryStore()
	return a
}

func TestReceiptAttachedOnCleanRun(t *testing.T) {
	call := core.ToolCall{ID: "c1", Name: "calculator", Arguments: []byte(`{"expression":"17*23"}`)}
	a := receiptAgent(t, []llm.MockTurn{
		{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
		{Content: "391", FinishReason: "stop"},
	})
	a.Tools = []*core.Tool{core.Calculator}

	res, err := a.Chat(context.Background(), "compute", RunOptions{SkipMemory: true})
	if err != nil {
		t.Fatal(err)
	}
	rc := res.Receipt
	if rc == nil {
		t.Fatal("no receipt on run result")
	}
	for _, name := range []string{core.CheckBudgetHeld, core.CheckApprovalsOK, core.CheckSandboxed, core.CheckAllowlistOK, core.CheckDenyListOK} {
		if !rc.Checks[name] {
			t.Fatalf("check %s = false (violations: %v)", name, rc.Violations)
		}
	}
	if len(rc.Calls) != 1 || rc.Calls[0].Name != "calculator" || rc.Calls[0].Blocked {
		t.Fatalf("calls = %+v", rc.Calls)
	}
	if rc.Hash == "" || len(rc.Hash) < 10 {
		t.Fatalf("hash missing: %q", rc.Hash)
	}
}

func TestReceiptContractBlocksOutsideTool(t *testing.T) {
	call := core.ToolCall{ID: "c1", Name: "http_fetch", Arguments: []byte(`{"url":"https://example.com"}`)}
	a := receiptAgent(t, []llm.MockTurn{
		{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
		{Content: "adapted answer", FinishReason: "stop"},
	})
	a.Tools = []*core.Tool{core.Calculator, core.HTTPFetch}
	a.ToolsOnly = []string{"calculator"} // contract: fetch is not allowed

	res, err := a.Chat(context.Background(), "go", RunOptions{SkipMemory: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && strings.Contains(m.Content, "outside this agent's contract") {
			found = true
		}
	}
	if !found {
		t.Fatalf("contract block message missing: %+v", res.Messages)
	}
	if !res.Receipt.Checks[core.CheckAllowlistOK] {
		t.Fatalf("allowlistOk should hold when blocked calls never executed; violations=%v", res.Receipt.Violations)
	}
	blocked := false
	for _, c := range res.Receipt.Calls {
		if c.Name == "http_fetch" && c.Blocked && c.Reason == "contract_allowlist" {
			blocked = true
		}
	}
	if !blocked {
		t.Fatalf("blocked fact not recorded: %+v", res.Receipt.Calls)
	}
}

func TestReceiptDenyListRecordsBlock(t *testing.T) {
	call := core.ToolCall{ID: "c1", Name: "web_search", Arguments: []byte(`{"query":"x"}`)}
	a := receiptAgent(t, []llm.MockTurn{
		{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
		{Content: "done without search", FinishReason: "stop"},
	})
	a.Tools = []*core.Tool{core.WebSearch}
	a.DenyTools = []string{"web_search"}

	res, err := a.Chat(context.Background(), "search", RunOptions{SkipMemory: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Receipt.Checks[core.CheckDenyListOK] {
		t.Fatalf("denyListOk violated: %v", res.Receipt.Violations)
	}
	blocked := false
	for _, c := range res.Receipt.Calls {
		if c.Name == "web_search" && c.Blocked && c.Reason == "deny_list" {
			blocked = true
		}
	}
	if !blocked {
		t.Fatal("deny block not in receipt facts")
	}
}

func TestReceiptBudgetViolationRecorded(t *testing.T) {
	a := receiptAgent(t, []llm.MockTurn{
		{Content: "expensive answer", FinishReason: "stop",
			Usage: &core.Usage{InputTokens: 1000, OutputTokens: 5000}},
	})
	a.MaxTotalTokens = 100 // far below the scripted usage

	res, _ := a.Chat(context.Background(), "hi", RunOptions{SkipMemory: true})
	// The budget guard fails the run mid-loop; either way the receipt
	// must attest the violation.
	var violated bool
	if res.Receipt != nil && !res.Receipt.Checks[core.CheckBudgetHeld] {
		violated = true
		for _, v := range res.Receipt.Violations {
			if strings.Contains(v, "budgetHeld") {
				return // found the attested violation
			}
		}
	}
	if res.Error != "" && strings.Contains(res.Error, "budget exceeded") {
		return // pre-loop guard caught it before any receipt-worthy spend
	}
	_ = violated
	t.Fatalf("budget violation neither failed the run nor appears in receipt: status=%s err=%q rc=%+v",
		res.Status, res.Error, res.Receipt)
}
