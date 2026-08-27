package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nemo715/Ernest/internal/core"
)

// Session integrity: the machine-checked answer to "what actually
// happened here?". A stored session is a protocol log; these checks
// prove the log itself is coherent — every tool call answered, every
// result matching its cached execution, every execution consistent
// with the CURRENT policy (drift detection for loosened guards), and
// terminal state free of silent leftovers.

// IntegrityReport is the outcome of VerifySession.
type IntegrityReport struct {
	SessionID string          `json:"sessionId"`
	Pass      bool            `json:"pass"`
	Checks    map[string]bool `json:"checks"`
	// Violations is empty on pass; each entry names the check and the
	// concrete fact that broke it.
	Violations []string       `json:"violations,omitempty"`
	Facts      IntegrityFacts `json:"facts"`
}

// IntegrityFacts are the raw counts the checks were derived from.
type IntegrityFacts struct {
	Messages  int `json:"messages"`
	ToolCalls int `json:"toolCalls"`
	Results   int `json:"toolResults"`
	Blocked   int `json:"blockedAttempts"`
	Pending   int `json:"pendingApprovals"`
}

const (
	CheckToolResultsPaired = "toolResultsPaired" // every assistant tool_call has its result message(s)
	CheckCacheConsistent   = "cacheConsistent"   // executed results match ToolCache entries
	CheckPolicyConsistent  = "policyConsistent"  // executed calls satisfy the agent's current policy
	CheckNoSilentLeftovers = "noSilentLeftovers" // completed sessions carry no unresolved pending state
)

// mayExecute reflects the live policy for one tool (same rules the run
// loop enforces in executeOne).
func (a *Agent) mayExecute(name string) bool {
	for _, d := range a.DenyTools {
		if d == name {
			return false
		}
	}
	if len(a.ToolsOnly) > 0 {
		for _, t := range a.ToolsOnly {
			if t == name {
				return true
			}
		}
		return false
	}
	return true
}

// blockReason reports whether a tool-result content is an ernest
// policy block (never executed).
func blockReason(content string) string {
	var probe struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(content), &probe) == nil && probe.Error != "" {
		switch {
		case contains(probe.Error, "denied by agent policy"):
			return "deny_list"
		case contains(probe.Error, "outside this agent's contract"):
			return "contract_allowlist"
		case contains(probe.Error, "rejected by human"):
			return "rejected_by_human"
		}
	}
	return ""
}

func contains(haystack, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

// VerifySession proves a stored session's internal coherence against
// the live agent configuration — no model call, pure durable facts:
//
//  1. pairing: every assistant tool_call id has a following tool
//     result message, or sits deliberately in pending state;
//  2. cache: every executed result equals its ToolCache entry
//     (tampering with recorded results breaks this);
//  3. policy drift: any executed call disallowed by the *current*
//     DenyTools/ToolsOnly policy is reported — detects silent guard
//     loosening after the fact;
//  4. terminal coherence: completed sessions carry no unresolved
//     pending calls without approvals.
func (a *Agent) VerifySession(ctx context.Context, sessionID string) (*IntegrityReport, error) {
	rp := &IntegrityReport{
		SessionID: sessionID,
		Checks: map[string]bool{
			CheckToolResultsPaired: true,
			CheckCacheConsistent:   true,
			CheckPolicyConsistent:  true,
			CheckNoSilentLeftovers: true,
		},
	}
	mem, err := a.memory(&RunOptions{SessionID: sessionID})
	if err != nil {
		return nil, err
	}
	sess, err := mem.Session(ctx)
	if err != nil {
		return nil, err
	}
	rp.Facts.Messages = len(sess.Messages)
	if rp.Facts.Messages == 0 && len(sess.PendingCalls) == 0 {
		return nil, core.NewError(core.KindAgent, "no such session: "+sessionID)
	}
	rp.Facts.Pending = len(sess.PendingApprovals)

	pendingCallIDs := map[string]bool{}
	for _, pc := range sess.PendingCalls {
		pendingCallIDs[pc.Call.ID] = true
	}
	violate := func(check, format string, args ...any) {
		rp.Checks[check] = false
		rp.Violations = append(rp.Violations,
			fmt.Sprintf(check+": "+format, args...))
	}

	callName := map[string]string{}  // call id -> tool name
	resultFor := map[string]string{} // call id -> tool-result content
	for i := range sess.Messages {
		m := sess.Messages[i]
		switch m.Role {
		case core.RoleAssistant:
			for _, tc := range m.ToolCalls {
				rp.Facts.ToolCalls++
				callName[tc.ID] = tc.Name
			}
		case core.RoleTool:
			rp.Facts.Results++
			if m.ToolCallID == "" {
				continue
			}
			resultFor[m.ToolCallID] = m.Content
			if _, ok := callName[m.ToolCallID]; !ok && !pendingCallIDs[m.ToolCallID] {
				// A result whose call was never announced upstream.
				rp.Facts.Blocked++
			}
		}
	}

	// 1) Pairing.
	for id, name := range callName {
		if _, ok := resultFor[id]; ok || pendingCallIDs[id] {
			continue
		}
		violate(CheckToolResultsPaired, "assistant call %q (%s) never received a result", id, name)
	}

	// 2+3) Cache consistency and current-policy drift per executed call.
	for id, content := range resultFor {
		name := callName[id]
		if name == "" {
			continue
		}
		reason := blockReason(content)
		if reason != "" {
			rp.Facts.Blocked++
			continue // policy blocks satisfy pairing without cache entries
		}
		cached, inCache := sess.ToolCache[id]
		if !inCache {
			violate(CheckCacheConsistent, "result %q (%s) has no ToolCache entry", id, name)
			continue
		}
		if norm(cached) != norm(json.RawMessage(content)) {
			violate(CheckCacheConsistent, "result %q (%s) differs from its cached execution", id, name)
		}
		if !a.mayExecute(name) {
			violate(CheckPolicyConsistent, "%s executed earlier but is disallowed by the current policy", name)
		}
	}

	// 4) Terminal coherence.
	if len(sess.PendingCalls) > 0 && len(sess.PendingApprovals) == 0 {
		violate(CheckNoSilentLeftovers, "%d pending calls with no outstanding approvals", len(sess.PendingCalls))
	}

	rp.Pass = true
	for _, ok := range rp.Checks {
		if !ok {
			rp.Pass = false
		}
	}
	return rp, nil
}

func norm(raw json.RawMessage) string { return string(raw) }
