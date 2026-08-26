package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/llm"
)

// PairInput is one head-to-head comparison: the current run's output
// against the stored baseline's output for the same scenario.
type PairInput struct {
	Scenario string // name for reporting
	Task     string // the original input
	Rubric   string // what "better" means (optional but recommended)
	Current  string
	Baseline string
}

// PairwiseOutcome is the judged result of one comparison.
type PairwiseOutcome struct {
	Scenario string `json:"scenario"`
	Winner   string `json:"winner"` // current | baseline | tie | error
	Reason   string `json:"reason,omitempty"`
}

// EloReport aggregates pairwise judgments into a rating for the
// current system against the stored baseline.
type EloReport struct {
	StartRating float64           `json:"startRating"`
	Rating      float64           `json:"rating"`
	K           float64           `json:"k"`
	Wins        int               `json:"wins"`
	Losses      int               `json:"losses"`
	Ties        int               `json:"ties"`
	JudgeErrors int               `json:"judgeErrors,omitempty"`
	Pairs       []PairwiseOutcome `json:"pairs"`
}

// CompareElo judges every pair head-to-head ("which output better
// satisfies the task/rubric?") and updates an Elo rating for the
// current system. The baseline is treated as a fixed opponent at
// StartRating, so the report reads directly as "are we better than
// the last accepted version". Judge failures are counted and skipped,
// never fatal — a partial tournament still reports.
func CompareElo(ctx context.Context, p llm.Provider, pairs []PairInput, startRating, k float64) (*EloReport, error) {
	if p == nil {
		return nil, fmt.Errorf("no provider for pairwise judging")
	}
	if startRating <= 0 {
		startRating = 1000
	}
	if k <= 0 {
		k = 32
	}
	report := &EloReport{StartRating: startRating, Rating: startRating, K: k}
	for _, pair := range pairs {
		outcome := PairwiseOutcome{Scenario: pair.Scenario}
		winner, reason, err := judgePairwise(ctx, p, pair)
		if err != nil {
			outcome.Winner = "error"
			outcome.Reason = err.Error()
			report.JudgeErrors++
		} else {
			outcome.Winner = winner
			outcome.Reason = reason
			switch winner {
			case "current":
				report.Wins++
				report.Rating += k * (1 - expectedScore(report.Rating, startRating))
			case "baseline":
				report.Losses++
				report.Rating -= k * expectedScore(report.Rating, startRating)
			default:
				report.Ties++
			}
		}
		report.Pairs = append(report.Pairs, outcome)
	}
	return report, nil
}

// BuildPairs matches current results against baseline outputs and
// scenario inputs by name, producing the comparison inputs for
// CompareElo. Scenarios without a baseline counterpart are skipped.
func BuildPairs(scs []Scenario, results, baseline []*Result) []PairInput {
	baseByName := make(map[string]*Result, len(baseline))
	for _, b := range baseline {
		baseByName[b.Name] = b
	}
	scByName := make(map[string]Scenario, len(scs))
	for _, sc := range scs {
		scByName[sc.Name] = sc
	}
	pairs := make([]PairInput, 0, len(results))
	for _, r := range results {
		b, ok := baseByName[r.Name]
		if !ok || r.Name == "" {
			continue
		}
		in := PairInput{Scenario: r.Name, Current: r.Output, Baseline: b.Output}
		if sc, ok := scByName[r.Name]; ok {
			in.Task = sc.Input
			if sc.Judge != nil {
				in.Rubric = sc.Judge.Rubric
			}
		}
		pairs = append(pairs, in)
	}
	return pairs
}

// expectedScore is the standard Elo expectation for A vs B.
func expectedScore(ratingA, ratingB float64) float64 {
	return 1.0 / (1.0 + math.Pow(10, (ratingB-ratingA)/400))
}

func judgePairwise(ctx context.Context, p llm.Provider, pair PairInput) (string, string, error) {
	prompt := "You are a rigorous eval judge comparing two AI outputs.\n" +
		"Decide which output better satisfies the task" + rubricClause(pair.Rubric) + ".\n\n" +
		"TASK:\n" + pair.Task + "\n\n" +
		"OUTPUT A (candidate):\n" + pair.Current + "\n\n" +
		"OUTPUT B (baseline):\n" + pair.Baseline + "\n\n" +
		`Reply with ONLY JSON, no prose: {"winner": "A"|"B"|"tie", "reason": "one short sentence"}`
	req := llm.ChatRequest{
		Model:       p.Model(),
		Messages:    []core.Message{core.NewUserMessage(prompt)},
		Temperature: floatPtr(0),
	}
	resp, err := p.Chat(ctx, req)
	if err != nil {
		return "", "", err
	}
	content := strings.TrimSpace(resp.Content)
	start, end := strings.Index(content, "{"), strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return "", "", fmt.Errorf("pairwise judge returned no JSON: %q", truncate(content, 200))
	}
	var v struct {
		Winner string `json:"winner"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(content[start:end+1]), &v); err != nil {
		return "", "", fmt.Errorf("pairwise judge JSON invalid: %v", err)
	}
	switch strings.ToUpper(strings.TrimSpace(v.Winner)) {
	case "A":
		return "current", v.Reason, nil
	case "B":
		return "baseline", v.Reason, nil
	case "TIE":
		return "tie", v.Reason, nil
	default:
		return "", "", fmt.Errorf("pairwise judge winner %q invalid", v.Winner)
	}
}

func rubricClause(rubric string) string {
	if rubric == "" {
		return ""
	}
	return " (rubric: " + rubric + ")"
}
