package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestCatalogIntegrity checks the curated catalog: unique names, valid
// transports, and the fields each transport requires.
func TestCatalogIntegrity(t *testing.T) {
	entries := Catalog()
	if len(entries) < 10 {
		t.Fatalf("catalog too small: %d entries", len(entries))
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Name == "" {
			t.Fatal("catalog entry without name")
		}
		if e.Description == "" {
			t.Errorf("%s: missing description", e.Name)
		}
		if seen[e.Name] {
			t.Errorf("duplicate catalog entry %q", e.Name)
		}
		seen[e.Name] = true
		switch e.Transport {
		case "http":
			if e.URL == "" {
				t.Errorf("%s: http entry without url", e.Name)
			}
		case "stdio":
			if e.Command == "" {
				t.Errorf("%s: stdio entry without command", e.Name)
			}
		default:
			t.Errorf("%s: unknown transport %q", e.Name, e.Transport)
		}
	}
}

func TestLookupCatalogCaseInsensitive(t *testing.T) {
	if _, ok := LookupCatalog("FILESYSTEM"); !ok {
		t.Fatal("LookupCatalog should be case-insensitive")
	}
	if _, ok := LookupCatalog("no-such-server"); ok {
		t.Fatal("LookupCatalog found a bogus server")
	}
}

func TestMergeServersAddsToEmpty(t *testing.T) {
	entry, _ := LookupCatalog("memory")
	out, err := MergeServers(nil, entry, nil)
	if err != nil {
		t.Fatal(err)
	}
	var servers []map[string]any
	if err := json.Unmarshal(out, &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0]["name"] != "memory" {
		t.Fatalf("unexpected merge result: %s", out)
	}
	if servers[0]["transport"] != "stdio" || servers[0]["command"] != "npx" {
		t.Fatalf("unexpected server shape: %v", servers[0])
	}
}

func TestMergeServersPreservesOthersAndReplacesDuplicate(t *testing.T) {
	existing := json.RawMessage(`[
		{"name": "fetch", "transport": "stdio", "command": "uvx", "args": ["mcp-server-fetch"]},
		{"name": "custom", "transport": "http", "url": "https://example.com/mcp", "customField": 7}
	]`)
	entry, _ := LookupCatalog("fetch")
	entry.Args = []string{"mcp-server-fetch", "--user-agent", "ernest"}
	out, err := MergeServers(existing, entry, []string{"--extra"})
	if err != nil {
		t.Fatal(err)
	}
	var servers []map[string]any
	if err := json.Unmarshal(out, &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 {
		t.Fatalf("expected 2 servers after replace, got %d: %s", len(servers), out)
	}
	// The replaced fetch entry keeps its position and gains the extra arg.
	if servers[0]["name"] != "fetch" {
		t.Fatalf("replacement lost position: %v", servers[0])
	}
	args, _ := servers[0]["args"].([]any)
	joined := make([]string, 0, len(args))
	for _, a := range args {
		joined = append(joined, a.(string))
	}
	if got := strings.Join(joined, " "); !strings.Contains(got, "--extra") {
		t.Fatalf("extra args missing: %v", args)
	}
	// The unrelated server is untouched, unknown fields included.
	if servers[1]["customField"] != float64(7) {
		t.Fatalf("unrelated server damaged: %v", servers[1])
	}
}

func TestMergeServersValidation(t *testing.T) {
	if _, err := MergeServers(nil, CatalogEntry{Name: "x", Transport: "ftp"}, nil); err == nil {
		t.Fatal("unknown transport must fail")
	}
	if _, err := MergeServers(nil, CatalogEntry{Name: "x", Transport: "http"}, nil); err == nil {
		t.Fatal("http without url must fail")
	}
	if _, err := MergeServers(nil, CatalogEntry{Name: "x", Transport: "stdio"}, nil); err == nil {
		t.Fatal("stdio without command must fail")
	}
}

func TestAttachServer(t *testing.T) {
	agents := json.RawMessage(`[
		{"name": "a", "provider": "mock"},
		{"name": "b", "mcpServers": ["fetch"]}
	]`)
	out, err := AttachServer(agents, "memory", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	if got := list[0]["mcpServers"]; got == nil || len(got.([]any)) != 1 {
		t.Fatalf("agent a not attached: %v", list[0])
	}
	// b already had fetch; memory is appended without duplication.
	refs := list[1]["mcpServers"].([]any)
	if len(refs) != 2 || refs[1] != "memory" {
		t.Fatalf("agent b refs wrong: %v", refs)
	}
}

func TestAttachServerAllAndUnknown(t *testing.T) {
	agents := json.RawMessage(`[{"name": "a"}, {"name": "b"}]`)
	out, err := AttachServer(agents, "time", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		refs, _ := a["mcpServers"].([]any)
		if len(refs) != 1 || refs[0] != "time" {
			t.Fatalf("attach-all missed %v", a)
		}
	}
	if _, err := AttachServer(agents, "time", []string{"ghost"}); err == nil {
		t.Fatal("unknown agent must fail")
	}
}
