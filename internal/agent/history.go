package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/storage"
)

// sessionHistoryContentCap caps how much of any single message the
// session_history tool returns — the point is orientation, not a full
// replay.
const sessionHistoryContentCap = 2000

// sessionHistoryArgs is the argument shape of the session_history tool.
type sessionHistoryArgs struct {
	LastN int `json:"lastN,omitempty" jsonschema:"How many of the most recent messages to return (default 12)"`
	From  int `json:"from,omitempty" jsonschema:"Return messages starting at this absolute index (0-based) instead of the tail"`
}

// newSessionHistoryTool builds the per-run tool that lets the model
// read its own conversation log positionally. Context lives durably in
// the session — outside the context window — and can be interrogated
// (rewound, re-read, sliced) instead of hoarded or lost to compaction.
func newSessionHistoryTool(sess *storage.Session) (*core.Tool, error) {
	return core.NewTool[sessionHistoryArgs]("session_history", "Read your own conversation history for this session. Use it to recover details that fell out of view (earlier user requirements, past tool results, your previous plan) before redoing work or answering from memory.", func(_ context.Context, tc *core.ToolContext, args sessionHistoryArgs) (any, error) {
		msgs := sess.Messages
		total := len(msgs)
		lastN := args.LastN
		if lastN <= 0 {
			lastN = 12
		}
		start := 0
		if args.From > 0 {
			start = args.From
		} else {
			start = total - lastN
			if start < 0 {
				start = 0
			}
		}
		end := total
		if args.From > 0 && start+lastN < total {
			end = start + lastN
		}
		type entry struct {
			Index    int    `json:"index"`
			Role     string `json:"role"`
			Name     string `json:"name,omitempty"`
			Content  string `json:"content,omitempty"`
			ToolCall string `json:"toolCalls,omitempty"`
		}
		out := make([]entry, 0, end-start)
		for i := start; i < end; i++ {
			m := msgs[i]
			e := entry{Index: i, Role: string(m.Role), Name: m.Name, Content: capRunes(m.Content, sessionHistoryContentCap)}
			if len(m.ToolCalls) > 0 {
				names := make([]string, 0, len(m.ToolCalls))
				for _, c := range m.ToolCalls {
					names = append(names, c.Name)
				}
				e.ToolCall = strings.Join(names, ",")
			}
			out = append(out, e)
		}
		return map[string]any{
			"total":    total,
			"from":     start,
			"returned": len(out),
			"messages": out,
			"hint":     "Indexes are absolute positions in the session log; use from= to page back further.",
		}, nil
	})
}

func capRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + fmt.Sprintf("\n…[truncated %d runes]", len(r)-max)
}
