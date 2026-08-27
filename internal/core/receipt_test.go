package core

import (
	"encoding/json"
	"testing"
)

func TestReceiptHashDeterministicAndSensitive(t *testing.T) {
	r := RunReceipt{
		RunID: "run_1", Agent: "assistant", Status: RunStatusCompleted,
		Checks:   map[string]bool{CheckBudgetHeld: true, CheckSandboxed: true},
		Calls:    []ReceiptCall{{Name: "calculator", Args: json.RawMessage(`{"expression":"2+2"}`)}},
		TokensIn: 10, TokensOut: 5,
	}
	h1 := ReceiptHash(r)
	h2 := ReceiptHash(r)
	if h1 != h2 || len(h1) != len("sha256:")+64 {
		t.Fatalf("hash unstable or wrong length: %q vs %q", h1, h2)
	}

	// Any fact change must change the hash.
	r.TokensOut = 6
	if ReceiptHash(r) == h1 {
		t.Fatal("hash insensitive to token change")
	}
	r.TokensOut = 5
	r.Calls[0].Blocked = true
	if ReceiptHash(r) == h1 {
		t.Fatal("hash insensitive to call change")
	}
	r.Calls[0].Blocked = false
	r.Checks[CheckBudgetHeld] = false
	if ReceiptHash(r) == h1 {
		t.Fatal("hash insensitive to check change")
	}
}
