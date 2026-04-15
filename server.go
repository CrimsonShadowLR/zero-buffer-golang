package main

import (
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	heartbeatInterval = 30 * time.Second
	pongDeadline      = 60 * time.Second
)

// handleConn manages the full lifecycle of one WebSocket connection.
func handleConn(conn *websocket.Conn, engine *GameEngine, mgr *GameStateManager) {
	sessionID := mgr.CreateSession(conn)
	log.Printf("client connected: %s", sessionID)

	defer func() {
		mgr.DeleteSession(conn)
		conn.Close()
		log.Printf("client disconnected: %s", sessionID)
	}()

	conn.SetReadLimit(64 * 1024)
	conn.SetReadDeadline(time.Now().Add(pongDeadline))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(pongDeadline))
		return nil
	})

	// Heartbeat goroutine — sends a ping every 30s.
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for range ticker.C {
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		}
	}()

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}
		route(conn, msg, sessionID, engine, mgr)
	}
}

// route decodes a binary frame and dispatches to the appropriate handler.
func route(conn *websocket.Conn, data []byte, sessionID string, engine *GameEngine, mgr *GameStateManager) {
	m, err := decode(data)
	if err != nil {
		sendError(conn, ErrInvalidMessage, "invalid message encoding")
		return
	}

	msgType, ok := intField(m, "type")
	if !ok {
		sendError(conn, ErrInvalidMessage, "missing type field")
		return
	}

	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic in handler for type %d: %v", msgType, r)
			sendError(conn, ErrInternal, "internal error")
		}
	}()

	var handlerErr error
	switch int(msgType) {
	case MsgPlayRound:
		handlerErr = handlePlayRound(conn, m, sessionID, engine, mgr)
	case MsgResetGame:
		handlerErr = handleResetGame(conn, m, sessionID, mgr)
	case MsgGetStats:
		handlerErr = handleGetStats(conn, mgr)
	case MsgGetHistory:
		handlerErr = handleGetHistory(conn, m, mgr)
	default:
		sendError(conn, ErrInvalidMessage, "unknown message type")
		return
	}

	if handlerErr != nil {
		if ge, ok := handlerErr.(*GameError); ok {
			sendError(conn, ge.Code, ge.Message)
		} else {
			log.Printf("unexpected error: %v", handlerErr)
			sendError(conn, ErrInternal, "internal error")
		}
	}
}

// handlePlayRound processes a PLAY_ROUND message.
func handlePlayRound(conn *websocket.Conn, m map[string]any, sessionID string, engine *GameEngine, mgr *GameStateManager) error {
	betAmount, ok := intField(m, "betAmount")
	if !ok || betAmount <= 0 {
		return &GameError{ErrInvalidBetAmount, "betAmount must be a positive integer"}
	}

	riskLevelRaw, ok := intField(m, "riskLevel")
	if !ok {
		return &GameError{ErrInvalidRiskLevel, "riskLevel is required"}
	}
	riskLevel := int(riskLevelRaw)
	if _, valid := riskConfigs[riskLevel]; !valid {
		return &GameError{ErrInvalidRiskLevel, "invalid risk level"}
	}

	state, ok := mgr.GetState(conn)
	if !ok {
		return &GameError{ErrInternal, "session not found"}
	}

	if betAmount > state.CurrentBalance {
		return &GameError{ErrInsufficientBal, "insufficient balance"}
	}

	isWin, multiplier, payout, err := engine.Play(betAmount, riskLevel)
	if err != nil {
		return err
	}

	balanceAfter := state.CurrentBalance + payout - betAmount

	round := GameRound{
		RoundID:      roundID(),
		Timestamp:    time.Now().UnixMilli(),
		RiskLevel:    riskLevel,
		BetAmount:    betAmount,
		IsWin:        isWin,
		Multiplier:   multiplier,
		Payout:       payout,
		BalanceAfter: balanceAfter,
	}

	if err := mgr.UpdateBalance(conn, balanceAfter); err != nil {
		return err
	}
	if err := mgr.RecordRound(conn, round); err != nil {
		return err
	}

	state, _ = mgr.GetState(conn)

	resp := map[string]any{
		"type":         MsgRoundResult,
		"roundId":      round.RoundID,
		"timestamp":    round.Timestamp,
		"isWin":        round.IsWin,
		"multiplier":   round.Multiplier,
		"payout":       round.Payout,
		"balanceAfter": round.BalanceAfter,
		"stats":        state.Stats,
	}
	return sendMsg(conn, resp)
}

// handleResetGame processes a RESET_GAME message.
func handleResetGame(conn *websocket.Conn, m map[string]any, sessionID string, mgr *GameStateManager) error {
	initialBalance, ok := intField(m, "initialBalance")
	if !ok {
		return &GameError{ErrInvalidBetAmount, "initialBalance is required"}
	}

	mgr.ResetSession(conn, initialBalance)

	state, ok := mgr.GetState(conn)
	if !ok {
		return &GameError{ErrInternal, "session not found"}
	}

	resp := map[string]any{
		"type":       MsgStateUpdate,
		"balance":    state.CurrentBalance,
		"roundCount": state.TotalRounds,
		"stats":      state.Stats,
	}
	return sendMsg(conn, resp)
}

// handleGetStats processes a GET_STATS message.
func handleGetStats(conn *websocket.Conn, mgr *GameStateManager) error {
	state, ok := mgr.GetState(conn)
	if !ok {
		return &GameError{ErrInternal, "session not found"}
	}

	resp := map[string]any{
		"type":  MsgStatsResp,
		"stats": state.Stats,
	}
	return sendMsg(conn, resp)
}

// handleGetHistory processes a GET_HISTORY message.
func handleGetHistory(conn *websocket.Conn, m map[string]any, mgr *GameStateManager) error {
	limit := int64(50)
	if l, ok := intField(m, "limit"); ok && l > 0 {
		limit = l
	}
	if limit > MaxHistorySize {
		limit = MaxHistorySize
	}

	rounds := mgr.GetHistory(conn, int(limit))

	resp := map[string]any{
		"type":   MsgHistoryResp,
		"rounds": rounds,
	}
	return sendMsg(conn, resp)
}

// sendMsg encodes v as MessagePack and sends a binary frame.
func sendMsg(conn *websocket.Conn, v any) error {
	buf, err := encode(v)
	if err != nil {
		return err
	}
	return conn.WriteMessage(websocket.BinaryMessage, buf)
}

// sendError encodes and sends a typed ERROR response.
func sendError(conn *websocket.Conn, code int, message string) {
	resp := map[string]any{
		"type":    MsgError,
		"code":    code,
		"message": message,
	}
	if buf, err := encode(resp); err == nil {
		conn.WriteMessage(websocket.BinaryMessage, buf) //nolint:errcheck
	}
}
