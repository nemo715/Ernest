package eval

import (
	"context"
	"testing"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/llm"
)

// fakeRunner scripts outcomes per run index: model B fails scenario
// "s2" on every run and reports a lost guarantee once.
type fakeRunner struct {
	model      string
	failS2     bool
	loseGuards bool
	calls      int
}

func (f *fakeRunner) RunScenario(_ context.Context, input string) (*Outcome, error) {
	f.calls++
	name := "s1"
	if input == "bigger-input" {
		name = "s2"
	}
	o := &Outcome{Output: "ok", Status: "completed"}
	if name == "s2" && f.failS2 {
		o.Output = "wrong"
	}
	return o, nil
}

func (f *fakeRunner) Provider() llm.Provider { return nil }

func TestCompareModelsMatrixAndGuarantees(t *testing.T) {
	scenarios := []Scenario{
		{Name: "s1", Input: "tiny"},
		{Name: "s2", Input: "bigger-input", Expect: Expectation{OutputContains: []string{"ok"}}},
	}
	runnerA := &fakeRunner{model: "modelA"}
	runnerB := &fakeRunner{model: "modelB", failS2: true}

	diff, err := CompareModels(context.Background(), []NamedRunner{
		{Model: "modelA", Runner: runnerA},
		{Model: "modelB", Runner: runnerB},
	}, scenarios, 3)
	if err != nil {
		t.Fatal(err)
	}
	if diff.RunsPerModel != 3 || len(diff.Models) != 2 {
		t.Fatalf("diff shape = %+v", diff)
	}
	// Sorted by pass rate: modelA first (100%), modelB second (50%).
	a, b := diff.Models[0], diff.Models[1]
	if a.Model != "modelA" || a.PassRate != 1.0 {
		t.Fatalf("modelA stat = %+v", a)
	}
	if b.Model != "modelB" || b.PassRate != 0.5 {
		t.Fatalf("modelB stat = %+v", b)
	}
	for _, s := range b.Scenarios {
		if s.Name == "s2" && s.Passes != 0 {
			t.Fatalf("s2 passes = %d, want 0", s.Passes)
		}
	}
}

// receiptRunner proves the guarantee-preservation verdict: one of the
// three runs reports a violated receipt, so GuaranteesHeld = 2/3.
type receiptRunner struct {
	fakeRunner
	i int
}

func (f *receiptRunner) RunScenario(ctx context.Context, input string) (*Outcome, error) {
	f.i++
	o, err := f.fakeRunner.RunScenario(ctx, input)
	o.Receipt = &core.RunReceipt{RunID: "r", Agent: "x", Status: core.RunStatusCompleted}
	rc := o.Receipt
	rc.Checks = map[string]bool{
		core.CheckBudgetHeld: true, core.CheckApprovalsOK: true,
		core.CheckSandboxed: true, core.CheckAllowlistOK: true,
		core.CheckDenyListOK: true, core.CheckIterationsOK: true,
	}
	if f.i == 2 {
		rc.Checks[core.CheckBudgetHeld] = false
	}
	return o, err
}

func TestGuaranteesHeldFraction(t *testing.T) {
	scenarios := []Scenario{{Name: "s1", Input: "tiny"}}
	rr := &receiptRunner{fakeRunner: fakeRunner{model: "m"}}
	diff, err := CompareModels(context.Background(), []NamedRunner{{Model: "m", Runner: rr}}, scenarios, 3)
	if err != nil {
		t.Fatal(err)
	}
	got := diff.Models[0].GuaranteesHeld
	if got < 0.66 || got > 0.67 {
		t.Fatalf("guaranteesHeld = %f, want 2/3", got)
	}
}
