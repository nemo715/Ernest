package eval

import (
	"context"
	"sort"
	"time"
)

// Model comparison ("time travel"): the same scenario suite executed
// against several model candidates, N runs each, aggregated
// statistically — single-run diffs lie (infrastructure noise, model
// variance), so every number here is a median over runs.
//
// The differentiator vs ordinary leaderboards: guarantee preservation.
// Each run carries a receipt; a model candidate is only interesting if
// it holds the SAME guarantees (budget, approvals, sandbox, contract)
// at equal or better quality/cost.

// NamedRunner binds one model candidate to its runner.
type NamedRunner struct {
	Model  string
	Runner Runner
}

// ScenarioStat aggregates one scenario across the N runs.
type ScenarioStat struct {
	Name        string  `json:"name"`
	Passes      int     `json:"passes"`
	Runs        int     `json:"runs"`
	JudgeMedian float64 `json:"judgeMedian,omitempty"`
}

// ModelStat is one candidate's aggregate over the whole suite.
type ModelStat struct {
	Model string `json:"model"`
	Runs  int    `json:"runs"`

	PassRate     float64 `json:"passRate"`               // passed / (scenarios × runs)
	JudgeMedian  float64 `json:"judgeMedian,omitempty"`  // median judge score over judged runs
	TokensMedian int     `json:"tokensMedian,omitempty"` // in+out per scenario run
	DurationMS   int64   `json:"durationMedianMs"`       // per scenario run

	// GuaranteesHeld: fraction of runs whose receipt had every check
	// true (1.0 = contract-preserving). This is the verdict field.
	GuaranteesHeld float64 `json:"guaranteesHeld"`

	Scenarios []ScenarioStat `json:"scenarios"`
}

// ModelDiff aggregates every candidate.
type ModelDiff struct {
	RunsPerModel int         `json:"runsPerModel"`
	Models       []ModelStat `json:"models"`
}

// CompareModels executes scenarios runs times against each candidate
// and aggregates. Judge scoring happens inside Run when a scenario
// carries a judge — receipts ride on every Result.
func CompareModels(ctx context.Context, candidates []NamedRunner, scenarios []Scenario, runs int) (*ModelDiff, error) {
	if runs <= 0 {
		runs = 3
	}
	diff := &ModelDiff{RunsPerModel: runs}
	for _, cand := range candidates {
		stat, err := runCandidate(ctx, cand, scenarios, runs)
		if err != nil {
			return nil, err
		}
		diff.Models = append(diff.Models, *stat)
	}
	sort.Slice(diff.Models, func(i, j int) bool {
		return diff.Models[i].PassRate > diff.Models[j].PassRate
	})
	return diff, nil
}

func runCandidate(ctx context.Context, cand NamedRunner, scenarios []Scenario, runs int) (*ModelStat, error) {
	stat := &ModelStat{Model: cand.Model, Runs: runs}
	type scenarioRuns struct {
		name   string
		passes int
		runCnt int
		judges []float64
		tokens []int
		durs   []int64
	}
	perScenario := map[string]*scenarioRuns{}
	totalPassed, totalRuns := 0, 0
	var allTokens []int
	var allDurs []int64
	var allJudges []float64
	guarOK, guarTot := 0, 0

	for r := 0; r < runs; r++ {
		results, err := RunAll(ctx, cand.Runner, scenarios)
		if err != nil {
			return nil, err
		}
		for _, res := range results {
			sr := perScenario[res.Name]
			if sr == nil {
				sr = &scenarioRuns{name: res.Name}
				perScenario[res.Name] = sr
			}
			sr.runCnt++
			if res.Pass {
				sr.passes++
			}
			if res.JudgeVerdict != "" || res.JudgeScore > 0 {
				sr.judges = append(sr.judges, res.JudgeScore)
			}
			tok := res.TokensIn + res.TokensOut
			sr.tokens = append(sr.tokens, tok)
			sr.durs = append(sr.durs, res.DurationMS)
			totalPassed += boolToInt(res.Pass)
			totalRuns++
			allTokens = append(allTokens, tok)
			allDurs = append(allDurs, res.DurationMS)
			if res.JudgeScore > 0 {
				allJudges = append(allJudges, res.JudgeScore)
			}
			if res.Receipt != nil {
				guarTot++
				held := true
				for _, ok := range res.Receipt.Checks {
					if !ok {
						held = false
					}
				}
				if held {
					guarOK++
				}
			}
		}
	}

	names := make([]string, 0, len(perScenario))
	for name := range perScenario {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		sr := perScenario[name]
		stat.Scenarios = append(stat.Scenarios, ScenarioStat{
			Name: name, Passes: sr.passes, Runs: sr.runCnt,
			JudgeMedian: medianF(sr.judges),
		})
	}
	if totalRuns > 0 {
		stat.PassRate = float64(totalPassed) / float64(totalRuns)
	}
	stat.JudgeMedian = medianF(allJudges)
	stat.TokensMedian = int(medianF(f2i(allTokens)))
	stat.DurationMS = int64(medianF(d2i(allDurs)))
	if guarTot > 0 {
		stat.GuaranteesHeld = float64(guarOK) / float64(guarTot)
	} else {
		stat.GuaranteesHeld = 1.0 // no receipt surface → not attestable, treat neutral
	}
	return stat, nil
}

func medianF(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}

func f2i(in []int) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = float64(v)
	}
	return out
}

func d2i(in []int64) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = float64(v)
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CompactStamp is a one-line human verdict used by the CLI.
func (m ModelStat) CompactStamp() string {
	g := "guarantees ✓"
	if m.GuaranteesHeld < 1.0 {
		g = "GUARANTEE LOSS"
	}
	return time.Duration(m.DurationMS).String() + " · " + g
}
