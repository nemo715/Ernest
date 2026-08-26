package team

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/artifact"
	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/llm"
)

func TestTeamChatDelegatesAndSynthesises(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"researcher","task":"research x"}`)}}, FinishReason: "tool_calls"},
		{Content: "Final answer", FinishReason: "stop"},
	}})
	memberP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "Research output", FinishReason: "stop"}}})
	leader := agent.New("lead", leaderP)
	leader.Description = "Coordinator agent"
	researcher := agent.New("researcher", memberP)
	researcher.Description = "Research specialist"

	tm := New("team", leader, researcher)
	res, err := tm.Chat(context.Background(), "do research")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s", res.Status)
	}
	if res.Output != "Final answer" {
		t.Fatalf("output = %q", res.Output)
	}
	// The member was delegated exactly once.
	if memberP.CallCount() != 1 {
		t.Fatalf("member call count = %d", memberP.CallCount())
	}
	// The delegate result is in the leader's tool history.
	found := false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate" && strings.Contains(m.Content, "Research output") {
			found = true
		}
	}
	if !found {
		t.Fatalf("delegate result missing: %+v", res.Messages)
	}
}

func TestDelegateEvents(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"writer","task":"write intro"}`)}}, FinishReason: "tool_calls"},
		{Content: "All done", FinishReason: "stop"},
	}})
	writer := agent.New("writer", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "intro written", FinishReason: "stop"}}}))
	tm := New("content", agent.New("lead", leaderP), writer)

	ch, err := tm.Stream(context.Background(), "help")
	if err != nil {
		t.Fatal(err)
	}
	var types []core.EventType
	var delegateAgent string
	for ev := range ch {
		types = append(types, ev.Type)
		if ev.Type == core.EventDelegateStart {
			delegateAgent = ev.Agent
		}
	}
	startIdx, endIdx := -1, -1
	for i, ty := range types {
		switch ty {
		case core.EventDelegateStart:
			startIdx = i
		case core.EventDelegateEnd:
			endIdx = i
		}
	}
	if startIdx < 0 || endIdx < 0 || endIdx < startIdx {
		t.Fatalf("delegate events missing/out of order: %v", types)
	}
	if delegateAgent != "writer" {
		t.Fatalf("delegate agent = %q", delegateAgent)
	}
	if types[len(types)-1] != core.EventRunComplete {
		t.Fatalf("last event = %s", types[len(types)-1])
	}
}

func TestDelegateUnknownMember(t *testing.T) {
	leader := agent.New("lead", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"ghost","task":"x"}`)}}, FinishReason: "tool_calls"},
		{Content: "I cannot do that", FinishReason: "stop"},
	}}))
	tm := New("t", leader, agent.New("real", llm.NewMock(llm.MockConfig{})))
	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s", res.Status)
	}
	// The tool error is fed back to the model as a tool result.
	found := false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate" && strings.Contains(m.Content, "unknown member") {
			found = true
		}
	}
	if !found {
		t.Fatalf("unknown-member feedback missing: %+v", res.Messages)
	}
}

func TestTeamRequiresLeaderAndMembers(t *testing.T) {
	lead := agent.New("lead", llm.NewMock(llm.MockConfig{}))
	tm := New("no-members", lead)
	if _, err := tm.Chat(context.Background(), "hi"); err == nil {
		t.Fatal("team without members must error")
	}
	tm = New("no-leader", nil, lead)
	if _, err := tm.Chat(context.Background(), "hi"); err == nil {
		t.Fatal("team without leader must error")
	}
}

func TestLeaderInstructionsIncludeMembers(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "ok", FinishReason: "stop"}}})
	leader := agent.New("lead", leaderP)
	leader.Instructions = "You coordinate."
	member := agent.New("analyst", llm.NewMock(llm.MockConfig{}))
	member.Description = "Analysis specialist"
	tm := New("t", leader, member)
	if _, err := tm.Chat(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	system := ""
	for _, m := range leaderP.Requests[0].Messages {
		if m.Role == core.RoleSystem {
			system = m.Content
		}
	}
	for _, want := range []string{"analyst", "Analysis specialist", "delegate", "You coordinate."} {
		if !strings.Contains(system, want) {
			t.Fatalf("instructions missing %q: %q", want, system)
		}
	}
}

func TestTeamDoesNotMutateLeader(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"m","task":"t"}`)}}, FinishReason: "tool_calls"},
		{Content: "done", FinishReason: "stop"},
	}})
	leader := agent.New("lead", leaderP)
	member := agent.New("m", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "ok", FinishReason: "stop"}}}))
	origTools := len(leader.Tools)
	origInstr := leader.Instructions

	tm := New("t", leader, member)
	if _, err := tm.Chat(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if len(leader.Tools) != origTools {
		t.Fatalf("leader tools mutated: %d -> %d", origTools, len(leader.Tools))
	}
	if leader.Instructions != origInstr {
		t.Fatal("leader instructions mutated")
	}
}

