package artifact

import (
	"context"
	"strings"
	"testing"

	"github.com/nemo715/Ernest/internal/core"
)

func TestPutGetRoundTrip(t *testing.T) {
	s := NewStore()
	id := s.Put("run1", "researcher", "scan papers", strings.Repeat("a", 3000))
	if id != "art_000001" {
		t.Fatalf("first id = %q", id)
	}
	id2 := s.Put("run1", "writer", "draft", "short")
	if id2 != "art_000002" {
		t.Fatalf("second id = %q (ids must be deterministic)", id2)
	}
	a, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Member != "researcher" || a.Task != "scan papers" || a.Bytes != 3000 || len(a.Content) != 3000 {
		t.Fatalf("artifact = %+v", a)
	}
	if s.Len() != 2 {
		t.Fatalf("len = %d", s.Len())
	}
}

func TestGetUnknown(t *testing.T) {
	s := NewStore()
	if _, err := s.Get(context.Background(), "art_999999"); err == nil || !strings.Contains(err.Error(), "artifact not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestDirPersistence(t *testing.T) {
	dir := t.TempDir()
	s := NewStore()
	s.Dir = dir
	id := s.Put("run1", "m", "t", "persisted body")

	// A fresh store over the same directory recovers from disk.
	s2 := NewStore()
	s2.Dir = dir
	a, err := s2.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Content != "persisted body" || a.Bytes != len("persisted body") {
		t.Fatalf("recovered = %+v", a)
	}
}

func TestGetReturnsCopy(t *testing.T) {
	s := NewStore()
	id := s.Put("", "m", "t", "body")
	a, _ := s.Get(context.Background(), id)
	a.Content = "mutated"
	again, _ := s.Get(context.Background(), id)
	if again.Content != "body" {
		t.Fatal("Get must return defensive copies")
	}
}

func TestErrorKind(t *testing.T) {
	s := NewStore()
	_, err := s.Get(context.Background(), "nope")
	if ce, ok := err.(*core.Error); ok && ce.Kind != core.KindMemory {
		t.Fatalf("kind = %s", ce.Kind)
	}
}
