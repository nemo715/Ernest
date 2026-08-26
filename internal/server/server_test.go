package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/audit"
	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/eval"
	"github.com/nemo715/Ernest/internal/knowledge"
	"github.com/nemo715/Ernest/internal/llm"
	"github.com/nemo715/Ernest/internal/storage"
	"github.com/nemo715/Ernest/internal/vector"
)

type emailArgs struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
}

// newTestServer boots a server with two agents:
//   - "assistant": scripted content agent (Stream deltas on)
//   - "hitl":      send_email tool gated by RequestApproval
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	assistant := agent.New("assistant", llm.NewMock(llm.MockConfig{
		Stream: true,
		Delay:  20 * time.Millisecond, // slow enough for interrupt tests
		Script: []llm.MockTurn{
			{Content: "Hello world", FinishReason: "stop"},
			{Content: "You are the best", FinishReason: "stop"},
			{Content: "nothing much", FinishReason: "stop"},
		},
	}))
	assistant.Instructions = "You are a helpful assistant."

	call := core.ToolCall{ID: "e1", Name: "send_email", Arguments: []byte(`{"to":"a@b.c","subject":"hello"}`)}
	hitl := agent.New("hitl", llm.NewMock(llm.MockConfig{
		Script: []llm.MockTurn{
			{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
			{Content: "Email sent", FinishReason: "stop"},
		},
	}))
	hitl.Store = storage.NewInMemoryStore()
	hitl.Tools = []*core.Tool{core.MustTool[emailArgs]("send_email", "Send an email", func(ctx context.Context, tc *core.ToolContext, args emailArgs) (any, error) {
		if err := tc.RequestApproval("send_email", "Send email to "+args.To, map[string]any{"to": args.To}); err != nil {
			return nil, err
		}
		return map[string]any{"sent": true}, nil
	})}

	aud := audit.NewWithMax(100)
	srv, err := New(Options{Agents: []*agent.Agent{assistant, hitl}, Audit: aud})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})
	return ts
}

func dialWS(t *testing.T, ts *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/chat"
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(websocket.StatusNormalClosure, "test done") })
	return c
}

func wsSend(t *testing.T, c *websocket.Conn, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatal(err)
	}
}

func wsReadEvent(t *testing.T, c *websocket.Conn) core.RunEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ev core.RunEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		t.Fatalf("frame is not a RunEvent: %s", data)
	}
	return ev
}