func TestTeamSequentialChainsOutputs(t *testing.T) {
	p1 := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "step one output", FinishReason: "stop"}}})
	p2 := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "step two output", FinishReason: "stop"}}})
	first := agent.New("first", p1)
	second := agent.New("second", p2)

	tm := New("chain", nil, first, second)
	tm.Process = "sequential"

	res, err := tm.Chat(context.Background(), "start")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s (%s)", res.Status, res.Error)
	}
	// The final output is the last member's output.
	if res.Output != "step two output" {
		t.Fatalf("output = %q", res.Output)
	}
	// The second member received the first member's output as input.
	if len(p2.Requests) != 1 || len(p2.Requests[0].Messages) == 0 {
		t.Fatalf("second member requests = %+v", p2.Requests)
	}
	var user string
	for _, m := range p2.Requests[0].Messages {
		if m.Role == core.RoleUser {
			user = m.Content
		}
	}
	if user != "step one output" {
		t.Fatalf("second member input = %q, want %q", user, "step one output")
	}
	// The leader model was never called in sequential mode.
	if got := res.Metadata["process"]; got != "sequential" {
		t.Fatalf("process metadata = %v", got)
	}
}

func TestTeamSequentialStreamsDelegateEvents(t *testing.T) {
	first := agent.New("first", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "a", FinishReason: "stop"}}}))
	second := agent.New("second", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "b", FinishReason: "stop"}}}))
	tm := New("chain", nil, first, second)
	tm.Process = "sequential"

	ch, err := tm.Stream(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var types []core.EventType
	var starts, ends int
	var lastResult *core.RunResult
	for ev := range ch {
		types = append(types, ev.Type)
		switch ev.Type {
		case core.EventDelegateStart:
			starts++
		case core.EventDelegateEnd:
			ends++
		case core.EventRunComplete:
			lastResult = ev.Result
		}
	}
	if starts != 2 || ends != 2 {
		t.Fatalf("delegate events: starts=%d ends=%d (%v)", starts, ends, types)
	}
	if len(types) == 0 || types[0] != core.EventRunStart {
		t.Fatalf("first event = %v", types)
	}
	if types[len(types)-1] != core.EventRunComplete {
		t.Fatalf("last event = %v", types[len(types)-1])
	}
	if lastResult == nil || lastResult.Output != "b" {
		t.Fatalf("final result = %+v", lastResult)
	}
	// Metadata carries the member names in declaration order.
	names, ok := lastResult.Metadata["members"].([]string)
	if !ok || len(names) != 2 || names[0] != "first" || names[1] != "second" {
		t.Fatalf("members metadata = %+v", lastResult.Metadata["members"])
	}
}

func TestTeamSequentialNoMembers(t *testing.T) {
	tm := New("empty", nil)
	tm.Process = "sequential"
	if _, err := tm.Chat(context.Background(), "hi"); err == nil {
		t.Fatal("sequential team without members must error")
	}
}

// ---------------------------------------------------------------------------
// delegate_batch: parallel fan-out + structured contracts
// ---------------------------------------------------------------------------

// sliceStream replays scripted chunks (the run loop consumes providers
// via Stream, even on the synchronous Chat path).
type sliceStream struct {
	chunks []llm.StreamChunk
	i      int
}

func (s *sliceStream) Next() (llm.StreamChunk, error) {
	if s.i >= len(s.chunks) {
		return llm.StreamChunk{}, llm.ErrStreamDone
	}
	c := s.chunks[s.i]
	s.i++
	return c, nil
}

func (s *sliceStream) Close() error { return nil }

// barrierProvider blocks every model call until `need` calls have
// arrived, then answers. Run serially the first call would block
// forever, so a regression to sequential execution fails fast via the
// test's ctx timeout instead of passing.
type barrierProvider struct {
	id  string
	wg  *sync.WaitGroup
	ans string
}

