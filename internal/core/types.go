// Package core defines the fundamental types shared across ernest:
// messages, tool calls, run events, errors and the JSON schema engine.
package core

import (
	"encoding/json"
	"strings"
	"time"
)

// Role identifies who produced a message.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ContentPart is a single typed fragment of a message.
// Only one of Text, ToolCall or ToolResult is set.
type ContentPart struct {
	Type       string      `json:"type"` // "text" | "tool_call" | "tool_result"
	Text       string      `json:"text,omitempty"`
	ToolCall   *ToolCall   `json:"toolCall,omitempty"`
	ToolResult *ToolResult `json:"toolResult,omitempty"`
}

// ToolCall is a request by the model to execute a tool.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"` // raw JSON object
}

// ToolResult is the outcome of a tool execution.
type ToolResult struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Content          json.RawMessage `json:"content"`         // JSON-encoded result
	Error            string          `json:"error,omitempty"` // set when the tool failed
	ApprovalRequired bool            `json:"approvalRequired,omitempty"`
}

// Message is a single turn in a conversation.
type Message struct {
	Role       Role          `json:"role"`
	Content    string        `json:"content,omitempty"`
	Parts      []ContentPart `json:"parts,omitempty"`
	ToolCalls  []ToolCall    `json:"toolCalls,omitempty"`
	Name       string        `json:"name,omitempty"`       // tool name for role=tool
	ToolCallID string        `json:"toolCallID,omitempty"` // tool call id for role=tool
	CreatedAt  time.Time     `json:"createdAt"`
}

// Text returns the plain-text content of the message.
func (m *Message) Text() string {
	if m.Content != "" {
		return m.Content
	}
	var sb []byte
	for _, p := range m.Parts {
		if p.Type == "text" {
			sb = append(sb, p.Text...)
		}
	}
	return string(sb)
}

// HasToolCalls reports whether the message contains tool calls.
func (m *Message) HasToolCalls() bool { return len(m.ToolCalls) > 0 }

// NewUserMessage builds a user message.
func NewUserMessage(content string) Message {
	return Message{Role: RoleUser, Content: content, CreatedAt: time.Now().UTC()}
}

// NewAssistantMessage builds an assistant message (optionally with tool calls).
func NewAssistantMessage(content string, calls []ToolCall) Message {
	return Message{Role: RoleAssistant, Content: content, ToolCalls: calls, CreatedAt: time.Now().UTC()}
}

// NewToolMessage builds a tool result message. id is the tool call id
// being answered; name is the tool's name.
func NewToolMessage(id, name string, content json.RawMessage) Message {
	return Message{Role: RoleTool, Name: name, ToolCallID: id, Content: string(content), CreatedAt: time.Now().UTC()}
}

// MessageFromJSON decodes a message (used by HTTP clients and persistence).
func MessageFromJSON(data []byte) (Message, error) {
	var m Message
	err := json.Unmarshal(data, &m)
	return m, err
}

// RunStatus describes the terminal state of a run.
type RunStatus string

const (
	RunStatusCompleted        RunStatus = "completed"
	RunStatusFailed           RunStatus = "failed"
	RunStatusInterrupted      RunStatus = "interrupted"       // cancelled or error
	RunStatusAwaitingApproval RunStatus = "awaiting_approval" // HITL pause
)

// RunResult is the outcome of an agent/team/workflow run.
type RunResult struct {
	RunID      string            `json:"runId"`
	Status     RunStatus         `json:"status"`
	Output     string            `json:"output"`
	Messages   []Message         `json:"messages"`
	Approvals  []ApprovalRequest `json:"approvals,omitempty"`
	Usage      *Usage            `json:"usage,omitempty"`
	Error      string            `json:"error,omitempty"`
	DurationMS int64             `json:"durationMs"`
	Context    *RunContext       `json:"context,omitempty"` // what the model actually saw
	Metadata   map[string]any    `json:"metadata,omitempty"`
	// Receipt is the proof-carrying summary attached to every terminal
	// run: machine-checkable guarantees (budget, approvals, sandbox,
	// allowlist) bound to a content hash. Empty when the run has no
	// facts to attest (never started).
	Receipt *RunReceipt `json:"receipt,omitempty"`
}

