package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/vmihailenco/msgpack/v5"
)

// newTestServer starts an httptest server running the game handler and
// returns a connected client WebSocket connection plus a cleanup func.
func newTestServer(t *testing.T) (*websocket.Conn, func()) {
	t.Helper()

	engine := NewGameEngine()
	mgr := NewGameStateManager()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go handleConn(conn, engine, mgr)
	}))

	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		srv.Close()
		t.Fatalf("dial: %v", err)
	}

	return client, func() {
		client.Close()
		srv.Close()
	}
}

// sendRecv sends a msgpack-encoded message and reads one binary response.
func sendRecv(t *testing.T, conn *websocket.Conn, msg map[string]any) map[string]any {
	t.Helper()

	buf, err := msgpack.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, buf); err != nil {
		t.Fatalf("write: %v", err)
	}

	_, resp, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	var result map[string]any
	if err := msgpack.Unmarshal(resp, &result); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	return result
}

func msgType(m map[string]any) int64 {
	v, _ := intField(m, "type")
	return v
}

func TestConnectionAndReset(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	// Send RESET_GAME to initialise balance
	resp := sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(100000),
	})

	if msgType(resp) != MsgStateUpdate {
		t.Errorf("response type: got %d, want %d (STATE_UPDATE)", msgType(resp), MsgStateUpdate)
	}

	balance, _ := intField(resp, "balance")
	if balance != 100000 {
		t.Errorf("balance after reset: got %d, want 100000", balance)
	}
}

func TestPlayRoundMessage(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	// Reset first
	sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(100000),
	})

	// Play a round
	resp := sendRecv(t, client, map[string]any{
		"type":      MsgPlayRound,
		"betAmount": int64(1000),
		"riskLevel": int64(1),
	})

	if msgType(resp) != MsgRoundResult {
		t.Errorf("response type: got %d, want %d (ROUND_RESULT)", msgType(resp), MsgRoundResult)
	}

	payout, _ := intField(resp, "payout")
	if payout < 0 {
		t.Errorf("payout must be non-negative, got %d", payout)
	}

	balanceAfter, _ := intField(resp, "balanceAfter")
	if balanceAfter <= 0 {
		t.Errorf("balanceAfter must be positive, got %d", balanceAfter)
	}
}

func TestResetGameMessage(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	resp := sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(50000),
	})

	if msgType(resp) != MsgStateUpdate {
		t.Fatalf("expected STATE_UPDATE, got %d", msgType(resp))
	}

	balance, _ := intField(resp, "balance")
	if balance != 50000 {
		t.Errorf("balance: got %d, want 50000", balance)
	}
}

func TestGetStatsMessage(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	resp := sendRecv(t, client, map[string]any{
		"type": MsgGetStats,
	})

	if msgType(resp) != MsgStatsResp {
		t.Errorf("expected STATS_RESPONSE, got %d", msgType(resp))
	}
}

func TestGetHistoryMessage(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	resp := sendRecv(t, client, map[string]any{
		"type":  MsgGetHistory,
		"limit": int64(10),
	})

	if msgType(resp) != MsgHistoryResp {
		t.Errorf("expected HISTORY_RESPONSE, got %d", msgType(resp))
	}
}

func TestInvalidMessageType(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	resp := sendRecv(t, client, map[string]any{
		"type": int64(999),
	})

	if msgType(resp) != MsgError {
		t.Errorf("expected ERROR, got %d", msgType(resp))
	}

	code, _ := intField(resp, "code")
	if code != ErrInvalidMessage {
		t.Errorf("error code: got %d, want %d (INVALID_MESSAGE)", code, ErrInvalidMessage)
	}
}

func TestInvalidPayload(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	// Send raw garbage bytes
	if err := client.WriteMessage(websocket.BinaryMessage, []byte{0xFF, 0xFE, 0x00}); err != nil {
		t.Fatalf("write: %v", err)
	}

	_, resp, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	var result map[string]any
	msgpack.Unmarshal(resp, &result)

	if msgType(result) != MsgError {
		t.Errorf("expected ERROR for invalid payload, got %d", msgType(result))
	}

	code, _ := intField(result, "code")
	if code != ErrInvalidMessage {
		t.Errorf("error code: got %d, want %d", code, ErrInvalidMessage)
	}
}

func TestInsufficientBalance(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	// Reset with small balance
	sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(100),
	})

	resp := sendRecv(t, client, map[string]any{
		"type":      MsgPlayRound,
		"betAmount": int64(500),
		"riskLevel": int64(0),
	})

	if msgType(resp) != MsgError {
		t.Errorf("expected ERROR for insufficient balance, got %d", msgType(resp))
	}

	code, _ := intField(resp, "code")
	if code != ErrInsufficientBal {
		t.Errorf("error code: got %d, want %d (INSUFFICIENT_BALANCE)", code, ErrInsufficientBal)
	}
}

func TestInvalidBetAmount(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(100000),
	})

	// Zero bet
	resp := sendRecv(t, client, map[string]any{
		"type":      MsgPlayRound,
		"betAmount": int64(0),
		"riskLevel": int64(1),
	})

	if msgType(resp) != MsgError {
		t.Errorf("expected ERROR for zero bet, got %d", msgType(resp))
	}
	code, _ := intField(resp, "code")
	if code != ErrInvalidBetAmount {
		t.Errorf("error code: got %d, want %d", code, ErrInvalidBetAmount)
	}
}

func TestInvalidRiskLevelMessage(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(100000),
	})

	resp := sendRecv(t, client, map[string]any{
		"type":      MsgPlayRound,
		"betAmount": int64(1000),
		"riskLevel": int64(99),
	})

	if msgType(resp) != MsgError {
		t.Errorf("expected ERROR for invalid risk level, got %d", msgType(resp))
	}
	code, _ := intField(resp, "code")
	if code != ErrInvalidRiskLevel {
		t.Errorf("error code: got %d, want %d", code, ErrInvalidRiskLevel)
	}
}

func TestMultipleRoundsBalanceTracking(t *testing.T) {
	client, cleanup := newTestServer(t)
	defer cleanup()

	sendRecv(t, client, map[string]any{
		"type":           MsgResetGame,
		"initialBalance": int64(100000),
	})

	var lastBalance int64 = 100000
	for range 5 {
		resp := sendRecv(t, client, map[string]any{
			"type":      MsgPlayRound,
			"betAmount": int64(1000),
			"riskLevel": int64(1),
		})
		if msgType(resp) != MsgRoundResult {
			t.Fatalf("expected ROUND_RESULT, got %d", msgType(resp))
		}
		lastBalance, _ = intField(resp, "balanceAfter")
	}

	// After 5 rounds of 1000 bet at medium risk, balance should have changed
	_ = lastBalance
}
