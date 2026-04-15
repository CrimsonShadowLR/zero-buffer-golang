package main

import (
	"sync"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// GameStateManager holds all active sessions keyed by WebSocket connection.
// All exported methods are safe for concurrent use.
type GameStateManager struct {
	mu       sync.RWMutex
	sessions map[connKey]*GameState
}

// NewGameStateManager creates an empty manager.
func NewGameStateManager() *GameStateManager {
	return &GameStateManager{
		sessions: make(map[connKey]*GameState),
	}
}

// CreateSession initialises a session with zero balance and returns its ID.
func (m *GameStateManager) CreateSession(conn *websocket.Conn) string {
	id := uuid.NewString()
	m.mu.Lock()
	m.sessions[conn] = &GameState{
		SessionID:      id,
		CurrentBalance: 0,
	}
	m.mu.Unlock()
	return id
}

// GetState returns the session state for conn, or false if not found.
func (m *GameStateManager) GetState(conn *websocket.Conn) (*GameState, bool) {
	m.mu.RLock()
	s, ok := m.sessions[conn]
	m.mu.RUnlock()
	return s, ok
}

// DeleteSession removes the session for conn.
func (m *GameStateManager) DeleteSession(conn *websocket.Conn) {
	m.mu.Lock()
	delete(m.sessions, conn)
	m.mu.Unlock()
}

// ResetSession clears history and stats, sets a new balance, keeps session ID.
func (m *GameStateManager) ResetSession(conn *websocket.Conn, initialBalance int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[conn]
	if !ok {
		return
	}
	s.CurrentBalance = initialBalance
	s.TotalRounds = 0
	s.Head = 0
	s.Count = 0
	s.Stats = GameStats{}
}

// RecordRound appends a round to the circular history buffer and updates stats.
func (m *GameStateManager) RecordRound(conn *websocket.Conn, round GameRound) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[conn]
	if !ok {
		return &GameError{ErrInternal, "session not found"}
	}

	// Circular buffer write
	s.History[s.Head] = round
	s.Head = (s.Head + 1) % MaxHistorySize
	if s.Count < MaxHistorySize {
		s.Count++
	}

	s.TotalRounds++
	updateStats(&s.Stats, round)
	return nil
}

// GetHistory returns up to limit rounds ordered oldest to newest.
func (m *GameStateManager) GetHistory(conn *websocket.Conn, limit int) []GameRound {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[conn]
	if !ok {
		return nil
	}

	available := s.Count
	if limit < available {
		available = limit
	}

	result := make([]GameRound, available)
	for i := range available {
		idx := (s.Head - available + i + MaxHistorySize) % MaxHistorySize
		result[i] = s.History[idx]
	}
	return result
}

// UpdateBalance sets the current balance directly (used after ResetSession).
func (m *GameStateManager) UpdateBalance(conn *websocket.Conn, balance int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[conn]
	if !ok {
		return &GameError{ErrInternal, "session not found"}
	}
	s.CurrentBalance = balance
	return nil
}

// SessionCount returns the number of active sessions.
func (m *GameStateManager) SessionCount() int {
	m.mu.RLock()
	n := len(m.sessions)
	m.mu.RUnlock()
	return n
}

// updateStats applies a completed round's results to the aggregate stats.
func updateStats(stats *GameStats, round GameRound) {
	stats.TotalRounds++
	if round.IsWin {
		stats.Wins++
	} else {
		stats.Losses++
	}
	stats.TotalWagered += round.BetAmount
	stats.TotalPayout += round.Payout
	stats.NetPnL = stats.TotalPayout - stats.TotalWagered
	if stats.TotalRounds > 0 {
		stats.WinRate = float64(stats.Wins) / float64(stats.TotalRounds)
	}
}
