// Package artifact implements the delegated-work store: when team
// members produce large outputs, the full content persists here and the
// leader receives a lightweight reference plus a preview instead of the
// whole text. This breaks the "game of telephone" tax where every
// subagent result is copied through the coordinator's context window,
// and keeps full fidelity one tool call away (artifact_read).
package artifact

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/nemo715/Ernest/internal/core"
)

// Artifact is one stored member output.
type Artifact struct {
	ID      string `json:"id"`
	RunID   string `json:"runId,omitempty"`
	Member  string `json:"member"`
	Task    string `json:"task"`
	Content string `json:"content"`
	Bytes   int    `json:"bytes"`
}

// Store keeps artifacts in memory and — when Dir is set — mirrors them
// to disk as plain-text files, so references survive process restarts
// and remain inspectable. Stores are safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	items map[string]*Artifact
	seq   int
	// Dir, when set, persists every artifact as <dir>/<id>.txt and
	// re-reads missing items from disk on Get.
	Dir string
}

// NewStore builds an empty in-memory artifact store.
func NewStore() *Store {
	return &Store{items: map[string]*Artifact{}}
}

// Put stores content and returns the assigned id. Ids are deterministic
// per store instance (art_000001, art_000002, …) so they can be cited in
// prompts, tests and replays.
func (s *Store) Put(runID, member, task, content string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = map[string]*Artifact{}
	}
	s.seq++
	a := &Artifact{
		ID:      fmt.Sprintf("art_%06d", s.seq),
		RunID:   runID,
		Member:  member,
		Task:    task,
		Content: content,
		Bytes:   len(content),
	}
	s.items[a.ID] = a
	if s.Dir != "" {
		_ = os.WriteFile(filepath.Join(s.Dir, a.ID+".txt"), []byte(content), 0o644)
	}
	return a.ID
}

// Get returns a copy of the artifact with the given id.
func (s *Store) Get(_ context.Context, id string) (*Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.items[id]; ok {
		cp := *a
		return &cp, nil
	}
	// Fall back to disk when nothing is cached (e.g. after restart).
	if s.Dir != "" {
		raw, err := os.ReadFile(filepath.Join(s.Dir, filepath.Base(id)+".txt"))
		if err == nil {
			a := &Artifact{ID: id, Content: string(raw), Bytes: len(raw)}
			s.items[id] = a
			cp := *a
			return &cp, nil
		}
	}
	return nil, core.NewError(core.KindMemory, "artifact not found: "+id)
}

// Len reports how many artifacts are currently cached.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}