func (b *barrierProvider) ID() string    { return b.id }
func (b *barrierProvider) Model() string { return "barrier-1" }

func (b *barrierProvider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	return llm.ChatResponse{}, errors.New("barrierProvider: use Stream")
}

func (b *barrierProvider) Stream(ctx context.Context, req llm.ChatRequest) (llm.Stream, error) {
	b.wg.Done()
	b.wg.Wait()
	return &sliceStream{chunks: []llm.StreamChunk{
		{Content: b.ans},
		{FinishReason: "stop"},
	}}, nil
}

// failingProvider always errors — for per-member failure isolation.
type failingProvider struct{ id string }

func (f *failingProvider) ID() string    { return f.id }
func (f *failingProvider) Model() string { return "failing-1" }

func (f *failingProvider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	return llm.ChatResponse{}, fmt.Errorf("%s is down", f.id)
}

func (f *failingProvider) Stream(ctx context.Context, req llm.ChatRequest) (llm.Stream, error) {
	return nil, fmt.Errorf("%s is down", f.id)
}

func TestDelegateBatchRunsConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(2)
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "b1", Name: "delegate_batch", Arguments: []byte(
			`{"delegates":[{"member":"a","task":"ta"},{"member":"b","task":"tb"}]}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "synth", FinishReason: "stop"},
	}})
	memberA := agent.New("a", &barrierProvider{id: "a", wg: &wg, ans: "outA"})
	memberB := agent.New("b", &barrierProvider{id: "b", wg: &wg, ans: "outB"})
	tm := New("team", agent.New("lead", leaderP), memberA, memberB)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := tm.Chat(ctx, "fan out")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "synth" {
		t.Fatalf("output = %q", res.Output)
	}
	foundA, foundB := false, false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate_batch" {
			if strings.Contains(m.Content, "outA") {
				foundA = true
			}
			if strings.Contains(m.Content, "outB") {
				foundB = true
			}
		}
	}
	if !foundA || !foundB {
		t.Fatalf("batch results missing member outputs (a=%v b=%v): %+v", foundA, foundB, res.Messages)
	}
}

func TestDelegateBatchIsolatesMemberFailure(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "b1", Name: "delegate_batch", Arguments: []byte(
			`{"delegates":[{"member":"good","task":"tg"},{"member":"bad","task":"tb"}]}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "partial synth", FinishReason: "stop"},
	}})
	good := agent.New("good", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "good output", FinishReason: "stop"}}}))
	bad := agent.New("bad", &failingProvider{id: "bad"})
	tm := New("team", agent.New("lead", leaderP), good, bad)

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s (%s)", res.Status, res.Error)
	}
	var batchResult string
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate_batch" {
			batchResult = m.Content
		}
	}
	if !strings.Contains(batchResult, `"completed":1`) || !strings.Contains(batchResult, `"failed":1`) {
		t.Fatalf("batch counts wrong: %s", batchResult)
	}
	if !strings.Contains(batchResult, "good output") || !strings.Contains(batchResult, "bad is down") {
		t.Fatalf("batch result missing output/error pair: %s", batchResult)
	}
}

func TestDelegateBatchDuplicateMemberRejected(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "b1", Name: "delegate_batch", Arguments: []byte(
			`{"delegates":[{"member":"w","task":"t1"},{"member":"w","task":"t2"}]}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "recovered", FinishReason: "stop"},
	}})
	w := agent.New("w", llm.NewMock(llm.MockConfig{}))
	tm := New("team", agent.New("lead", leaderP), w)

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate_batch" && strings.Contains(m.Content, `listed 2 times`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("duplicate-member feedback missing: %+v", res.Messages)
	}
	// The rejected call must never have run the member twice.
	if w.Provider.(*llm.MockProvider).CallCount() != 0 {
		t.Fatalf("member ran despite duplicate rejection")
	}
}

func TestDelegateBatchEvents(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "b1", Name: "delegate_batch", Arguments: []byte(
			`{"delegates":[{"member":"x","task":"tx","objective":"ox"},{"member":"y","task":"ty"}]}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "done", FinishReason: "stop"},
	}})
	x := agent.New("x", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "ox", FinishReason: "stop"}}}))
	y := agent.New("y", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "oy", FinishReason: "stop"}}}))
	tm := New("team", agent.New("lead", leaderP), x, y)

	ch, err := tm.Stream(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	starts, ends := 0, 0
	for ev := range ch {
		switch ev.Type {
		case core.EventDelegateStart:
			starts++
		case core.EventDelegateEnd:
			ends++
		case core.EventRunComplete:
			if starts != 2 || ends != 2 {
				t.Fatalf("before run.complete: starts=%d ends=%d", starts, ends)
			}
		}
	}
	if starts != 2 || ends != 2 {
		t.Fatalf("starts=%d ends=%d, want 2/2", starts, ends)
	}
}

