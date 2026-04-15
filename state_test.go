package main

import (
	"net"
	"testing"

	"github.com/gorilla/websocket"
)

// mockConn returns a *websocket.Conn whose pointer value is unique — used as a map key.
// We never actually call any websocket methods on it in state tests.
func mockConn() *websocket.Conn {
	// websocket.Conn is an unexported struct; allocate via a server/client pair.
	// For state tests we only need the pointer identity, so use a pipe.
	serverConn, clientConn := net.Pipe()
	go func() { serverConn.Close() }()
	// Wrap the net.Conn in a gorilla websocket.Conn (internal constructor).
	// Since we cannot instantiate directly, use newConn workaround: just
	// create distinct pointers via a thin net.Conn-based WebSocket handshake
	// would be overkill here — instead use httptest (see server_test.go).
	//
	// For state_test we use a different approach: cast a *net.Conn pointer.
	// Because connKey = *websocket.Conn and we only use pointer equality as
	// a map key, we can create a fake *websocket.Conn from an unsafe pointer.
	// However, the cleanest approach that avoids unsafe is to use the real
	// websocket upgrader in a test server — but that belongs to server_test.
	//
	// Here we simply allocate distinct websocket.Conn values via new().
	_ = clientConn
	return new(websocket.Conn)
}

func TestCreateSession(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)

	id := mgr.CreateSession(conn)
	if id == "" {
		t.Fatal("expected non-empty session ID")
	}

	state, ok := mgr.GetState(conn)
	if !ok {
		t.Fatal("session not found after creation")
	}
	if state.CurrentBalance != 0 {
		t.Errorf("initial balance: got %d, want 0", state.CurrentBalance)
	}
	if state.Count != 0 {
		t.Errorf("initial history count: got %d, want 0", state.Count)
	}
	if state.SessionID != id {
		t.Errorf("session ID mismatch: got %s, want %s", state.SessionID, id)
	}
}

func TestGetStateUnknownConn(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)

	_, ok := mgr.GetState(conn)
	if ok {
		t.Error("expected false for unknown connection")
	}
}

func TestDeleteSession(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)

	mgr.CreateSession(conn)
	mgr.DeleteSession(conn)

	_, ok := mgr.GetState(conn)
	if ok {
		t.Error("expected session to be deleted")
	}
}

func TestUniqueSessionIDs(t *testing.T) {
	mgr := NewGameStateManager()
	connA := new(websocket.Conn)
	connB := new(websocket.Conn)

	idA := mgr.CreateSession(connA)
	idB := mgr.CreateSession(connB)

	if idA == idB {
		t.Error("session IDs must be unique per connection")
	}
}

func TestRecordRound(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)
	mgr.CreateSession(conn)
	mgr.UpdateBalance(conn, 10000)

	round := GameRound{
		RoundID:      1,
		BetAmount:    500,
		IsWin:        true,
		Multiplier:   2.0,
		Payout:       1000,
		BalanceAfter: 10500,
	}

	if err := mgr.RecordRound(conn, round); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}

	state, _ := mgr.GetState(conn)
	if state.Count != 1 {
		t.Errorf("count: got %d, want 1", state.Count)
	}
	if state.Stats.TotalRounds != 1 {
		t.Errorf("stats.TotalRounds: got %d, want 1", state.Stats.TotalRounds)
	}
	if state.Stats.Wins != 1 {
		t.Errorf("stats.Wins: got %d, want 1", state.Stats.Wins)
	}
	if state.Stats.TotalWagered != 500 {
		t.Errorf("stats.TotalWagered: got %d, want 500", state.Stats.TotalWagered)
	}
	if state.Stats.TotalPayout != 1000 {
		t.Errorf("stats.TotalPayout: got %d, want 1000", state.Stats.TotalPayout)
	}
}

