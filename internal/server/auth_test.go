package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/llm"
	"github.com/nemo715/Ernest/internal/storage"
)

func authTestAgent(t *testing.T) *agent.Agent {
	t.Helper()
	p := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "hi there", FinishReason: "stop"}}})
	a := agent.New("assistant", p)
	a.Store = storage.NewInMemoryStore()
	return a
}

func authTestServer(t *testing.T, a *agent.Agent, keys map[string]string) *Server {
	t.Helper()
	srv, err := New(Options{Agents: []*agent.Agent{a}, Store: a.Store, Auth: NewAuth(keys)})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestAuthBlocksWithoutKey(t *testing.T) {
	srv := authTestServer(t, authTestAgent(t), map[string]string{"sk-acme": "acme"})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/api/agents")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestHealthzStaysOpen(t *testing.T) {
	srv := authTestServer(t, authTestAgent(t), map[string]string{"sk-acme": "acme"})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("healthz status = %d, want 200", resp.StatusCode)
	}
}

func TestAuthAcceptsBearerAndXAPIKey(t *testing.T) {
	srv := authTestServer(t, authTestAgent(t), map[string]string{"sk-a": "tenantA"})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	get := func(header, val string) int {
		req, _ := http.NewRequest("GET", ts.URL+"/api/sessions", nil)
		req.Header.Set(header, val)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if code := get("Authorization", "Bearer sk-a"); code != 200 {
		t.Fatalf("bearer status = %d", code)
	}
	if code := get("X-API-Key", "sk-a"); code != 200 {
		t.Fatalf("x-api-key status = %d", code)
	}
	if code := get("Authorization", "Bearer wrong"); code != 401 {
		t.Fatalf("wrong key status = %d, want 401", code)
	}
}

// TestTenantsSeeOnlyTheirSessions walks the real chat path twice (one
// tenant each) and proves session isolation end to end.
func TestTenantsSeeOnlyTheirSessions(t *testing.T) {
	srv := authTestServer(t, authTestAgent(t), map[string]string{"sk-a": "tenantA", "sk-b": "tenantB"})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	chat := func(key, user string) {
		body := `{"agent":"assistant","input":"hello","sessionId":"sess-` + user + `","userId":"spoofed"}`
		req, _ := http.NewRequest("POST", ts.URL+"/api/chat", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-API-Key", key)
		req.Body = io.NopCloser(strings.NewReader(body))
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		// Drain the SSE stream so the run actually completes.
		buf := make([]byte, 0, 8192)
		tmp := make([]byte, 2048)
		for {
			n, err := resp.Body.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if err != nil || strings.Contains(string(buf), "run.complete") {
				break
			}
		}
		resp.Body.Close()
	}
	chat("sk-a", "tenantA")
	chat("sk-b", "tenantB")

	list := func(key string) []sessionInfo {
		req, _ := http.NewRequest("GET", ts.URL+"/api/sessions", nil)
		req.Header.Set("X-API-Key", key)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out []sessionInfo
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	aSessions := list("sk-a")
	bSessions := list("sk-b")
	if len(aSessions) != 1 || aSessions[0].ID != "sess-tenantA" || aSessions[0].UserID != "tenantA" {
		t.Fatalf("tenantA sessions = %+v", aSessions)
	}
	if len(bSessions) != 1 || bSessions[0].ID != "sess-tenantB" {
		t.Fatalf("tenantB sessions = %+v", bSessions)
	}

	// Cross-tenant reads are invisible.
	req, _ := http.NewRequest("GET", ts.URL+"/api/sessions/sess-tenantA", nil)
	req.Header.Set("X-API-Key", "sk-b")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("cross-tenant read status = %d, want 404", resp.StatusCode)
	}
}

func TestNoAuthKeepsOpenAccess(t *testing.T) {
	srv, err := New(Options{Agents: []*agent.Agent{authTestAgent(t)}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + "/api/agents")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200 without auth configured", resp.StatusCode)
	}
}

func TestReceiptsTrailWritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "receipts.jsonl")
	a := authTestAgent(t)
	srv, err := New(Options{Agents: []*agent.Agent{a}, Store: a.Store, ReceiptsPath: path})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body := `{"agent":"assistant","input":"hello"}`
	req, _ := http.NewRequest("POST", ts.URL+"/api/chat", strings.NewReader(body))
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	data, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("receipts file not written: %v", rerr)
	}
	var rc core.RunReceipt
	if err := json.Unmarshal(bytes.Split(data, []byte("\n"))[0], &rc); err != nil {
		t.Fatalf("bad receipt json: %v", err)
	}
	if rc.Agent != "assistant" || rc.Hash == "" || len(rc.Checks) == 0 {
		t.Fatalf("receipt incomplete: %+v", rc)
	}
}