func TestDelegateBatchUnknownMemberRejected(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "b1", Name: "delegate_batch", Arguments: []byte(
			`{"delegates":[{"member":"ghost","task":"t"}]}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "recovered", FinishReason: "stop"},
	}})
	tm := New("team", agent.New("lead", leaderP), agent.New("real", llm.NewMock(llm.MockConfig{})))
	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate_batch" && strings.Contains(m.Content, "unknown member") {
			found = true
		}
	}
	if !found {
		t.Fatalf("unknown-member feedback missing: %+v", res.Messages)
	}
}

func TestRenderContract(t *testing.T) {
	// Backward compat: no optional fields => verbatim task.
	plain := renderContract(delegateSpec{Member: "m", Task: "do the thing"})
	if plain != "do the thing" {
		t.Fatalf("plain contract = %q", plain)
	}
	full := renderContract(delegateSpec{
		Task:         "scan the papers",
		Objective:    "3 findings with sources",
		OutputFormat: "bullet list",
		Context:      "sibling covers patents",
		Boundaries:   "skip pre-2020 work",
	})
	for _, want := range []string{
		"Task: scan the papers",
		"Objective (what done means): 3 findings with sources",
		"Expected output format: bullet list",
		"Context from coordinator: sibling covers patents",
		"Out of scope: skip pre-2020 work",
	} {
		if !strings.Contains(full, want) {
			t.Fatalf("contract missing %q:\n%s", want, full)
		}
	}
}

func TestSingleDelegateContractInjection(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(
			`{"member":"researcher","task":"research x","objective":"two facts","outputFormat":"short list"}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "Final answer", FinishReason: "stop"},
	}})
	memberP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "Research output", FinishReason: "stop"}}})
	researcher := agent.New("researcher", memberP)
	tm := New("team", agent.New("lead", leaderP), researcher)

	if _, err := tm.Chat(context.Background(), "do research"); err != nil {
		t.Fatal(err)
	}
	if memberP.CallCount() != 1 {
		t.Fatalf("member call count = %d", memberP.CallCount())
	}
	var userMsg string
	for _, m := range memberP.Requests[0].Messages {
		if m.Role == core.RoleUser {
			userMsg = m.Content
		}
	}
	for _, want := range []string{"Task: research x", "Objective (what done means): two facts", "Expected output format: short list"} {
		if !strings.Contains(userMsg, want) {
			t.Fatalf("member prompt missing %q:\n%s", want, userMsg)
		}
	}
}

// ---------------------------------------------------------------------------
// verifier: the evaluator-optimizer loop
// ---------------------------------------------------------------------------

