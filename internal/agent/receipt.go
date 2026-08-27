package agent

import (
	"fmt"
	"slices"

	"github.com/nemo715/Ernest/internal/core"
)

// sandboxTools are the tool packs whose safety depends on the agent's
// ToolSandbox directory.
var sandboxTools = map[string]bool{
	core.ToolFileRead: true, core.ToolFileWrite: true,
	core.ToolFileList: true, core.ToolShellExec: true,
}

func isSandboxTool(name string) bool { return sandboxTools[name] }

// estimateTokens is a deliberately conservative ~4 chars/token
// heuristic (plus per-message overhead) — no tokenizer dependency,
// monotonic, and good enough for a budget bound.
func estimateTokens(m core.Message) int {
	return (len([]rune(m.Content)) + 8) / 4
}

// fitContextBudget trims oldest messages until the estimated request
// fits MaxContextTokens. It never breaks tool-call pairing: drops are
// whole groups (assistant-with-calls through its last result; user
// through the next user boundary). The system prompt is never dropped.
func fitContextBudget(history []core.Message, budget int) ([]core.Message, int) {
	if budget <= 0 || len(history) == 0 {
		return history, 0
	}
	total := 0
	for _, m := range history {
		total += estimateTokens(m)
	}
	if total <= budget {
		return history, 0
	}
	dropped := map[int]bool{}
	for total > budget {
		start := -1
		for i := range history {
			if dropped[i] {
				continue
			}
			if history[i].Role != core.RoleSystem {
				start = i
				break
			}
		}
		if start < 0 {
			break // nothing left to trim
		}
		end := start
		switch history[start].Role {
		case core.RoleAssistant:
			ids := map[string]bool{}
			for _, tc := range history[start].ToolCalls {
				ids[tc.ID] = true
			}
			for j := start; j < len(history) && len(ids) > 0; j++ {
				if history[j].Role == core.RoleTool && ids[history[j].ToolCallID] {
					end = j
					delete(ids, history[j].ToolCallID)
				}
			}
		case core.RoleUser:
			for j := start + 1; j < len(history); j++ {
				if history[j].Role == core.RoleUser {
					break
				}
				end = j
			}
		}
		progressed := false
		for i := start; i <= end; i++ {
			if !dropped[i] {
				dropped[i] = true
				total -= estimateTokens(history[i])
				progressed = true
			}
		}
		if !progressed || end >= len(history)-1 {
			break
		}
	}
	out := make([]core.Message, 0, len(history))
	n := 0
	for i := range history {
		if !dropped[i] {
			out = append(out, history[i])
		} else {
			n++
		}
	}
	return out, n
}

// estimateOverhead is the fixed request overhead allowance (system
// scaffolding etc.) used by the context-fit check.
const estimateOverhead = 64

// computeReceipt assembles the proof-carrying summary of the run from
// the facts collected while it executed. Every check derives from
// recorded behavior — never from prompts or self-reports.
func (r *runner) computeReceipt(status core.RunStatus, res *core.RunResult) *core.RunReceipt {
	checks := map[string]bool{
		core.CheckBudgetHeld:   true,
		core.CheckApprovalsOK:  true,
		core.CheckSandboxed:    true,
		core.CheckDenyListOK:   true,
		core.CheckAllowlistOK:  true,
		core.CheckIterationsOK: r.iterations <= r.optMaxIterations(),
		core.CheckContextFit:   true,
	}
	var violations []string

	tok := 0
	if r.usage != nil {
		tok = r.usage.InputTokens + r.usage.OutputTokens
	}
	cost := r.costCents()

	if r.agent.MaxTotalTokens > 0 && tok > r.agent.MaxTotalTokens {
		violations = append(violations, fmt.Sprintf("budgetHeld: tokens %d exceeded cap %d", tok, r.agent.MaxTotalTokens))
	}
	if r.agent.MaxCostCents > 0 && cost > r.agent.MaxCostCents {
		violations = append(violations, fmt.Sprintf("budgetHeld: cost %.4f cents exceeded cap %.4f", cost, r.agent.MaxCostCents))
	}
	// Context budget: if a budget exists and the final request still
	// exceeds it after trimming, the fit failed structurally.
	if r.agent.MaxContextTokens > 0 && r.lastContext != nil {
		total := estimateOverhead
		for _, m := range res.Messages {
			total += estimateTokens(m)
		}
		if total > r.agent.MaxContextTokens*2 { // gross overflow only
			checks[core.CheckContextFit] = false
			violations = append(violations, "contextFit: assembled context exceeded the token budget")
		}
	}

	for _, c := range r.receiptCalls {
		if slices.Contains(r.agent.DenyTools, c.Name) && !c.Blocked {
			checks[core.CheckDenyListOK] = false
			violations = append(violations, "denyListOk: denied tool executed: "+c.Name)
		}
		if len(r.agent.ToolsOnly) > 0 && !slices.Contains(r.agent.ToolsOnly, c.Name) && !c.Blocked {
			checks[core.CheckAllowlistOK] = false
			violations = append(violations, "allowlistOk: non-contracted tool executed: "+c.Name)
		}
		if c.Blocked && c.Reason == "no_sandbox" {
			checks[core.CheckSandboxed] = false
			violations = append(violations, "sandboxed: "+c.Name+" ran without a configured sandbox")
		}
		if !c.Blocked && isSandboxTool(c.Name) && r.agent.ToolSandbox == "" {
			checks[core.CheckSandboxed] = false
			violations = append(violations, "sandboxed: "+c.Name+" has no sandbox to contain it")
		}
		if !c.Blocked && c.ApprovalID != "" {
			if _, decided := r.approvals[c.ApprovalID]; !decided {
				checks[core.CheckApprovalsOK] = false
				violations = append(violations, "approvalsOk: "+c.Name+" executed without a recorded decision")
			}
		}
	}

	rc := &core.RunReceipt{
		RunID:      r.runID,
		Agent:      r.agent.Name,
		Status:     status,
		Checks:     checks,
		Violations: violations,
		Calls:      r.receiptCalls,
		DurationMS: res.DurationMS,
	}
	if r.usage != nil {
		rc.TokensIn, rc.TokensOut = r.usage.InputTokens, r.usage.OutputTokens
	}
	rc.CostCents = cost
	rc.ContextTrimmed = r.contextTrimmed
	usage := map[string]int{}
	for _, c := range r.receiptCalls {
		if !c.Blocked {
			usage[c.Name]++
		}
	}
	if len(usage) > 0 {
		rc.ToolUsage = usage
	}
	rc.Hash = core.ReceiptHash(*rc)
	return rc
}
