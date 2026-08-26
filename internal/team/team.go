// Package team implements multi-agent teams: a leader agent delegates
// tasks to specialist members through a built-in delegate tool, or — in
// sequential process mode — members run one after another with each
// member's output feeding the next (no leader model call).
package team

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/nemo715/Ernest/internal/agent"
	"github.com/nemo715/Ernest/internal/artifact"
	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/eval"
)

// defaultArtifactThreshold caps how much delegated output flows into
// the leader's context when an artifact store is attached; larger
// outputs are persisted and referenced instead.
const defaultArtifactThreshold = 2000

// previewChars is how much of a large delegated output the leader sees
// inline next to the artifact reference.
const previewChars = 400

// Team orchestrates a leader and its members.
//
// Process "hierarchical" (default): the leader keeps full autonomy and
// decides when (and to whom) to delegate, using the automatically
// injected `delegate` tool.
//
// Process "sequential": members run in declaration order; each member's
// output becomes the next member's input. Deterministic, no leader call.
type Team struct {
	Name          string
	Description   string
	Leader        *agent.Agent
	Members       []*agent.Agent
	Instructions  string // extra context appended to the leader's instructions
	MaxIterations int
	// MaxParallel caps how many members one delegate_batch call runs
	// concurrently (default 4 when <= 0). Single delegate calls are
	// unaffected.
	MaxParallel int
	// Artifacts, when set, persists member outputs larger than
	// ArtifactThreshold and hands the leader a reference + preview
	// instead of the full text (fetched back via the injected
	// artifact_read tool). Nil keeps the classic inline behaviour.
	Artifacts *artifact.Store
	// ArtifactThreshold is the max output size (bytes) delivered
	// inline to the leader when Artifacts is set (default 2000).
	ArtifactThreshold int
	// Verifier, when set, turns the team into an evaluator-optimizer:
	// after synthesis the verifier's Instructions become an LLM rubric
	// scoring the answer on 0..1; below VerifyMinScore the producer
	// gets one feedback pass per round and the better-scoring answer
	// wins. Verification failures never fail the run.
	Verifier *agent.Agent
	// VerifyMinScore is the pass threshold for the verifier (default
	// 0.7).
	VerifyMinScore float64
	// VerifyRounds caps revision attempts (default 1 when <= 0).
	VerifyRounds int
	// SharedContext, when set (via EnableSharedContext), is the team
	// blackboard: provenance-carrying entries every participant can
	// read and write through the shared_* tools.
	SharedContext *SharedContext
	// Process selects the execution model: "hierarchical" (default) or
	// "sequential".
	Process string
}

// New builds a team from a leader and members.
func New(name string, leader *agent.Agent, members ...*agent.Agent) *Team {
	return &Team{Name: name, Leader: leader, Members: members, MaxIterations: 8, Process: "hierarchical"}
}

// RunOptions mirror agent.RunOptions.
type RunOptions = agent.RunOptions

// delegateSpec is one delegation: a member, a task, and — optionally — a
// structured contract. The optional fields exist because vague delegation
// is the dominant multi-agent failure mode (members duplicate work or
// misread the task): an objective states what done means, outputFormat
// pins the shape of the answer, context carries shared background so
// siblings never re-research each other's territory, and boundaries mark
// explicit out-of-scope traps. All four are optional; with only member +
// task set the member receives the task verbatim, exactly as before.
type delegateSpec struct {
	Member       string `json:"member" jsonschema:"Name of the team member to delegate to"`
	Task         string `json:"task" jsonschema:"The task to hand to the member"`
	Objective    string `json:"objective,omitempty" jsonschema:"Success criteria: what 'done' means for this task"`
	OutputFormat string `json:"outputFormat,omitempty" jsonschema:"Expected shape of the member's answer (e.g. 'bullet list of findings with sources')"`
	Context      string `json:"context,omitempty" jsonschema:"Shared background the member needs; mention what siblings are covering so work never duplicates"`
	Boundaries   string `json:"boundaries,omitempty" jsonschema:"Explicit out-of-scope notes: what this task must NOT spend time on"`
}