func wsReadJSON(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWSReadyFrame(t *testing.T) {
	ts := newTestServer(t)
	c := dialWS(t, ts)
	ready := wsReadJSON(t, c)
	if ready["type"] != "ready" {
		t.Fatalf("first frame = %v", ready)
	}
	agents, _ := ready["agents"].([]any)
	if len(agents) != 2 {
		t.Fatalf("agents = %v", agents)
	}
}

func TestWSChatFullFlow(t *testing.T) {
	ts := newTestServer(t)
	c := dialWS(t, ts)
	_ = wsReadJSON(t, c) // ready

	wsSend(t, c, map[string]any{"type": "chat", "agent": "assistant", "input": "hi"})
	var types []core.EventType
	var runID string
	for {
		ev := wsReadEvent(t, c)
		types = append(types, ev.Type)
		if ev.RunID != "" {
			runID = ev.RunID
		}
		if ev.Type == core.EventRunComplete {
			break
		}
	}
	// run.start ... deltas ... message.complete ... trace.span ... run.metrics ... run.complete
	hasDelta, hasSpan, hasMetrics := false, false, false
	for _, ty := range types {
		switch ty {
		case core.EventMessageDelta:
			hasDelta = true
		case core.EventTraceSpan:
			hasSpan = true
		case core.EventRunMetrics:
			hasMetrics = true
		}
	}
	if types[0] != core.EventRunStart || types[len(types)-1] != core.EventRunComplete {
		t.Fatalf("event order: %v", types)
	}
	if !hasDelta || !hasSpan || !hasMetrics {
		t.Fatalf("missing realtime events: %v", types)
	}
	if runID == "" {
		t.Fatal("run id missing")
	}

	// The trace must be queryable.
	resp, err := http.Get(ts.URL + "/api/runs/" + runID + "/trace")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("trace status = %d", resp.StatusCode)
	}
	var tr struct {
		Spans []core.TraceSpan `json:"spans"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		t.Fatal(err)
	}
	if len(tr.Spans) == 0 || tr.Spans[0].Name != "llm" {
		t.Fatalf("spans = %+v", tr.Spans)
	}
}

func TestWSInterrupt(t *testing.T) {
	ts := newTestServer(t)
	c := dialWS(t, ts)
	_ = wsReadJSON(t, c) // ready

	wsSend(t, c, map[string]any{"type": "chat", "agent": "assistant", "input": "long"})
	// Wait for the first delta, then interrupt mid-stream.
	for {
		ev := wsReadEvent(t, c)
		if ev.Type == core.EventMessageDelta {
			break
		}
		if ev.Type == core.EventRunComplete {
			t.Fatal("run completed before any delta")
		}
	}
	wsSend(t, c, map[string]any{"type": "interrupt"})

	failed := false
	for {
		ev := wsReadEvent(t, c)
		if ev.Type == core.EventRunError {
			if !strings.Contains(ev.Error, "interrupted") {
				t.Fatalf("run.error = %q", ev.Error)
			}
			failed = true
		}
		if ev.Type == core.EventRunComplete {
			if ev.Result == nil || ev.Result.Status != core.RunStatusFailed {
				t.Fatalf("run.complete after interrupt = %+v", ev.Result)
			}
			break
		}
	}
	if !failed {
		t.Fatal("expected run.error after interrupt")
	}
}

func TestWSApproveFlow(t *testing.T) {
	ts := newTestServer(t)
	c := dialWS(t, ts)
	_ = wsReadJSON(t, c) // ready

	wsSend(t, c, map[string]any{"type": "chat", "agent": "hitl", "input": "email a@b.c", "sessionId": "s-ws"})
	var approvalID string
	for {
		ev := wsReadEvent(t, c)
		if ev.Type == core.EventApprovalRequest {
			approvalID = ev.Approval.ID
		}
		if ev.Type == core.EventRunComplete {
			break // awaiting_approval: the connection is free again
		}
	}
	if approvalID == "" {
		t.Fatal("no approval id")
	}

	wsSend(t, c, map[string]any{"type": "approve", "agent": "hitl", "approvalId": approvalID, "approved": true})
	approved, toolRan, completed := false, false, false
	for {
		ev := wsReadEvent(t, c)
		switch ev.Type {
		case core.EventApprovalResolved:
			approved = ev.Approval.Status == "approved"
		case core.EventToolResult:
			toolRan = true
		case core.EventRunComplete:
			completed = ev.Result.Status == core.RunStatusCompleted
		}
		if ev.Type == core.EventRunComplete {
			break
		}
	}
	if !approved || !toolRan || !completed {
		t.Fatalf("approve flow: approved=%v toolRan=%v completed=%v", approved, toolRan, completed)
	}
}

func TestWSErrors(t *testing.T) {
	ts := newTestServer(t)
	c := dialWS(t, ts)
	_ = wsReadJSON(t, c) // ready

	wsSend(t, c, map[string]any{"type": "chat", "agent": "nope", "input": "hi"})
	errFrame := wsReadJSON(t, c)
	if errFrame["type"] != "error" || !strings.Contains(errFrame["error"].(string), "unknown agent") {
		t.Fatalf("frame = %v", errFrame)
	}

	wsSend(t, c, map[string]any{"type": "bogus"})
	errFrame = wsReadJSON(t, c)
	if errFrame["type"] != "error" {
		t.Fatalf("frame = %v", errFrame)
	}
}

func TestAuditRoute(t *testing.T) {
	ts := newTestServer(t)
	c := dialWS(t, ts)
	_ = wsReadJSON(t, c) // ready

	// Trigger a tool call + approval decision.
	wsSend(t, c, map[string]any{"type": "chat", "agent": "hitl", "input": "email a@b.c", "sessionId": "s-audit"})
	var approvalID string
	for {
		ev := wsReadEvent(t, c)
		if ev.Type == core.EventApprovalRequest {
			approvalID = ev.Approval.ID
		}
		if ev.Type == core.EventRunComplete {
			break // awaiting_approval
		}
	}
	if approvalID == "" {
		t.Fatal("no approval id")
	}
	wsSend(t, c, map[string]any{"type": "approve", "agent": "hitl", "approvalId": approvalID, "approved": true})
	for {
		ev := wsReadEvent(t, c)
		if ev.Type == core.EventRunComplete {
			break
		}
	}

	resp, err := http.Get(ts.URL + "/api/audit")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit status = %d", resp.StatusCode)
	}
	var entries []audit.Entry
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, e := range entries {
		kinds[e.Kind] = true
	}
	for _, want := range []string{"tool.call", "approval.decided", "run.complete"} {
		if !kinds[want] {
			t.Fatalf("audit missing %q (have %v)", want, kinds)
		}
	}
}

func TestSSEAlsoCapturesTrace(t *testing.T) {
	ts := newTestServer(t)
	body := strings.NewReader(fmt.Sprintf(`{"agent":"assistant","input":"hi","sessionId":"s-sse"}`))
	resp, err := http.Post(ts.URL+"/api/chat", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// Consume the SSE stream.
	runID := ""
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev core.RunEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			continue
		}
		runID = ev.RunID
		if ev.Type == core.EventRunComplete {
			break
		}
	}
	if runID == "" {
		t.Fatal("no run id from SSE")
	}
	r2, err := http.Get(ts.URL + "/api/runs/" + runID + "/trace")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("trace status = %d", r2.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// failures feed (the production signal behind `ernest eval --learn`)
// ---------------------------------------------------------------------------

// newFlakyServer boots a server with an agent that always fails (the
// runaway-loop guard: 3 identical calculator calls -> "runaway loop
// detected" -> failed status), a control agent that completes fine,
// and a failures feed file.
func newFlakyServer(t *testing.T, feed string) *httptest.Server {
	t.Helper()
	call := core.ToolCall{ID: "f1", Name: "calculator", Arguments: []byte(`{"expression":"1+1"}`)}
	flaky := agent.New("flaky", llm.NewMock(llm.MockConfig{
		Script: []llm.MockTurn{
			{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
			{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
			{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
		},
	}))
	flaky.Tools = []*core.Tool{core.Calculator}
	ok := agent.New("ok", llm.NewMock(llm.MockConfig{
		Script: []llm.MockTurn{{Content: "fine", FinishReason: "stop"}},
	}))
	srv, err := New(Options{Agents: []*agent.Agent{flaky, ok}, FailuresPath: feed})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	return ts
}

func TestServerFailuresFeed(t *testing.T) {
	feed := filepath.Join(t.TempDir(), "failures.jsonl")
	ts := newFlakyServer(t, feed)

	resp, err := http.Post(ts.URL+"/api/chat", "application/json",
		strings.NewReader(`{"agent":"flaky","input":"add 1 and 1"}`))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	recs, err := os.ReadFile(feed)
	if err != nil {
		t.Fatalf("feed not written: %v", err)
	}
	var rec eval.FailureRecord
	if err := json.Unmarshal(recs, &rec); err != nil {
		t.Fatalf("feed record invalid: %v (%q)", err, recs)
	}
	if rec.Input != "add 1 and 1" {
		t.Fatalf("input = %q", rec.Input)
	}
	if rec.Status != "failed" {
		t.Fatalf("status = %q", rec.Status)
	}
	if len(rec.ToolCalls) == 0 || rec.ToolCalls[0].Name != "calculator" {
		t.Fatalf("tool calls = %+v", rec.ToolCalls)
	}
	// A completed run must NOT land in the feed.
	before, _ := os.ReadFile(feed)
	resp2, err := http.Post(ts.URL+"/api/chat", "application/json",
		strings.NewReader(`{"agent":"ok","input":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp2.Body)
	resp2.Body.Close()
	after, _ := os.ReadFile(feed)
	if string(before) != string(after) {
		t.Fatal("completed run polluted the failures feed")
	}
}

// ---------------------------------------------------------------------------
// runs list + failures endpoint (dev console data)
// ---------------------------------------------------------------------------

func TestRunTraceContext(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Post(ts.URL+"/api/chat", "application/json",
		strings.NewReader(`{"agent":"assistant","input":"hi","sessionId":"s-ctx"}`))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	r2, err := http.Get(ts.URL + "/api/runs")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	var list struct {
		Runs []struct {
			RunID  string `json:"runId"`
			Agent  string `json:"agent"`
			Status string `json:"status"`
		} `json:"runs"`
	}
	if err := json.NewDecoder(r2.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Runs) != 1 || list.Runs[0].Agent != "assistant" || list.Runs[0].Status != "completed" {
		t.Fatalf("runs = %+v", list.Runs)
	}
	runID := list.Runs[0].RunID

	// The trace must carry the assembled context: instructions the
	// model actually saw, plus how much history was sent.
	r3, err := http.Get(ts.URL + "/api/runs/" + runID + "/trace")
	if err != nil {
		t.Fatal(err)
	}
	defer r3.Body.Close()
	var trace struct {
		Context *core.RunContext `json:"context"`
	}
	if err := json.NewDecoder(r3.Body).Decode(&trace); err != nil {
		t.Fatal(err)
	}
	if trace.Context == nil {
		t.Fatal("trace has no context")
	}
	if !strings.Contains(trace.Context.SystemPrompt, "You are a helpful assistant.") {
		t.Fatalf("system prompt = %q", trace.Context.SystemPrompt)
	}
	if trace.Context.HistorySent != 1 || trace.Context.HistoryTotal != 1 {
		t.Fatalf("history = %+v", trace.Context)
	}
}

func TestFailuresEndpoint(t *testing.T) {
	feed := filepath.Join(t.TempDir(), "failures.jsonl")
	ts := newFlakyServer(t, feed)

	// No feed configured -> 404 with a clear message.
	ts2 := newTestServer(t)
	resp, err := http.Get(ts2.URL + "/api/failures")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("no-feed status = %d", resp.StatusCode)
	}

	resp, err = http.Post(ts.URL+"/api/chat", "application/json",
		strings.NewReader(`{"agent":"flaky","input":"add 1 and 1"}`))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	r2, err := http.Get(ts.URL + "/api/failures")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", r2.StatusCode)
	}
	var out struct {
		Records []json.RawMessage `json:"records"`
	}
	if err := json.NewDecoder(r2.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Records) != 1 {
		t.Fatalf("records = %d", len(out.Records))
	}
	var rec eval.FailureRecord
	if err := json.Unmarshal(out.Records[0], &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Status != "failed" || rec.Input != "add 1 and 1" {
		t.Fatalf("record = %+v", rec)
	}
}

