package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ReceiptHash binds a run's guarantee block to its identity: sha256
// over a canonical JSON projection of the receipt (every field except
// the hash itself). The caller passes the receipt with Hash empty; the
// returned hex digest becomes receipt.Hash.
func ReceiptHash(r RunReceipt) string {
	r.Hash = ""
	type canon struct {
		RunID          string          `json:"runId"`
		Agent          string          `json:"agent"`
		Status         RunStatus       `json:"status"`
		Checks         map[string]bool `json:"checks"`
		Violations     []string        `json:"violations,omitempty"`
		Calls          []ReceiptCall   `json:"calls,omitempty"`
		TokensIn       int             `json:"tokensIn,omitempty"`
		TokensOut      int             `json:"tokensOut,omitempty"`
		CostCents      float64         `json:"costCents,omitempty"`
		DurationMS     int64           `json:"durationMs,omitempty"`
		ContextTrimmed int             `json:"contextTrimmed,omitempty"`
		ToolUsage      map[string]int  `json:"toolUsage,omitempty"`
	}
	data, err := json.Marshal(canon{
		RunID: r.RunID, Agent: r.Agent, Status: r.Status, Checks: r.Checks,
		Violations: r.Violations, Calls: r.Calls,
		TokensIn: r.TokensIn, TokensOut: r.TokensOut, CostCents: r.CostCents,
		DurationMS: r.DurationMS, ContextTrimmed: r.ContextTrimmed, ToolUsage: r.ToolUsage,
	})
	if err != nil {
		return "unhashable"
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