// ReceiptCall records one tool invocation attempt as a receipt fact:
// what was called and whether it executed or was blocked by policy
// (deny-list, contract allowlist, missing approval).
type ReceiptCall struct {
	Name       string          `json:"name"`
	Args       json.RawMessage `json:"args,omitempty"`
	Blocked    bool            `json:"blocked,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	ApprovalID string          `json:"approvalId,omitempty"`
}

// Check names used in RunReceipt.Checks. All are expected true; a
// false value is a policy violation observed during the run.
const (
	CheckBudgetHeld   = "budgetHeld"   // spend/token caps were respected
	CheckApprovalsOK  = "approvalsOk"  // gated tools ran only with recorded decisions
	CheckSandboxed    = "sandboxed"    // file/shell access stayed inside the sandbox
	CheckAllowlistOK  = "allowlistOk"  // only contracted (toolsOnly) tools ran
	CheckDenyListOK   = "denyListOk"   // denied tools never executed
	CheckIterationsOK = "iterationsOk" // loop stayed within maxIterations
	// CheckContextFit attests the assembled context honored the
	// MaxContextTokens budget (oldest turns trimmed to fit).
	CheckContextFit = "contextFit"
)

// RunReceipt is the guarantee block of one run. Checks derive from
// facts collected while the run executed (not from prompts), and Hash
// binds them to the run identity so logs cannot be silently edited.
type RunReceipt struct {
	RunID      string          `json:"runId"`
	Agent      string          `json:"agent"`
	Status     RunStatus       `json:"status"`
	Checks     map[string]bool `json:"checks"`
	Violations []string        `json:"violations,omitempty"`
	Calls      []ReceiptCall   `json:"calls,omitempty"`
	TokensIn   int             `json:"tokensIn,omitempty"`
	TokensOut  int             `json:"tokensOut,omitempty"`
	CostCents  float64         `json:"costCents,omitempty"`
	DurationMS int64           `json:"durationMs,omitempty"`
	// ContextTrimmed counts messages dropped to fit the context budget
	// (0 when no budget is set or nothing needed trimming).
	ContextTrimmed int `json:"contextTrimmed,omitempty"`
	// ToolUsage is the per-tool executed-call attribution (the budget
	// grid's counterparty: limits declared, usage attested).
	ToolUsage map[string]int `json:"toolUsage,omitempty"`
	Hash      string         `json:"hash"` // sha256 over the canonical fields above
}

// RunContext is the context assembled for a run: the system prompt the
// model saw (instructions + retrieved knowledge) and how much history
// was sent. It is persisted in the run trace so a run can be audited
// exactly ("what did the agent know?") and asserted in evals via
// expect.contextContains.
type RunContext struct {
	SystemPrompt string   `json:"systemPrompt,omitempty"` // instructions + knowledge block
	Knowledge    []string `json:"knowledge,omitempty"`    // retrieved chunk texts
	HistorySent  int      `json:"historySent"`            // messages in the request (post-trim)
	HistoryTotal int      `json:"historyTotal"`           // messages in the session before trim
}

// Usage tracks token consumption when the provider reports it.
type Usage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

// ApprovalRequest is an in-flight human-in-the-loop request.
type ApprovalRequest struct {
	ID         string         `json:"id"`
	RunID      string         `json:"runId"`
	AgentName  string         `json:"agentName"`
	Action     string         `json:"action"`  // e.g. "send_email"
	Summary    string         `json:"summary"` // human-readable description
	Context    map[string]any `json:"context,omitempty"`
	Status     string         `json:"status"` // pending | approved | rejected
	Note       string         `json:"note,omitempty"`
	CreatedAt  time.Time      `json:"createdAt"`
	ResolvedAt *time.Time     `json:"resolvedAt,omitempty"`
	// Risk ranks the blast radius so review queues can triage:
	// critical (shell/irreversible) > high (writes) > medium
	// (browser/network) > low.
	Risk string `json:"risk,omitempty"`
}

// ApprovalRisk classifies the blast radius of an approval-gated action.
// Review queues under load fail by coverage collapse, not bad judgment;
// risk-ordered queues recover most of the lost coverage (arXiv:2608.06949).
func ApprovalRisk(action, toolName string) string {
	name := strings.ToLower(toolName)
	if name == "" {
		name = strings.ToLower(action)
	}
	switch {
	case strings.Contains(name, "shell"), strings.Contains(name, "exec"),
		strings.Contains(name, "delete"), strings.Contains(name, "send"), strings.Contains(name, "pay"):
		return "critical"
	case strings.Contains(name, "write"), strings.Contains(name, "post"), strings.Contains(name, "update"):
		return "high"
	case strings.Contains(name, "browser"), strings.Contains(name, "navigate"),
		strings.Contains(name, "click"), strings.Contains(name, "type"),
		strings.Contains(name, "fetch"), strings.Contains(name, "search"):
		return "medium"
	default:
		return "low"
	}
}

// ApprovalDecision is submitted when resuming an interrupted run.
type ApprovalDecision struct {
	ApprovalID string `json:"approvalId"`
	Approved   bool   `json:"approved"`
	Note       string `json:"note,omitempty"`
}