func TestStatsAccumulation(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)
	mgr.CreateSession(conn)
	mgr.UpdateBalance(conn, 10000)

	// Round 1: win
	mgr.RecordRound(conn, GameRound{BetAmount: 200, IsWin: true, Payout: 400})
	// Round 2: loss
	mgr.RecordRound(conn, GameRound{BetAmount: 300, IsWin: false, Payout: 0})

	state, _ := mgr.GetState(conn)
	s := state.Stats

	if s.TotalRounds != 2 {
		t.Errorf("TotalRounds: got %d, want 2", s.TotalRounds)
	}
	if s.Wins != 1 || s.Losses != 1 {
		t.Errorf("Wins/Losses: got %d/%d, want 1/1", s.Wins, s.Losses)
	}
	if s.TotalWagered != 500 {
		t.Errorf("TotalWagered: got %d, want 500", s.TotalWagered)
	}
	if s.TotalPayout != 400 {
		t.Errorf("TotalPayout: got %d, want 400", s.TotalPayout)
	}
	if s.NetPnL != -100 {
		t.Errorf("NetPnL: got %d, want -100", s.NetPnL)
	}
	expectedWinRate := 0.5
	if s.WinRate != expectedWinRate {
		t.Errorf("WinRate: got %v, want %v", s.WinRate, expectedWinRate)
	}
}

func TestHistoryLimit(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)
	mgr.CreateSession(conn)

	for i := range 10 {
		mgr.RecordRound(conn, GameRound{RoundID: int64(i + 1), BetAmount: 100})
	}

	history := mgr.GetHistory(conn, 3)
	if len(history) != 3 {
		t.Errorf("GetHistory(3): got %d rounds, want 3", len(history))
	}
	// Should return the 3 most recent: rounds 8, 9, 10
	if history[2].RoundID != 10 {
		t.Errorf("last history entry: got RoundID %d, want 10", history[2].RoundID)
	}
}

func TestHistoryOrder(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)
	mgr.CreateSession(conn)

	for i := range 5 {
		mgr.RecordRound(conn, GameRound{RoundID: int64(i + 1)})
	}

	history := mgr.GetHistory(conn, 5)
	for i, r := range history {
		if r.RoundID != int64(i+1) {
			t.Errorf("history[%d]: got RoundID %d, want %d", i, r.RoundID, i+1)
		}
	}
}

func TestCircularBufferWrap(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)
	mgr.CreateSession(conn)

	// Write 1001 rounds — the first one should be overwritten
	for i := range 1001 {
		mgr.RecordRound(conn, GameRound{RoundID: int64(i + 1)})
	}

	history := mgr.GetHistory(conn, MaxHistorySize)
	if len(history) != MaxHistorySize {
		t.Errorf("expected %d rounds after wrap, got %d", MaxHistorySize, len(history))
	}
	// Oldest surviving round is RoundID 2 (round 1 was overwritten)
	if history[0].RoundID != 2 {
		t.Errorf("oldest after wrap: got RoundID %d, want 2", history[0].RoundID)
	}
	// Newest is RoundID 1001
	if history[MaxHistorySize-1].RoundID != 1001 {
		t.Errorf("newest after wrap: got RoundID %d, want 1001", history[MaxHistorySize-1].RoundID)
	}
}

func TestResetSession(t *testing.T) {
	mgr := NewGameStateManager()
	conn := new(websocket.Conn)
	mgr.CreateSession(conn)
	mgr.UpdateBalance(conn, 10000)

	for range 5 {
		mgr.RecordRound(conn, GameRound{BetAmount: 100, IsWin: true, Payout: 200})
	}

	mgr.ResetSession(conn, 50000)

	state, _ := mgr.GetState(conn)
	if state.CurrentBalance != 50000 {
		t.Errorf("balance after reset: got %d, want 50000", state.CurrentBalance)
	}
	if state.Count != 0 {
		t.Errorf("history count after reset: got %d, want 0", state.Count)
	}
	if state.TotalRounds != 0 {
		t.Errorf("TotalRounds after reset: got %d, want 0", state.TotalRounds)
	}
	if state.Stats.Wins != 0 {
		t.Errorf("Stats.Wins after reset: got %d, want 0", state.Stats.Wins)
	}
}

func TestSessionCount(t *testing.T) {
	mgr := NewGameStateManager()

	if mgr.SessionCount() != 0 {
		t.Errorf("initial count: got %d, want 0", mgr.SessionCount())
	}

	connA := new(websocket.Conn)
	connB := new(websocket.Conn)
	mgr.CreateSession(connA)
	mgr.CreateSession(connB)

	if mgr.SessionCount() != 2 {
		t.Errorf("after 2 creates: got %d, want 2", mgr.SessionCount())
	}

	mgr.DeleteSession(connA)
	if mgr.SessionCount() != 1 {
		t.Errorf("after 1 delete: got %d, want 1", mgr.SessionCount())
	}
}