func TestVerifierPassThrough(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "good answer", FinishReason: "stop"},
	}})
	verifierP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"score":0.9,"reason":"complete and correct"}`, FinishReason: "stop"},
	}})
	leader := agent.New("lead", leaderP)
	tm := New("team", leader, agent.New("w", llm.NewMock(llm.MockConfig{})))
	tm.Verifier = agent.New("verifier", verifierP)
	tm.Verifier.Instructions = "Answers must cite sources."

	res, err := tm.Chat(context.Background(), "question")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "good answer" {
		t.Fatalf("output = %q", res.Output)
	}
	v, ok := res.Metadata["verification"].(map[string]any)
	if !ok || v["passed"] != true || v["rounds"] != 0 || v["score"] != 0.9 {
		t.Fatalf("verification metadata = %+v", res.Metadata["verification"])
	}
	if leaderP.CallCount() != 1 || verifierP.CallCount() != 1 {
		t.Fatalf("calls: leader=%d verifier=%d", leaderP.CallCount(), verifierP.CallCount())
	}
}

func TestVerifierTriggersRevision(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "weak draft", FinishReason: "stop"},
		{Content: "strong revision", FinishReason: "stop"},
	}})
	verifierP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"score":0.4,"reason":"missing sources"}`, FinishReason: "stop"},
		{Content: `{"score":0.85,"reason":"cites sources"}`, FinishReason: "stop"},
	}})
	leader := agent.New("lead", leaderP)
	tm := New("team", leader, agent.New("w", llm.NewMock(llm.MockConfig{})))
	tm.Verifier = agent.New("verifier", verifierP)
	tm.Verifier.Instructions = "Answers must cite sources."

	res, err := tm.Chat(context.Background(), "question")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "strong revision" {
		t.Fatalf("output = %q, want revised answer", res.Output)
	}
	v, ok := res.Metadata["verification"].(map[string]any)
	if !ok || v["rounds"] != 1 || v["passed"] != true || v["score"] != 0.85 {
		t.Fatalf("verification metadata = %+v", res.Metadata["verification"])
	}
	if leaderP.CallCount() != 2 {
		t.Fatalf("leader calls = %d, want 2 (draft + revision)", leaderP.CallCount())
	}
	// The revision request carried the feedback.
	found := false
	for _, m := range leaderP.Requests[1].Messages {
		if m.Role == core.RoleUser && strings.Contains(m.Content, "[verification feedback]") && strings.Contains(m.Content, "missing sources") {
			found = true
		}
	}
	if !found {
		t.Fatal("feedback not delivered to producer")
	}
}

func TestVerifierKeepsOriginalWhenRevisionScoresLower(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "decent draft", FinishReason: "stop"},
		{Content: "worse rewrite", FinishReason: "stop"},
	}})
	verifierP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"score":0.5,"reason":"shallow"}`, FinishReason: "stop"},
		{Content: `{"score":0.2,"reason":"regressed"}`, FinishReason: "stop"},
	}})
	tm := New("team", agent.New("lead", leaderP), agent.New("w", llm.NewMock(llm.MockConfig{})))
	tm.Verifier = agent.New("verifier", verifierP)

	res, err := tm.Chat(context.Background(), "q")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "decent draft" {
		t.Fatalf("output = %q; a lower-scoring revision must not replace the original", res.Output)
	}
	v := res.Metadata["verification"].(map[string]any)
	if v["passed"] != false || v["score"] != 0.5 {
		t.Fatalf("metadata = %+v", v)
	}
}

func TestVerifierUnavailableKeepsResult(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "the answer", FinishReason: "stop"},
	}})
	tm := New("team", agent.New("lead", leaderP), agent.New("w", llm.NewMock(llm.MockConfig{})))
	tm.Verifier = agent.New("verifier", &failingProvider{id: "judge"})

	res, err := tm.Chat(context.Background(), "q")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted || res.Output != "the answer" {
		t.Fatalf("res = %+v", res)
	}
	v := res.Metadata["verification"].(map[string]any)
	if v["passed"] != false || v["note"] == "" {
		t.Fatalf("expected failure note in metadata: %+v", v)
	}
}

func TestVerifierSequentialTeam(t *testing.T) {
	firstP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "chain out", FinishReason: "stop"}}})
	verifierP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"score":0.95,"reason":"fine"}`, FinishReason: "stop"},
	}})
	tm := New("chain", nil, agent.New("first", firstP))
	tm.Process = "sequential"
	tm.Verifier = agent.New("verifier", verifierP)

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "chain out" {
		t.Fatalf("output = %q", res.Output)
	}
	if v, ok := res.Metadata["verification"].(map[string]any); !ok || v["passed"] != true {
		t.Fatalf("sequential verification metadata missing: %+v", res.Metadata["verification"])
	}
}