// delegateBatchArgs is the argument shape of the delegate_batch tool:
// several independent delegations that run concurrently.
type delegateBatchArgs struct {
	Delegates []delegateSpec `json:"delegates" jsonschema:"The independent tasks to run concurrently (one entry per member)"`
}

// artifactReadArgs is the argument shape of the artifact_read tool.
type artifactReadArgs struct {
	ID string `json:"id" jsonschema:"Artifact id from a delegate/delegate_batch result (e.g. art_000001)"`
}

// renderContract turns a spec into the member's input prompt. With no
// optional fields it returns the task verbatim; otherwise it renders a
// structured brief.
func renderContract(s delegateSpec) string {
	if s.Objective == "" && s.OutputFormat == "" && s.Context == "" && s.Boundaries == "" {
		return s.Task
	}
	var b strings.Builder
	b.WriteString("Task: " + s.Task)
	if s.Objective != "" {
		b.WriteString("\nObjective (what done means): " + s.Objective)
	}
	if s.OutputFormat != "" {
		b.WriteString("\nExpected output format: " + s.OutputFormat)
	}
	if s.Context != "" {
		b.WriteString("\nContext from coordinator: " + s.Context)
	}
	if s.Boundaries != "" {
		b.WriteString("\nOut of scope: " + s.Boundaries)
	}
	return b.String()
}

// parallelLimit is the concurrency cap for delegate_batch.
func (t *Team) parallelLimit() int {
	if t.MaxParallel > 0 {
		return t.MaxParallel
	}
	return 4
}

// threshold is the inline-output cap when artifacts are enabled.
func (t *Team) threshold() int {
	if t.ArtifactThreshold > 0 {
		return t.ArtifactThreshold
	}
	return defaultArtifactThreshold
}

// truncate caps s at max runes without splitting a multi-byte rune.
func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}

// deliver builds the leader-facing result entry for one member run.
// Without an artifact store (or below threshold) the full output stays
// inline; above threshold the content persists in the store and the
// leader gets a preview plus a reference to fetch via artifact_read.
// The event stream always carries the full output — truncation applies
// only to what enters the leader's context window.
func (t *Team) deliver(runID, memberName, task string, res *core.RunResult) map[string]any {
	entry := map[string]any{
		"member": memberName,
		"task":   task,
		"status": string(res.Status),
	}
	if t.Artifacts == nil || res.Output == "" || len(res.Output) <= t.threshold() {
		entry["output"] = res.Output
		return entry
	}
	id := t.Artifacts.Put(runID, memberName, task, res.Output)
	entry["output"] = truncate(res.Output, previewChars)
	entry["artifact"] = map[string]any{
		"id":        id,
		"bytes":     len(res.Output),
		"truncated": true,
	}
	return entry
}