// ---------------------------------------------------------------------------
// feedback (collaboration: shareable run links + thumbs/comment)
// ---------------------------------------------------------------------------

// runOneChat fires a chat and returns the produced run id.
func runOneChat(t *testing.T, ts *httptest.Server, agentName string) string {
	t.Helper()
	resp, err := http.Post(ts.URL+"/api/chat", "application/json",
		strings.NewReader(`{"agent":"`+agentName+`","input":"hi","sessionId":"s-fb"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var runID string
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev core.RunEvent
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) != nil {
			continue
		}
		runID = ev.RunID
		if ev.Type == core.EventRunComplete {
			break
		}
	}
	if runID == "" {
		t.Fatal("no run id from chat")
	}
	return runID
}

func postFeedback(t *testing.T, ts *httptest.Server, runID string, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(ts.URL+"/api/runs/"+runID+"/feedback", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestFeedbackRoundtrip(t *testing.T) {
	ts := newTestServer(t)
	runID := runOneChat(t, ts, "assistant")

	// Save a rating + comment.
	resp := postFeedback(t, ts, runID, `{"rating":5,"comment":"Great trace, saved the day"}`)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("post feedback status = %d: %s", resp.StatusCode, body)
	}
	resp.Body.Close()

	// Roundtrip: GET returns the stored entry.
	r2, err := http.Get(ts.URL + "/api/runs/" + runID + "/feedback")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("get feedback status = %d", r2.StatusCode)
	}
	var fb struct {
		Feedback []storage.RunFeedback `json:"feedback"`
	}
	if err := json.NewDecoder(r2.Body).Decode(&fb); err != nil {
		t.Fatal(err)
	}
	if len(fb.Feedback) != 1 || fb.Feedback[0].Rating != 5 || fb.Feedback[0].Comment != "Great trace, saved the day" || fb.Feedback[0].RunID != runID {
		t.Fatalf("feedback = %+v", fb.Feedback)
	}
	if fb.Feedback[0].CreatedAt == "" {
		t.Fatal("feedback missing createdAt")
	}

	// A second entry updates the latest rating; list stays append-only.
	resp = postFeedback(t, ts, runID, `{"rating":4}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second post status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// The runs list carries the summary badge.
	r3, err := http.Get(ts.URL + "/api/runs")
	if err != nil {
		t.Fatal(err)
	}
	defer r3.Body.Close()
	var list struct {
		Runs []struct {
			RunID         string `json:"runId"`
			FeedbackCount int    `json:"feedbackCount"`
			Rating        int    `json:"rating"`
		} `json:"runs"`
	}
	if err := json.NewDecoder(r3.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Runs) != 1 || list.Runs[0].RunID != runID {
		t.Fatalf("runs = %+v", list.Runs)
	}
	if list.Runs[0].FeedbackCount != 2 || list.Runs[0].Rating != 4 {
		t.Fatalf("summary = %+v", list.Runs[0])
	}

	// The run trace JSON embeds the feedback too (shareable artifact).
	r4, err := http.Get(ts.URL + "/api/runs/" + runID + "/trace")
	if err != nil {
		t.Fatal(err)
	}
	defer r4.Body.Close()
	var tr struct {
		Feedback []storage.RunFeedback `json:"feedback"`
	}
	if err := json.NewDecoder(r4.Body).Decode(&tr); err != nil {
		t.Fatal(err)
	}
	if len(tr.Feedback) != 2 || tr.Feedback[0].Rating != 5 {
		t.Fatalf("trace feedback = %+v", tr.Feedback)
	}
}

func TestFeedbackValidation(t *testing.T) {
	ts := newTestServer(t)
	runID := runOneChat(t, ts, "assistant")

	// Ratings must be 1..5.
	for _, body := range []string{`{"rating":0}`, `{"rating":6}`, `{"rating":-1}`} {
		resp := postFeedback(t, ts, runID, body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("rating %s status = %d, want 400", body, resp.StatusCode)
		}
		resp.Body.Close()
	}

	// Malformed JSON.
	resp := postFeedback(t, ts, runID, `not-json`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Unknown run -> 404.
	resp = postFeedback(t, ts, "no-such-run", `{"rating":3}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown run status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestFeedbackInMemoryFallback(t *testing.T) {
	// A store that does NOT implement FeedbackStore must still serve
	// feedback from the server's in-memory map (auth-less local semantics).
	assistant := agent.New("assistant", llm.NewMock(llm.MockConfig{
		Script: []llm.MockTurn{{Content: "hi", FinishReason: "stop"}},
	}))
	assistant.Store = &bareStore{}
	srv, err := New(Options{Agents: []*agent.Agent{assistant}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})

	runID := runOneChat(t, ts, "assistant")
	resp := postFeedback(t, ts, runID, `{"rating":3,"comment":"fallback"}`)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("post status = %d: %s", resp.StatusCode, body)
	}
	resp.Body.Close()
	r2, err := http.Get(ts.URL + "/api/runs/" + runID + "/feedback")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	var fb struct {
		Feedback []storage.RunFeedback `json:"feedback"`
	}
	if err := json.NewDecoder(r2.Body).Decode(&fb); err != nil {
		t.Fatal(err)
	}
	if len(fb.Feedback) != 1 || fb.Feedback[0].Rating != 3 || fb.Feedback[0].Comment != "fallback" {
		t.Fatalf("fallback feedback = %+v", fb.Feedback)
	}
}

// bareStore is a SessionStore without feedback persistence.
type bareStore struct {
	sessions map[string]*storage.Session
}

func (b *bareStore) Save(ctx context.Context, s *storage.Session) error {
	if b.sessions == nil {
		b.sessions = map[string]*storage.Session{}
	}
	b.sessions[s.ID] = s
	return nil
}

func (b *bareStore) Get(ctx context.Context, id string) (*storage.Session, error) {
	s, ok := b.sessions[id]
	if !ok {
		return nil, core.NewError(core.KindMemory, "session not found: "+id)
	}
	return s, nil
}

func (b *bareStore) Delete(ctx context.Context, id string) error {
	delete(b.sessions, id)
	return nil
}

func (b *bareStore) List(ctx context.Context, agentName string) ([]*storage.Session, error) {
	out := []*storage.Session{}
	for _, s := range b.sessions {
		if agentName == "" || s.AgentName == agentName {
			out = append(out, s)
		}
	}
	return out, nil
}

func (b *bareStore) Close() error { return nil }

// ---------------------------------------------------------------------------
// trace ingestion (any framework can push traces)
// ---------------------------------------------------------------------------

func TestIngestTrace(t *testing.T) {
	ts := newTestServer(t)
	body := `{"traceId":"tr-123","name":"langchain-agent","agent":"external","status":"completed","spans":[{"id":"sp-1","runId":"tr-123","name":"llm","kind":"llm","status":"ok","startedAt":"2026-01-01T00:00:00Z","durationMs":10}],"metrics":{"iterations":2,"costCents":1.5}}`
	resp, err := http.Post(ts.URL+"/api/traces", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("ingest status = %d", resp.StatusCode)
	}

	r2, err := http.Get(ts.URL + "/api/traces/tr-123")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d", r2.StatusCode)
	}
	var trace struct {
		Source string           `json:"source"`
		Spans  []core.TraceSpan `json:"spans"`
	}
	if err := json.NewDecoder(r2.Body).Decode(&trace); err != nil {
		t.Fatal(err)
	}
	if trace.Source != "ingested" || len(trace.Spans) != 1 {
		t.Fatalf("trace = %+v", trace)
	}
}

// ---------------------------------------------------------------------------
// HTTP runner (ernest replay against a live server)
// ---------------------------------------------------------------------------

func TestHTTPRunnerReplay(t *testing.T) {
	call := core.ToolCall{ID: "r1", Name: "calculator", Arguments: []byte(`{"expression":"6*7"}`)}
	p := llm.NewMock(llm.MockConfig{
		Script: []llm.MockTurn{
			{ToolCalls: []core.ToolCall{call}, FinishReason: "tool_calls"},
			{Content: "The answer is 42", FinishReason: "stop"},
			{Content: "The answer is 42", FinishReason: "stop"},
			{Content: `{"score":0.9,"reason":"correct"}`, FinishReason: "stop"},
		},
	})
	math := agent.New("math", p)
	math.Tools = []*core.Tool{core.Calculator}
	srv, err := New(Options{Agents: []*agent.Agent{math}})
	if err != nil {
		t.Fatal(err)
	}
	mathTs := httptest.NewServer(srv.Handler())
	defer mathTs.Close()
	defer srv.Close()

	runner := eval.HTTPRunner{Endpoint: mathTs.URL, Agent: "math", JudgeProvider: p}
	results, err := eval.RunAll(context.Background(), runner, []eval.Scenario{
		{
			Name:  "math",
			Input: "6*7?",
			Expect: eval.Expectation{
				OutputContains: []string{"42"},
				ToolCalls:      []eval.ToolExpectation{{Name: "calculator", ArgsContains: map[string]any{"expression": "6*7"}}},
			},
		},
		{
			Name:  "judged",
			Input: "6*7?",
			Judge: &eval.JudgeConfig{Rubric: "Must say 42."},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d", len(results))
	}
	for _, r := range results {
		if !r.Pass {
			t.Fatalf("%s failed: %v", r.Name, r.Failures)
		}
	}
	// The judge ran over HTTP too (the script covered the fourth call:
	// scenario 2's agent turn then its judge turn).
	if results[1].JudgeScore != 0.9 {
		t.Fatalf("judge score = %.2f", results[1].JudgeScore)
	}
	// Model lookup against the live server.
	if m := runner.Model(context.Background()); m != "mock-1" {
		t.Fatalf("model = %q", m)
	}
}

func TestHTTPRunnerDown(t *testing.T) {
	runner := eval.HTTPRunner{Endpoint: "http://127.0.0.1:1", Agent: "x"} // nothing listens on :1
	if _, err := eval.RunAll(context.Background(), runner, []eval.Scenario{{Name: "x", Input: "hi", Expect: eval.Expectation{Status: "completed"}}}); err == nil {
		t.Fatal("expected connection error")
	}
}

// newOrchestrationTestServer boots a server with a declared team
// (hierarchical, scripted delegation) and a declared two-step workflow.
func newOrchestrationTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	lead := agent.New("lead", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"researcher","task":"research x"}`)}}, FinishReason: "tool_calls"},
		{Content: "synthesised answer", FinishReason: "stop"},
	}}))
	researcher := agent.New("researcher", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "findings", FinishReason: "stop"},
	}}))
	writer := agent.New("writer", llm.NewMock(llm.MockConfig{}))
	worker := agent.New("worker", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "step one output", FinishReason: "stop"},
		{Content: "step two output", FinishReason: "stop"},
	}}))

	srv, err := New(Options{
		Agents: []*agent.Agent{lead, researcher, writer, worker},
		Teams: []TeamSpec{
			{Name: "editorial", Description: "content team", Leader: "lead", Members: []string{"researcher", "writer"}, Process: "hierarchical"},
		},
		Workflows: []WorkflowSpec{
			{Name: "pipeline", Description: "two-step DAG", Steps: []WorkflowStepSpec{
				{Name: "research", Agent: "worker", Prompt: "research {{input}}"},
				{Name: "write", Agent: "worker", Prompt: "write from {{research}}", DependsOn: []string{"research"}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})
	return ts
}

// readSSEUntilComplete POSTs the body and collects events until the
// run.complete frame (or EOF).
func readSSEUntilComplete(t *testing.T, url string, body string) []core.RunEvent {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d: %s", resp.StatusCode, data)
	}
	var events []core.RunEvent
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev core.RunEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("bad event frame %q: %v", line, err)
		}
		events = append(events, ev)
		if ev.Type == core.EventRunComplete {
			break
		}
	}
	return events
}