func TestVerifierStreamHoldsCompleteUntilVerified(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: "draft", FinishReason: "stop"},
		{Content: "revised", FinishReason: "stop"},
	}})
	verifierP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"score":0.3,"reason":"weak"}`, FinishReason: "stop"},
		{Content: `{"score":0.9,"reason":"strong"}`, FinishReason: "stop"},
	}})
	tm := New("team", agent.New("lead", leaderP), agent.New("w", llm.NewMock(llm.MockConfig{})))
	tm.Verifier = agent.New("verifier", verifierP)

	ch, err := tm.Stream(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var final *core.RunResult
	for ev := range ch {
		if ev.Type == core.EventRunComplete {
			final = ev.Result
		}
	}
	if final == nil || final.Output != "revised" {
		t.Fatalf("final result = %+v", final)
	}
	if v, ok := final.Metadata["verification"].(map[string]any); !ok || v["rounds"] != 1 {
		t.Fatalf("verification metadata missing on streamed result: %+v", final.Metadata)
	}
}

// ---------------------------------------------------------------------------
// artifacts: big delegated outputs become refs + previews
// ---------------------------------------------------------------------------

const bigOutputTail = "TAIL_MARKER_NEVER_INLINE_9"

func bigOutput() string {
	return strings.Repeat("lorem ipsum dolor sit amet ", 200) + bigOutputTail // ~5.5 KB
}

func TestArtifactsLargeOutputRefAndRead(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"scanner","task":"scan"}`)}}, FinishReason: "tool_calls"},
		{ToolCalls: []core.ToolCall{{ID: "r1", Name: "artifact_read", Arguments: []byte(`{"id":"art_000001"}`)}}, FinishReason: "tool_calls"},
		{Content: "synth from artifact", FinishReason: "stop"},
	}})
	scanner := agent.New("scanner", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: bigOutput(), FinishReason: "stop"}}}))
	tm := New("team", agent.New("lead", leaderP), scanner)
	tm.Artifacts = artifact.NewStore()

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s (%s)", res.Status, res.Error)
	}
	var delegateResult, readResult string
	for _, m := range res.Messages {
		if m.Role != core.RoleTool {
			continue
		}
		switch m.Name {
		case "delegate":
			delegateResult = m.Content
		case "artifact_read":
			readResult = m.Content
		}
	}
	if !strings.Contains(delegateResult, `"art_000001"`) || !strings.Contains(delegateResult, `"truncated":true`) {
		t.Fatalf("delegate result missing artifact ref: %s", delegateResult)
	}
	if strings.Contains(delegateResult, bigOutputTail) {
		t.Fatal("full output leaked into leader context; want preview only")
	}
	if !strings.Contains(readResult, bigOutputTail) || !strings.Contains(readResult, `"bytes"`) {
		t.Fatalf("artifact_read missing full content: %.200s", readResult)
	}
}

func TestArtifactsBatchMixedSizes(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "b1", Name: "delegate_batch", Arguments: []byte(
			`{"delegates":[{"member":"big","task":"tb"},{"member":"small","task":"ts"}]}`,
		)}}, FinishReason: "tool_calls"},
		{Content: "done", FinishReason: "stop"},
	}})
	big := agent.New("big", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: bigOutput(), FinishReason: "stop"}}}))
	small := agent.New("small", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "tiny", FinishReason: "stop"}}}))
	tm := New("team", agent.New("lead", leaderP), big, small)
	store := artifact.NewStore()
	tm.Artifacts = store

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var batchResult string
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate_batch" {
			batchResult = m.Content
		}
	}
	if !strings.Contains(batchResult, `"truncated":true`) || !strings.Contains(batchResult, `"art_000001"`) {
		t.Fatalf("big entry not referenced: %s", batchResult)
	}
	if !strings.Contains(batchResult, `"output":"tiny"`) {
		t.Fatalf("small entry not inline: %s", batchResult)
	}
	if store.Len() != 1 {
		t.Fatalf("store len = %d, want 1", store.Len())
	}
}

func TestArtifactsSmallOutputStaysInline(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"w","task":"t"}`)}}, FinishReason: "tool_calls"},
		{Content: "done", FinishReason: "stop"},
	}})
	w := agent.New("w", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "short answer", FinishReason: "stop"}}}))
	tm := New("team", agent.New("lead", leaderP), w)
	tm.Artifacts = artifact.NewStore()

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate" {
			if !strings.Contains(m.Content, `"output":"short answer"`) || strings.Contains(m.Content, "truncated") {
				t.Fatalf("small output must stay inline: %s", m.Content)
			}
		}
	}
}

func TestNoStoreKeepsInlineBehavior(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"w","task":"t"}`)}}, FinishReason: "tool_calls"},
		{Content: "done", FinishReason: "stop"},
	}})
	w := agent.New("w", llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: bigOutput(), FinishReason: "stop"}}}))
	tm := New("team", agent.New("lead", leaderP), w)

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "delegate" && strings.Contains(m.Content, bigOutputTail) {
			found = true
		}
	}
	if !found {
		t.Fatal("without a store, full output must reach the leader (backward compat)")
	}
}

