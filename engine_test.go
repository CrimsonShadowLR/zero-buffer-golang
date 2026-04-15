package main

import (
	"testing"
)

func TestPlayRoundStructure(t *testing.T) {
	engine := NewGameEngine()
	isWin, multiplier, payout, err := engine.Play(1000, 1)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if multiplier <= 0 {
		t.Errorf("expected positive multiplier, got %v", multiplier)
	}
	if payout < 0 {
		t.Errorf("expected non-negative payout, got %d", payout)
	}
	if isWin && payout == 0 {
		t.Errorf("expected non-zero payout on win")
	}
	if !isWin && payout != 0 {
		t.Errorf("expected zero payout on loss, got %d", payout)
	}
}

func TestWinCalculation(t *testing.T) {
	engine := NewGameEngine()
	const bet = int64(1000)

	// Run up to 200 rounds to find a win (medium risk: 50% chance)
	found := false
	for range 200 {
		isWin, multiplier, payout, err := engine.Play(bet, 1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if isWin {
			expectedPayout := int64(float64(bet) * multiplier)
			if payout != expectedPayout {
				t.Errorf("win payout: got %d, want %d", payout, expectedPayout)
			}
			found = true
			break
		}
	}
	if !found {
		t.Error("no win found in 200 rounds — RNG may be broken")
	}
}

func TestLossCalculation(t *testing.T) {
	engine := NewGameEngine()
	const bet = int64(1000)

	found := false
	for range 200 {
		isWin, _, payout, err := engine.Play(bet, 1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !isWin {
			if payout != 0 {
				t.Errorf("loss payout: got %d, want 0", payout)
			}
			found = true
			break
		}
	}
	if !found {
		t.Error("no loss found in 200 rounds — RNG may be broken")
	}
}

func TestAllRiskLevels(t *testing.T) {
	engine := NewGameEngine()
	for riskLevel := range 4 {
		_, multiplier, _, err := engine.Play(1000, riskLevel)
		if err != nil {
			t.Errorf("risk level %d: unexpected error: %v", riskLevel, err)
		}
		if multiplier != riskConfigs[riskLevel].Multiplier {
			t.Errorf("risk level %d: multiplier got %v, want %v", riskLevel, multiplier, riskConfigs[riskLevel].Multiplier)
		}
	}
}

func TestInvalidRiskLevel(t *testing.T) {
	engine := NewGameEngine()
	_, _, _, err := engine.Play(1000, 99)
	if err == nil {
		t.Fatal("expected error for invalid risk level, got nil")
	}
	ge, ok := err.(*GameError)
	if !ok {
		t.Fatalf("expected *GameError, got %T", err)
	}
	if ge.Code != ErrInvalidRiskLevel {
		t.Errorf("error code: got %d, want %d", ge.Code, ErrInvalidRiskLevel)
	}
}

// TestBufferRefill crosses the 256-read boundary (1024 bytes / 4 bytes per uint32).
// Verifies the buffer is refilled transparently at 260 rounds.
func TestBufferRefill(t *testing.T) {
	engine := NewGameEngine()
	for i := range 300 {
		_, _, _, err := engine.Play(500, 0)
		if err != nil {
			t.Fatalf("round %d: unexpected error: %v", i, err)
		}
	}
}
