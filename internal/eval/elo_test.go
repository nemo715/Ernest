package eval

import (
	"context"
	"math"
	"testing"

	"github.com/nemo715/Ernest/internal/llm"
)

func TestCompareEloMathAndErrors(t *testing.T) {
	// Judge script: current wins, then baseline wins, then a tie, then
	// an invalid verdict (counted, skipped).
	p := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"winner":"A","reason":"sharper"}`, FinishReason: "stop"},
		{Content: `{"winner":"B","reason":"baseline covered more"}`, FinishReason: "stop"},
		{Content: `{"winner":"tie","reason":"equivalent"}`, FinishReason: "stop"},
		{Content: `{"winner":"banana","reason":"???"}`, FinishReason: "stop"},
	}})
	pairs := []PairInput{
		{Scenario: "s1", Task: "t1", Current: "c1", Baseline: "b1"},
		{Scenario: "s2", Task: "t2", Current: "c2", Baseline: "b2"},
		{Scenario: "s3", Task: "t3", Current: "c3", Baseline: "b3"},
		{Scenario: "s4", Task: "t4", Current: "c4", Baseline: "b4"},
	}
	rep, err := CompareElo(context.Background(), p, pairs, 1000, 32)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Wins != 1 || rep.Losses != 1 || rep.Ties != 1 || rep.JudgeErrors != 1 {
		t.Fatalf("report = %+v", rep)
	}
	// Win then loss is NOT net-zero: after the win the expected score
	// rises above 0.5, so the following loss costs more than it paid.
	// Exact: +16, then -32*E(1016,1000) = -16.7363...
	want := 1016.0 - 32*expectedScore(1016, 1000)
	if math.Abs(rep.Rating-want) > 1e-9 {
		t.Fatalf("rating = %f, want %f", rep.Rating, want)
	}
	if rep.Rating >= 1000 {
		t.Fatalf("a win followed by a loss must land below start (asymmetry): %f", rep.Rating)
	}
	// The invalid-verdict pair is reported, not dropped.
	if rep.Pairs[3].Winner != "error" {
		t.Fatalf("pairs[3] = %+v", rep.Pairs[3])
	}
}

func TestEloAsymmetricScores(t *testing.T) {
	// Two straight wins from 1200 against a 1000-rated baseline must
	// gain less than 32 per win (expected score > 0.5).
	p := llm.NewMock(llm.MockConfig{Script: []llm.MockTurn{
		{Content: `{"winner":"A"}`, FinishReason: "stop"},
		{Content: `{"winner":"A"}`, FinishReason: "stop"},
	}})
	rep, err := CompareElo(context.Background(), p, []PairInput{{}, {}}, 1200, 32)
	if err != nil {
		t.Fatal(err)
	}
	gain := rep.Rating - 1200
	if gain <= 0 || gain >= 64 {
		t.Fatalf("gain = %f, want between 0 and 64", gain)
	}
}


func TestBuildPairs(t *testing.T) {
	scs := []Scenario{
		{Name: "math", Input: "2+2", Judge: &JudgeConfig{Rubric: "exact"}},
		{Name: "only-current"},
	}
	results := []*Result{
		{Name: "math", Output: "4"},
		{Name: "only-current", Output: "x"},
		{Name: "", Output: "skip-unnamed"},
	}
	baseline := []*Result{
		{Name: "math", Output: "four"},
		{Name: "gone-from-current", Output: "ignored"},
	}
	pairs := BuildPairs(scs, results, baseline)
	if len(pairs) != 1 {
		t.Fatalf("pairs = %+v", pairs)
	}
	p := pairs[0]
	if p.Scenario != "math" || p.Task != "2+2" || p.Rubric != "exact" || p.Current != "4" || p.Baseline != "four" {
		t.Fatalf("pair = %+v", p)
	}
}
