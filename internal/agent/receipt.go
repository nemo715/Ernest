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
	}
	var violations []string

	tok := 0
	if r.usage != nil {
		tok = r.usage.InputTokens + r.usage.OutputTokens
	}
	cost := r.costCents()

	// Budget facts.
	if r.agent.MaxTotalTokens > 0 && tok > r.agent.MaxTotalTokens {
		violations = append(violations, fmt.Sprintf("budgetHeld: tokens %d exceeded cap %d", tok, r.agent.MaxTotalTokens))
	}
	if r.agent.MaxCostCents > 0 && cost > r.agent.MaxCostCents {
		violations = append(violations, fmt.Sprintf("budgetHeld: cost %.4f cents exceeded cap %.4f", cost, r.agent.MaxCostCents))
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
		if c.Blocked {
			if c.Reason == "no_sandbox" {
				checks[core.CheckSandboxed] = false
				violations = append(violations, "sandboxed: "+c.Name+" ran without a configured sandbox")
			}
			continue
		}
		if isSandboxTool(c.Name) && r.agent.ToolSandbox == "" {
			checks[core.CheckSandboxed] = false
			violations = append(violations, "sandboxed: "+c.Name+" has no sandbox to contain it")
		}
		// Approval-gated execution requires a recorded decision for
		// the call's approval id (true here by construction; if that
		// ever changes, this attests it instead of assuming).
		if c.ApprovalID != "" {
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
	rc.Hash = core.ReceiptHash(*rc)
	return rc
}