// leaderAgent builds the team's leader copy with the delegate tool and
// team instructions injected.
func (t *Team) leaderAgent() (*agent.Agent, error) {
	if t.Leader == nil {
		return nil, core.NewError(core.KindAgent, "team "+t.Name+" has no leader")
	}
	// Build a fresh leader: Agent contains a sync.Mutex, so copying the
	// struct value (leader := *t.Leader) is illegal (vet copylocks) and
	// would also share approval state with the caller's agent.
	leader := &agent.Agent{
		Name:           t.Leader.Name,
		Description:    t.Leader.Description,
		Instructions:   t.Leader.Instructions,
		Provider:       t.Leader.Provider,
		Memory:         t.Leader.Memory,
		Store:          t.Leader.Store,
		Knowledge:      t.Leader.Knowledge,
		SemanticMemory: t.Leader.SemanticMemory,
		MaxIterations:  t.Leader.MaxIterations,
		Temperature:    t.Leader.Temperature,
		MaxTokens:      t.Leader.MaxTokens,
		Stop:           t.Leader.Stop,
		Hooks:          t.Leader.Hooks,
	}
	// Do not mutate the caller's tool slice.
	tools := make([]*core.Tool, 0, len(t.Leader.Tools)+1)
	tools = append(tools, t.Leader.Tools...)

	members := map[string]*agent.Agent{}
	var names []string
	for _, m := range t.Members {
		if m == nil || m.Name == "" {
			continue
		}
		members[m.Name] = m
		names = append(names, fmt.Sprintf("- %s: %s", m.Name, m.Description))
	}
	if len(members) == 0 {
		return nil, core.NewError(core.KindAgent, "team "+t.Name+" has no members")
	}

	delegateTool, err := core.NewTool[delegateSpec]("delegate", "Delegate a task to a specialist team member. Add objective/outputFormat/context to make the delegation unambiguous.", func(ctx context.Context, tc *core.ToolContext, args delegateSpec) (any, error) {
		member, ok := members[args.Member]
		if !ok {
			return nil, core.NewError(core.KindTool, fmt.Sprintf("unknown member %q (available: %s)", args.Member, strings.Join(names, ", ")))
		}
		// Members keep their own per-team sessions.
		sessionID := tc.RunID + ":member:" + member.Name
		if tc.Emit != nil {
			tc.Emit(core.RunEvent{Type: core.EventDelegateStart, RunID: tc.RunID, Agent: member.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q}`, args.Task))})
		}
		result, err := member.Chat(ctx, renderContract(args), agent.RunOptions{SessionID: sessionID})
		if err != nil {
			return nil, err
		}
		if tc.Emit != nil {
			tc.Emit(core.RunEvent{Type: core.EventDelegateEnd, RunID: tc.RunID, Agent: member.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q,"output":%q}`, args.Task, result.Output))})
		}
		return t.deliver(tc.RunID, member.Name, args.Task, result), nil
	})
	if err != nil {
		return nil, err
	}
	batchTool, err := core.NewTool[delegateBatchArgs]("delegate_batch", "Delegate several INDEPENDENT tasks in one call; they run concurrently and all results return together. Prefer one batch over repeated delegate calls whenever the tasks do not depend on each other (parallel research, multiple files, distinct perspectives). Fill objective/outputFormat/context per entry so members never duplicate each other's work. A member may appear at most once per batch.", func(ctx context.Context, tc *core.ToolContext, args delegateBatchArgs) (any, error) {
		if len(args.Delegates) == 0 {
			return nil, core.NewError(core.KindValidation, "delegate_batch: delegates is empty")
		}
		counts := map[string]int{}
		for i, d := range args.Delegates {
			if _, ok := members[d.Member]; !ok {
				return nil, core.NewError(core.KindValidation, fmt.Sprintf("delegate_batch: unknown member %q at delegates[%d] (available: %s)", d.Member, i, strings.Join(names, ", ")))
			}
			counts[d.Member]++
		}
		for name, n := range counts {
			if n > 1 {
				return nil, core.NewError(core.KindValidation, fmt.Sprintf("delegate_batch: member %q listed %d times — a member cannot run against itself concurrently; merge the tasks or split across batches", name, n))
			}
		}
		type outcome struct {
			res *core.RunResult
			err error
		}
		out := make([]outcome, len(args.Delegates))
		sem := make(chan struct{}, t.parallelLimit())
		var (
			wg     sync.WaitGroup
			emitMu sync.Mutex
		)
		emitEv := func(ev core.RunEvent) {
			if tc.Emit == nil {
				return
			}
			emitMu.Lock()
			defer emitMu.Unlock()
			tc.Emit(ev)
		}
		for i := range args.Delegates {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				d := args.Delegates[i]
				member := members[d.Member]
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					out[i] = outcome{err: ctx.Err()}
					return
				}
				emitEv(core.RunEvent{Type: core.EventDelegateStart, RunID: tc.RunID, Agent: member.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q}`, d.Task))})
				res, err := member.Chat(ctx, renderContract(d), agent.RunOptions{SessionID: tc.RunID + ":member:" + member.Name})
				if err != nil {
					out[i] = outcome{err: err}
					emitEv(core.RunEvent{Type: core.EventDelegateEnd, RunID: tc.RunID, Agent: member.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q,"error":%q}`, d.Task, err.Error()))})
					return
				}
				out[i] = outcome{res: res}
				emitEv(core.RunEvent{Type: core.EventDelegateEnd, RunID: tc.RunID, Agent: member.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q,"output":%q}`, d.Task, res.Output))})
			}(i)
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return nil, core.NewError(core.KindAgent, "delegate_batch: "+err.Error(), err)
		}
		results := make([]map[string]any, len(out))
		completed, failed := 0, 0
		for i := range out {
			d := args.Delegates[i]
			if o := out[i]; o.err != nil {
				results[i] = map[string]any{
					"member": d.Member,
					"task":   d.Task,
					"status": string(core.RunStatusFailed),
					"error":  o.err.Error(),
				}
				failed++
			} else {
				results[i] = t.deliver(tc.RunID, d.Member, d.Task, o.res)
				completed++
			}
		}
		return map[string]any{"completed": completed, "failed": failed, "results": results}, nil
	})
	if err != nil {
		return nil, err
	}
	tools = append(tools, delegateTool, batchTool)
	if t.Artifacts != nil {
		store := t.Artifacts
		readTool, rerr := core.NewTool[artifactReadArgs]("artifact_read", "Fetch the FULL content of a delegated output by artifact id. Delegate results above the size cap arrive as a preview plus an artifact reference — call this when the preview is not enough.", func(ctx context.Context, tc *core.ToolContext, args artifactReadArgs) (any, error) {
			a, gerr := store.Get(ctx, args.ID)
			if gerr != nil {
				return nil, gerr
			}
			return map[string]any{
				"id":      a.ID,
				"member":  a.Member,
				"task":    a.Task,
				"bytes":   a.Bytes,
				"content": a.Content,
			}, nil
		})
		if rerr != nil {
			return nil, rerr
		}
		tools = append(tools, readTool)
	}
	leader.Tools = tools
	if t.MaxIterations > 0 {
		leader.MaxIterations = t.MaxIterations
	}
	leader.Instructions = strings.TrimSpace(leader.Instructions) +
		"\n\nYou are the leader of a team. Team members:\n" + strings.Join(names, "\n") +
		"\n\nUse the `delegate` tool to hand tasks to members. Wait for their results, " +
		"synthesise them, and answer the user. Never claim work you did not do." +
		"\n\nWhen the request decomposes into independent subtasks (separate topics, sources, " +
		"files or perspectives), prefer ONE `delegate_batch` call over repeated `delegate` " +
		"calls: every entry runs concurrently. Give each delegation an objective (what done " +
		"means), an outputFormat, and enough shared context that members never duplicate " +
		"each other's work." +
		"\n\nScale effort to the request: simple factual asks need at most one delegation " +
		"with a few tool calls; broad comparisons merit a small batch (2-4 entries); reserve " +
		"large batches for genuinely wide, independent scopes. Stop as soon as you have " +
		"enough to answer." +
		(t.Instructions)
	if t.Artifacts != nil {
		leader.Instructions +=
			"\n\nLarge delegated outputs are stored as artifacts: you receive a preview plus " +
				"an artifact reference instead of the full text. Call `artifact_read` with the " +
				"id when you need the complete content."
	}
	return leader, nil
}

// Chat runs the team synchronously. With a Verifier set, the answer
// passes through the evaluator-optimizer loop before returning.
func (t *Team) Chat(ctx context.Context, input string, opts ...RunOptions) (*core.RunResult, error) {
	if strings.EqualFold(t.Process, "sequential") {
		res, err := t.runSequential(ctx, input, nil)
		if err != nil {
			return nil, err
		}
		return t.verify(ctx, input, res, func(feedback string) (*core.RunResult, error) {
			return t.runSequential(ctx, feedback, nil)
		})
	}
	leader, err := t.leaderAgent()
	if err != nil {
		return nil, err
	}
	res, err := leader.Chat(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	return t.verify(ctx, input, res, func(feedback string) (*core.RunResult, error) {
		return leader.Chat(ctx, feedback, opts...)
	})
}

// Stream runs the team and returns an event channel. When a Verifier is
// configured the run.complete event is held back, verification runs,
// and the final event carries the (possibly revised) result plus its
// `verification` metadata.
func (t *Team) Stream(ctx context.Context, input string, opts ...RunOptions) (<-chan core.RunEvent, error) {
	ch, err := t.startStream(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	if t.Verifier == nil {
		return ch, nil
	}
	out := make(chan core.RunEvent, 256)
	go func() {
		defer close(out)
		for ev := range ch {
			if ev.Type == core.EventRunComplete && ev.Result != nil && ev.Result.Status == core.RunStatusCompleted {
				final, _ := t.verify(ctx, input, ev.Result, func(feedback string) (*core.RunResult, error) {
					return t.rerunSync(ctx, feedback, opts)
				})
				ev.Result = final
			}
			out <- ev
		}
	}()
	return out, nil
}

// startStream is the transport-level run without verification.
func (t *Team) startStream(ctx context.Context, input string, opts ...RunOptions) (<-chan core.RunEvent, error) {
	if strings.EqualFold(t.Process, "sequential") {
		ch := make(chan core.RunEvent, 256)
		go func() {
			defer close(ch)
			_, _ = t.runSequential(ctx, input, func(ev core.RunEvent) { ch <- ev })
		}()
		return ch, nil
	}
	leader, err := t.leaderAgent()
	if err != nil {
		return nil, err
	}
	return leader.Stream(ctx, input, opts...)
}

// rerunSync produces a fresh answer for the verifier's feedback pass,
// whatever the process: hierarchical reruns the leader conversation;
// sequential reruns the chain.
func (t *Team) rerunSync(ctx context.Context, feedback string, opts []RunOptions) (*core.RunResult, error) {
	if strings.EqualFold(t.Process, "sequential") {
		return t.runSequential(ctx, feedback, nil)
	}
	leader, err := t.leaderAgent()
	if err != nil {
		return nil, err
	}
	return leader.Chat(ctx, feedback, opts...)
}

// minScore is the verifier pass threshold.
func (t *Team) minScore() float64 {
	if t.VerifyMinScore > 0 {
		return t.VerifyMinScore
	}
	return 0.7
}

// verifyRounds caps revision attempts.
func (t *Team) verifyRounds() int {
	if t.VerifyRounds > 0 {
		return t.VerifyRounds
	}
	return 1
}

// verify runs the evaluator-optimizer loop. The verifier judges the
// team's answer against its Instructions-as-rubric; below threshold
// each round sends feedback for a revision and keeps whichever answer
// scored higher. Judge or revision failures never fail the run — the
// best available answer returns with a `verification` metadata note.
func (t *Team) verify(ctx context.Context, input string, res *core.RunResult, rerun func(string) (*core.RunResult, error)) (*core.RunResult, error) {
	if t.Verifier == nil || res == nil || res.Status != core.RunStatusCompleted || res.Output == "" {
		return res, nil
	}
	min := t.minScore()
	vres, verr := eval.Judge(ctx, t.Verifier.Provider, input, t.Verifier.Instructions, res.Output, "")
	if verr != nil {
		setVerifyMeta(res, min, 0, 0, false, "verifier unavailable: "+verr.Error())
		return res, nil
	}
	score := vres.Score
	rounds := 0
	for rounds < t.verifyRounds() && score < min {
		rounds++
		feedback := fmt.Sprintf("%s\n\n[verification feedback] Your previous answer scored %.2f, below the %.2f threshold. Verifier notes: %s. Produce your revised final answer.",
			input, score, min, vres.Reason)
		rev, rerr := rerun(feedback)
		if rerr != nil || rev == nil || rev.Status != core.RunStatusCompleted || rev.Output == "" {
			setVerifyMeta(res, min, score, rounds-1, false, "revision failed; keeping first answer")
			return res, nil
		}
		vrev, jerr := eval.Judge(ctx, t.Verifier.Provider, input, t.Verifier.Instructions, rev.Output, "")
		if jerr != nil {
			setVerifyMeta(rev, min, score, rounds, false, "revised answer could not be judged; keeping it")
			return rev, nil
		}
		if vrev.Score >= score {
			res, score, vres = rev, vrev.Score, vrev
		}
	}
	note := ""
	if score < min {
		note = "still below threshold after revisions"
	}
	setVerifyMeta(res, min, score, rounds, score >= min, note)
	return res, nil
}

// setVerifyMeta attaches verification metadata to a result without
// mutating a map the producer may own.
func setVerifyMeta(res *core.RunResult, threshold, score float64, rounds int, passed bool, note string) {
	m := make(map[string]any, len(res.Metadata)+1)
	for k, v := range res.Metadata {
		m[k] = v
	}
	v := map[string]any{"threshold": threshold, "score": score, "rounds": rounds, "passed": passed}
	if note != "" {
		v["note"] = note
	}
	m["verification"] = v
	res.Metadata = m
}

// Resume continues an interrupted run with a human decision.
func (t *Team) Resume(ctx context.Context, decision core.ApprovalDecision) (*core.RunResult, error) {
	leader, err := t.leaderAgent()
	if err != nil {
		return nil, err
	}
	return leader.Resume(ctx, decision)
}

// runSequential executes the members in order, chaining outputs: each
// member's output becomes the next member's input. Events follow the
// same protocol as a normal run (delegate.start/end around each member,
// a final run.complete carrying the team result).
func (t *Team) runSequential(ctx context.Context, input string, emit func(core.RunEvent)) (*core.RunResult, error) {
	if len(t.Members) == 0 {
		return nil, core.NewError(core.KindAgent, "team "+t.Name+" has no members")
	}
	runID := newID("team")
	emitEv := func(ev core.RunEvent) {
		if emit != nil {
			emit(ev)
		}
	}
	emitEv(core.RunEvent{Type: core.EventRunStart, RunID: runID, Agent: t.Name})

	prompt := input
	var last *core.RunResult
	for _, m := range t.Members {
		if m == nil || m.Name == "" {
			continue
		}
		emitEv(core.RunEvent{Type: core.EventDelegateStart, RunID: runID, Agent: m.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q}`, prompt))})
		res, err := m.Chat(ctx, prompt, RunOptions{SessionID: runID + ":member:" + m.Name})
		if err != nil {
			emitEv(core.RunEvent{Type: core.EventRunError, RunID: runID, Agent: m.Name, Error: err.Error()})
			return nil, err
		}
		emitEv(core.RunEvent{Type: core.EventDelegateEnd, RunID: runID, Agent: m.Name, Data: json.RawMessage(fmt.Sprintf(`{"task":%q,"output":%q}`, prompt, res.Output))})
		prompt = res.Output
		last = res
	}
	if last == nil {
		return nil, core.NewError(core.KindAgent, "team "+t.Name+" has no members")
	}
	result := &core.RunResult{
		RunID:      last.RunID,
		Status:     last.Status,
		Output:     last.Output,
		Error:      last.Error,
		DurationMS: last.DurationMS,
		Metadata:   map[string]any{"team": t.Name, "process": "sequential", "members": memberNames(t.Members)},
	}
	emitEv(core.RunEvent{Type: core.EventRunComplete, RunID: runID, Agent: t.Name, Result: result})
	return result, nil
}

// memberNames returns the names of the team members, in declaration order.
func memberNames(members []*agent.Agent) []string {
	names := make([]string, 0, len(members))
	for _, m := range members {
		if m != nil && m.Name != "" {
			names = append(names, m.Name)
		}
	}
	return names
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