func TestSequentialIgnoresArtifacts(t *testing.T) {
	firstP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: bigOutput(), FinishReason: "stop"}}})
	secondP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{{Content: "chained", FinishReason: "stop"}}})
	tm := New("chain", nil,
		agent.New("first", firstP),
		agent.New("second", secondP),
	)
	tm.Process = "sequential"
	tm.Artifacts = artifact.NewStore()

	res, err := tm.Chat(context.Background(), "start")
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "chained" {
		t.Fatalf("output = %q", res.Output)
	}
	// The second member receives the predecessor's FULL output — chaining
	// fidelity never truncates.
	var userMsg string
	for _, m := range secondP.Requests[0].Messages {
		if m.Role == core.RoleUser {
			userMsg = m.Content
		}
	}
	if !strings.Contains(userMsg, bigOutputTail) {
		t.Fatal("sequential chaining lost the tail of the upstream output")
	}
}

func TestSharedContextStore(t *testing.T) {
	sc := NewSharedContext()
	if _, err := sc.Write("a", "", "x"); err == nil {
		t.Fatal("empty key must be rejected")
	}
	e, err := sc.Write("researcher", "findings", "v1 body")
	if err != nil || e.Version != 1 {
		t.Fatalf("first write = %+v err %v", e, err)
	}
	e2, _ := sc.Read("findings")
	e2.Content = "mutated"
	// Overwrite bumps version and records the new writer.
	if _, err := sc.Write("writer", "findings", "v2 body"); err != nil {
		t.Fatal(err)
	}
	got, ok := sc.Read("findings")
	if !ok || got.Version != 2 || got.Writer != "writer" || got.Content != "v2 body" {
		t.Fatalf("read = %+v", got)
	}
	if sc.Len() != 1 || len(sc.List()) != 1 {
		t.Fatalf("len mismatch")
	}
	if _, ok := sc.Read("nope"); ok {
		t.Fatal("unknown key must miss")
	}
}

func TestSharedToolsEndToEnd(t *testing.T) {
	leaderP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "d1", Name: "delegate", Arguments: []byte(`{"member":"researcher","task":"scan"}`)}}, FinishReason: "tool_calls"},
		{ToolCalls: []core.ToolCall{{ID: "r1", Name: "shared_read", Arguments: []byte(`{"key":"findings"}`)}}, FinishReason: "tool_calls"},
		{Content: "synth done", FinishReason: "stop"},
	}})
	memberP := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{ToolCalls: []core.ToolCall{{ID: "w1", Name: "shared_write", Arguments: []byte(`{"key":"findings","content":"the market is X"}`)}}, FinishReason: "tool_calls"},
		{Content: "published findings", FinishReason: "stop"},
	}})
	researcher := agent.New("researcher", memberP)
	leader := agent.New("lead", leaderP)
	tm := New("team", leader, researcher)
	sc := tm.EnableSharedContext()

	res, err := tm.Chat(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s (%s)", res.Status, res.Error)
	}
	var readResult string
	for _, m := range res.Messages {
		if m.Role == core.RoleTool && m.Name == "shared_read" {
			readResult = m.Content
		}
	}
	if !strings.Contains(readResult, "the market is X") || !strings.Contains(readResult, `"writer":"researcher"`) {
		t.Fatalf("leader read missing content/provenance: %s", readResult)
	}
	if sc.Len() != 1 {
		t.Fatalf("blackboard entries = %d", sc.Len())
	}
}

func TestEnableSharedContextIdempotent(t *testing.T) {
	member := agent.New("w", llm.NewMock(llm.MockConfig{}))
	lead := agent.New("lead", llm.NewMock(llm.MockConfig{}))
	tm := New("t", lead, member)
	tm.EnableSharedContext()
	tm.EnableSharedContext()
	tm.EnableSharedContext()
	count := func(a *agent.Agent) int {
		n := 0
		for _, tl := range a.Tools {
			switch tl.Name {
			case ToolSharedWrite, ToolSharedRead, ToolSharedList:
				n++
			}
		}
		return n
	}
	if n := count(member); n != 3 {
		t.Fatalf("member shared tools = %d, want 3 (no duplicates)", n)
	}
	if n := count(lead); n != 3 {
		t.Fatalf("leader shared tools = %d, want 3", n)
	}
}