func TestTeamsEndpointRoundtrip(t *testing.T) {
	ts := newOrchestrationTestServer(t)

	resp, err := http.Get(ts.URL + "/api/teams")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var infos []teamInfo
	if err := json.NewDecoder(resp.Body).Decode(&infos); err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 {
		t.Fatalf("teams = %+v", infos)
	}
	if infos[0].Name != "editorial" || infos[0].Leader != "lead" || len(infos[0].Members) != 2 {
		t.Fatalf("team info = %+v", infos[0])
	}
	if infos[0].Process != "hierarchical" {
		t.Fatalf("process = %q", infos[0].Process)
	}
}

func TestTeamRunEndpointSSE(t *testing.T) {
	ts := newOrchestrationTestServer(t)
	events := readSSEUntilComplete(t, ts.URL+"/api/teams/editorial/run", `{"input":"research x"}`)

	var sawDelegate bool
	var complete *core.RunResult
	for _, ev := range events {
		if ev.Type == core.EventDelegateStart && ev.Agent == "researcher" {
			sawDelegate = true
		}
		if ev.Type == core.EventRunComplete {
			complete = ev.Result
		}
	}
	if !sawDelegate {
		t.Fatalf("delegation event missing: %+v", events)
	}
	if complete == nil || complete.Status != core.RunStatusCompleted {
		t.Fatalf("complete = %+v", complete)
	}
}

