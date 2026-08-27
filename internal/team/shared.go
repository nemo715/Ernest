package team

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/core"
)

// SharedEntry is one blackboard record. Provenance travels with the
// content on purpose: memories written by different agents often trace
// back to the same upstream source, so readers must be able to weigh
// correlated evidence instead of counting copies as independent votes.
type SharedEntry struct {
	Key       string    `json:"key"`
	Content   string    `json:"content"`
	Writer    string    `json:"writer"` // which agent wrote it
	WrittenAt time.Time `json:"writtenAt"`
	Version   int       `json:"version"` // bumped on every overwrite
	// Links make the blackboard a graph: keys this entry builds on.
	Links []string `json:"links,omitempty"`
}

// SharedContext is the team's shared graph of working knowledge: one
// key-addressable store visible to the leader and every member, each
// write carrying its provenance. It replaces "tell everything through
// the leader" as the coordination substrate and gives members a place
// to publish findings siblings can read instead of re-derive.
type SharedContext struct {
	mu      sync.RWMutex
	entries map[string]*SharedEntry
	order   []string
}

// NewSharedContext builds an empty team blackboard.
func NewSharedContext() *SharedContext {
	return &SharedContext{entries: map[string]*SharedEntry{}}
}

// Write upserts a value under key, recording writer and time, and
// bumping the version when overwriting. Empty keys are rejected.
// Links (optional) declare which existing findings this one builds on,
// turning the blackboard into a citation graph.
func (s *SharedContext) Write(writer, key, content string, links ...string) (*SharedEntry, error) {
	if key == "" {
		return nil, fmt.Errorf("shared_write: key is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = map[string]*SharedEntry{}
	}
	e, ok := s.entries[key]
	if !ok {
		e = &SharedEntry{Key: key}
		s.entries[key] = e
		s.order = append(s.order, key)
	}
	e.Content = content
	e.Writer = writer
	e.WrittenAt = time.Now().UTC()
	e.Version++
	if len(links) > 0 {
		e.Links = append([]string(nil), links...)
	}
	return e, nil
}

// Dangling reports every link that points at a key no agent has ever
// written — machine-checked referential integrity for team memory.
func (s *SharedContext) Dangling() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []string
	for _, k := range s.order {
		for _, l := range s.entries[k].Links {
			if _, ok := s.entries[l]; !ok {
				out = append(out, k+" -> "+l)
			}
		}
	}
	return out
}

// Read returns a copy of the entry with its provenance.
func (s *SharedContext) Read(key string) (*SharedEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.entries[key]
	if !ok {
		return nil, false
	}
	cp := *e
	return &cp, true
}

// List returns copies of every entry in insertion order.
func (s *SharedContext) List() []*SharedEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*SharedEntry, 0, len(s.order))
	for _, k := range s.order {
		cp := *s.entries[k]
		out = append(out, &cp)
	}
	return out
}

// Len reports how many entries exist.
func (s *SharedContext) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

// EnableSharedContext attaches a blackboard to the team and injects
// the shared_write/shared_read/shared_list tools into the leader and
// every member. Idempotent: calling it twice adds no duplicates. The
// same agent instance should not be wired into two teams' different
// blackboards — create per-team agents or reuse one blackboard.
func (t *Team) EnableSharedContext() *SharedContext {
	if t.SharedContext == nil {
		t.SharedContext = NewSharedContext()
	}
	t.wireSharedTools(t.Leader)
	for _, m := range t.Members {
		t.wireSharedTools(m)
	}
	return t.SharedContext
}

// wireSharedTools appends the blackboard tools bound to this team's
// store to one agent, skipping anything already present.
func (t *Team) wireSharedTools(a *agent.Agent) {
	if a == nil {
		return
	}
	have := map[string]bool{}
	for _, tl := range a.Tools {
		have[tl.Name] = true
	}
	for _, tl := range sharedTools(t.SharedContext) {
		if !have[tl.Name] {
			a.Tools = append(a.Tools, tl)
		}
	}
}

// sharedToolNames are injected by EnableSharedContext.
const (
	ToolSharedWrite = "shared_write"
	ToolSharedRead  = "shared_read"
	ToolSharedList  = "shared_list"
)

type sharedWriteArgs struct {
	Key     string   `json:"key" jsonschema:"Short stable key for the finding (e.g. 'pricing-2025')"`
	Content string   `json:"content" jsonschema:"The finding itself, written so a sibling can use it without redoing the work"`
	Links   []string `json:"links,omitempty" jsonschema:"Keys this finding builds on (creates verifiable citation links)"`
}

type sharedReadArgs struct {
	Key string `json:"key" jsonschema:"The key to read"`
}

type sharedListArgs struct{}

// sharedTools builds the blackboard tool set bound to one store.
func sharedTools(sc *SharedContext) []*core.Tool {
	write := core.MustTool[sharedWriteArgs](ToolSharedWrite, "Publish a finding to the team blackboard under a stable key. Siblings read this instead of duplicating your work. Link the keys your finding builds on.", func(_ context.Context, tc *core.ToolContext, args sharedWriteArgs) (any, error) {
		e, err := sc.Write(tc.AgentName, args.Key, args.Content, args.Links...)
		if err != nil {
			return nil, core.NewError(core.KindValidation, err.Error())
		}
		warns := sc.Dangling()
		return map[string]any{"key": e.Key, "version": e.Version, "danglingLinks": len(warns)}, nil
	})
	read := core.MustTool[sharedReadArgs](ToolSharedRead, "Read one entry from the team blackboard, including its provenance (which agent wrote it, which version).", func(_ context.Context, tc *core.ToolContext, args sharedReadArgs) (any, error) {
		e, ok := sc.Read(args.Key)
		if !ok {
			return nil, core.NewError(core.KindValidation, fmt.Sprintf("shared_read: no entry for key %q", args.Key))
		}
		return e, nil
	})
	list := core.MustTool[sharedListArgs](ToolSharedList, "List every team blackboard entry (keys, writers, versions, links — not content). Read individual keys that matter.", func(_ context.Context, tc *core.ToolContext, _ sharedListArgs) (any, error) {
		entries := sc.List()
		out := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			out = append(out, map[string]any{
				"key":       e.Key,
				"writer":    e.Writer,
				"version":   e.Version,
				"writtenAt": e.WrittenAt,
				"links":     e.Links,
			})
		}
		dangling := sc.Dangling()
		resp := map[string]any{"count": len(out), "entries": out}
		if len(dangling) > 0 {
			resp["danglingLinks"] = dangling
		}
		return resp, nil
	})
	return []*core.Tool{write, read, list}
}
