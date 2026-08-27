package team

import (
	"strings"
	"testing"
)

func TestSharedGraphLinksAndDangling(t *testing.T) {
	sc := NewSharedContext()
	if _, err := sc.Write("researcher", "base", "root finding"); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Write("writer", "synth", "builds on base", "base"); err != nil {
		t.Fatal(err)
	}
	// A forward link to something not yet written is recorded, and
	// surfaces as dangling until it materializes.
	if _, err := sc.Write("writer", "later", "references a ghost", "ghost-key"); err != nil {
		t.Fatal(err)
	}
	d := sc.Dangling()
	if len(d) != 1 || !strings.Contains(d[0], "later -> ghost-key") {
		t.Fatalf("dangling = %v", d)
	}
	// Materializing the referenced key clears the violation.
	if _, err := sc.Write("analyst", "ghost-key", "now exists"); err != nil {
		t.Fatal(err)
	}
	if len(sc.Dangling()) != 0 {
		t.Fatalf("dangling after materialize = %v", sc.Dangling())
	}
	e, _ := sc.Read("synth")
	if len(e.Links) != 1 || e.Links[0] != "base" {
		t.Fatalf("links not persisted: %+v", e)
	}
}