func TestWorkflowsEndpointRoundtrip(t *testing.T) {
	ts := newOrchestrationTestServer(t)

	resp, err := http.Get(ts.URL + "/api/workflows")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var infos []workflowInfo
	if err := json.NewDecoder(resp.Body).Decode(&infos); err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].Name != "pipeline" || len(infos[0].Steps) != 2 {
		t.Fatalf("workflows = %+v", infos)
	}
}

func TestWorkflowRunEndpointSSE(t *testing.T) {
	ts := newOrchestrationTestServer(t)
	events := readSSEUntilComplete(t, ts.URL+"/api/workflows/pipeline/run", `{"input":"go"}`)

	var complete *core.RunResult
	for _, ev := range events {
		if ev.Type == core.EventRunComplete {
			complete = ev.Result
		}
	}
	if complete == nil || complete.Status != core.RunStatusCompleted {
		t.Fatalf("complete = %+v", complete)
	}
	if !strings.Contains(complete.Output, "\"research\"") || !strings.Contains(complete.Output, "\"write\"") {
		t.Fatalf("output = %s", complete.Output)
	}
}

func TestOrchestrationEndpointsErrors(t *testing.T) {
	ts := newOrchestrationTestServer(t)

	// Unknown names 404.
	for _, url := range []string{ts.URL + "/api/teams/ghost/run", ts.URL + "/api/workflows/ghost/run"} {
		resp, err := http.Post(url, "application/json", strings.NewReader(`{"input":"hi"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status = %d", url, resp.StatusCode)
		}
	}

	// Empty input is a bad request.
	resp, err := http.Post(ts.URL+"/api/teams/editorial/run", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	// Building a team with an unknown member fails server construction.
	_, err = New(Options{
		Agents: []*agent.Agent{agent.New("only", llm.NewMock(llm.MockConfig{}))},
		Teams:  []TeamSpec{{Name: "bad", Leader: "only", Members: []string{"ghost"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown member") {
		t.Fatalf("err = %v", err)
	}

	// A workflow referencing an unknown agent fails server construction.
	_, err = New(Options{
		Agents:    []*agent.Agent{agent.New("only", llm.NewMock(llm.MockConfig{}))},
		Workflows: []WorkflowSpec{{Name: "bad", Steps: []WorkflowStepSpec{{Name: "s", Agent: "ghost"}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown agent") {
		t.Fatalf("err = %v", err)
	}
}

// TestEventDrivenWorkflowTrigger verifies the "on" trigger: a run.complete
// event from the source agent starts the subscribed workflow in the
// background with the source output as its input.
func TestEventDrivenWorkflowTrigger(t *testing.T) {
	workerMock := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "processed", FinishReason: "stop"},
	}})
	source := agent.New("source", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "triggered output", FinishReason: "stop"},
	}}))
	worker := agent.New("worker", workerMock)
	srv, err := New(Options{
		Agents: []*agent.Agent{source, worker},
		Workflows: []WorkflowSpec{
			{Name: "pipe", On: "source", Steps: []WorkflowStepSpec{
				{Name: "process", Agent: "worker", Prompt: "process {{input}}",
					Condition: `{{input}} != ""`},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// The built workflow carries the trigger and the step condition.
	pipe := srv.workflows["pipe"]
	if pipe.On != "source" {
		t.Fatalf("on = %q", pipe.On)
	}
	if pipe.Steps[0].Condition != `{{input}} != ""` {
		t.Fatalf("condition = %q", pipe.Steps[0].Condition)
	}

	// The workflows endpoint exposes the trigger field.
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	resp, err := http.Get(ts.URL + "/api/workflows")
	if err != nil {
		t.Fatal(err)
	}
	var infos []workflowInfo
	if err := json.NewDecoder(resp.Body).Decode(&infos); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(infos) != 1 || infos[0].Name != "pipe" || infos[0].On != "source" {
		t.Fatalf("workflow infos = %+v", infos)
	}

	// Simulate the exact event streamEvents taps after a source run.
	srv.onEvent(core.RunEvent{
		Type:   core.EventRunComplete,
		Agent:  "source",
		Result: &core.RunResult{Output: "triggered output", Status: core.RunStatusCompleted},
	})

	// The trigger runs the workflow in a goroutine: poll for the
	// worker's model call, which must carry the source output.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if workerMock.CallCount() > 0 {
			var saw bool
			for _, req := range workerMock.Requests {
				for _, m := range req.Messages {
					if strings.Contains(m.Content, "triggered output") {
						saw = true
					}
				}
			}
			if saw {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("triggered workflow never ran its step: requests = %+v", workerMock.Requests)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestEventDrivenWorkflowNoSelfTrigger confirms a workflow whose "on"
// matches its own name is never re-launched from its own completion.
func TestEventDrivenWorkflowNoSelfTrigger(t *testing.T) {
	worker := agent.New("worker", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "done", FinishReason: "stop"},
	}}))
	srv, err := New(Options{
		Agents: []*agent.Agent{worker},
		Workflows: []WorkflowSpec{
			// "on" naming the workflow itself is tolerated here (the
			// config layer rejects it); the runtime guard must skip it.
			{Name: "loop", On: "loop", Steps: []WorkflowStepSpec{
				{Name: "s", Agent: "worker"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	srv.onEvent(core.RunEvent{
		Type:   core.EventRunComplete,
		Agent:  "loop",
		Result: &core.RunResult{Output: "x", Status: core.RunStatusCompleted},
	})

	// The workflow's own completion must not spawn another run: after a
	// short settle window the worker's model must have zero calls.
	time.Sleep(200 * time.Millisecond)
	if n := srv.agents["worker"].Provider.(*llm.MockProvider).CallCount(); n != 0 {
		t.Fatalf("self-trigger fired: %d worker calls", n)
	}
}

// TestWSEventDrivenWorkflowTrigger verifies the WS transport also feeds
// onEvent: a chat run that completes over /ws/chat must start the "on"
// workflow subscribed to that agent (parity with the SSE path).
func TestWSEventDrivenWorkflowTrigger(t *testing.T) {
	workerMock := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "processed", FinishReason: "stop"},
	}})
	source := agent.New("source", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "ws triggered output", FinishReason: "stop"},
	}}))
	worker := agent.New("worker", workerMock)
	srv, err := New(Options{
		Agents: []*agent.Agent{source, worker},
		Workflows: []WorkflowSpec{
			{Name: "pipe", On: "source", Steps: []WorkflowStepSpec{
				{Name: "process", Agent: "worker"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := dialWS(t, ts)
	_ = wsReadJSON(t, c) // ready

	wsSend(t, c, map[string]any{"type": "chat", "agent": "source", "input": "go"})
	for {
		ev := wsReadEvent(t, c)
		if ev.Type == core.EventRunComplete {
			break
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if workerMock.CallCount() > 0 {
			var saw bool
			for _, req := range workerMock.Requests {
				for _, m := range req.Messages {
					if strings.Contains(m.Content, "ws triggered output") {
						saw = true
					}
				}
			}
			if saw {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("WS-triggered workflow never ran its step: requests = %+v", workerMock.Requests)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func serverTool(tools []*core.Tool, name string) *core.Tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// TestServerTeamSharedMemory verifies TeamSpec.Memory: leader and
// members are served with one shared semantic-memory base whose
// remember/recall tools cross-read.
func TestServerTeamSharedMemory(t *testing.T) {
	lead := agent.New("lead", llm.NewMock(llm.MockConfig{}))
	researcher := agent.New("researcher", llm.NewMock(llm.MockConfig{}))
	writer := agent.New("writer", llm.NewMock(llm.MockConfig{}))
	srv, err := New(Options{
		Agents: []*agent.Agent{lead, researcher, writer},
		Teams:  []TeamSpec{{Name: "editorial", Leader: "lead", Members: []string{"researcher", "writer"}, Memory: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	wLead, wRes := srv.Agent("lead"), srv.Agent("researcher")
	if wLead.SemanticMemory == nil || wLead.SemanticMemory != wRes.SemanticMemory {
		t.Fatal("team memory must be shared by the served leader and members")
	}
	if wLead.SemanticMemory.Collection != "ernest_team_editorial" {
		t.Fatalf("collection = %q", wLead.SemanticMemory.Collection)
	}

	remember := serverTool(wRes.Tools, "remember")
	recall := serverTool(wLead.Tools, "recall")
	if remember == nil || recall == nil {
		t.Fatal("remember/recall tools missing on shared-memory participants")
	}
	if _, err := remember.Run(context.Background(), core.NewToolContext("researcher", "run_1"), []byte(`{"text":"the api runs on port 9000"}`)); err != nil {
		t.Fatal(err)
	}
	out, err := recall.Run(context.Background(), core.NewToolContext("lead", "run_2"), []byte(`{"query":"api port"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "port 9000") {
		t.Fatalf("recall did not surface the member's memory: %s", data)
	}
}

// TestServerSharedMemoryErrors covers the two failure modes of crew
// memory on the server: conflicts with agent-level semantic memory and
// participants whose providers cannot embed.
func TestServerSharedMemoryErrors(t *testing.T) {
	a := agent.New("a", llm.NewMock(llm.MockConfig{}))
	b := agent.New("b", llm.NewMock(llm.MockConfig{}))
	a.SemanticMemory = knowledge.New(vector.NewInMemoryStore(), a.Provider.(llm.Embedder), knowledge.ChunkOptions{})
	_, err := New(Options{
		Agents: []*agent.Agent{a, b},
		Teams:  []TeamSpec{{Name: "t", Leader: "a", Members: []string{"b"}, Memory: true}},
	})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("err = %v", err)
	}

	// Anthropic providers do not implement llm.Embedder.
	c := agent.New("c", llm.NewAnthropic(llm.AnthropicConfig{APIKey: "k", Model: "claude"}))
	d := agent.New("d", llm.NewAnthropic(llm.AnthropicConfig{APIKey: "k", Model: "claude"}))
	_, err = New(Options{
		Agents:    []*agent.Agent{c, d},
		Workflows: []WorkflowSpec{{Name: "w", Memory: true, Steps: []WorkflowStepSpec{{Name: "s", Agent: "c"}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "supports embeddings") {
		t.Fatalf("err = %v", err)
	}
}
