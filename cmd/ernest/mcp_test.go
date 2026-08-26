package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nemo715/Ernest/internal/config"
	"github.com/nemo715/Ernest/internal/mcp"
)

// writeTestConfig writes a minimal valid config with a top-level field
// the Go struct doesn't know about; `ernest mcp add` must preserve it.
func writeTestConfig(t *testing.T) string {
	t.Helper()
	cfg := `{
  "agents": [
    {"name": "assistant", "provider": "mock", "model": "mock-1"},
    {"name": "writer", "provider": "mock", "model": "mock-1"}
  ],
  "store": {"type": "memory"},
  "x-custom-top-level": {"keep": "me"}
}
`
	path := filepath.Join(t.TempDir(), "ernest.json")
	if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMCPListPrintsCatalog(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	cmdErr := cmdMCPList(nil)
	_ = w.Close()
	os.Stdout = old
	if cmdErr != nil {
		t.Fatal(cmdErr)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, name := range []string{"filesystem", "fetch", "memory", "github", "context7"} {
		if !bytes.Contains([]byte(out), []byte(name)) {
			t.Errorf("list missing %q:\n%s", name, out)
		}
	}
}

func TestMCPListMarksConfigured(t *testing.T) {
	path := writeTestConfig(t)
	if err := cmdMCPAdd([]string{"-config", path, "memory"}); err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	cmdErr := cmdMCPList([]string{"-config", path})
	_ = w.Close()
	os.Stdout = old
	if cmdErr != nil {
		t.Fatal(cmdErr)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte("[configured]")) {
		t.Errorf("configured marker missing:\n%s", buf.String())
	}
}

func TestMCPAddMergesPreservesAndValidates(t *testing.T) {
	path := writeTestConfig(t)

	// Add filesystem with an extra arg, attached to the assistant.
	if err := cmdMCPAdd([]string{
		"-config", path,
		"--attach", "assistant",
		"--arg", "C:\\data",
		"filesystem",
	}); err != nil {
		t.Fatal(err)
	}

	// Re-adding the same server is idempotent (replaces, no duplicate).
	if err := cmdMCPAdd([]string{"-config", path, "filesystem"}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("written config is not valid JSON: %v", err)
	}
	if doc["x-custom-top-level"] == nil {
		t.Fatal("unknown top-level field was dropped")
	}
	servers, ok := doc["mcpServers"].([]any)
	if !ok || len(servers) != 1 {
		t.Fatalf("expected exactly 1 mcp server after idempotent add, got %v", doc["mcpServers"])
	}
	srv, _ := servers[0].(map[string]any)
	if srv["name"] != "filesystem" || srv["command"] != "npx" {
		t.Fatalf("unexpected server: %v", srv)
	}
	// The full document still passes the real validator.
	if _, err := config.Load(path); err != nil {
		t.Fatalf("config.Load after mcp add: %v", err)
	}
	// Attachment is recorded on the assistant only.
	agents := doc["agents"].([]any)
	assistant, _ := agents[0].(map[string]any)
	writer, _ := agents[1].(map[string]any)
	refs, _ := assistant["mcpServers"].([]any)
	if len(refs) != 1 || refs[0] != "filesystem" {
		t.Fatalf("assistant not attached: %v", assistant)
	}
	if writer["mcpServers"] != nil {
		t.Fatalf("writer unexpectedly attached: %v", writer)
	}
}

func TestMCPAddAttachAll(t *testing.T) {
	path := writeTestConfig(t)
	if err := cmdMCPAdd([]string{"-config", path, "--attach-all", "time"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, a := range doc["agents"].([]any) {
		refs, _ := a.(map[string]any)["mcpServers"].([]any)
		if len(refs) != 1 || refs[0] != "time" {
			t.Fatalf("attach-all missed agent: %v", a)
		}
	}
}

func TestMCPAddErrors(t *testing.T) {
	path := writeTestConfig(t)
	if err := cmdMCPAdd([]string{"-config", path, "no-such-server"}); err == nil {
		t.Fatal("unknown server must fail")
	}
	if err := cmdMCPAdd([]string{"-config", path, "--attach", "ghost", "time"}); err == nil {
		t.Fatal("unknown agent must fail")
	}
	// A failed add must not modify the file.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("x-custom-top-level")) {
		t.Fatal("file was modified by a failed add")
	}
}

func TestMCPAddEveryCatalogEntryPassesDoctor(t *testing.T) {
	// Every curated entry must be addable: a mock-only config, and the
	// entry itself must survive config validation.
	for _, e := range mcp.Catalog() {
		path := writeTestConfig(t)
		if err := cmdMCPAdd([]string{"-config", path, e.Name}); err != nil {
			t.Fatalf("add %q: %v", e.Name, err)
		}
		if _, err := config.Load(path); err != nil {
			t.Fatalf("config.Load after adding %q: %v", e.Name, err)
		}
	}
}
