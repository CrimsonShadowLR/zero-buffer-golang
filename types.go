package main

import "github.com/gorilla/websocket"

// Message types — client to server
const (
	MsgPlayRound  = 1
	MsgGetHistory = 2
	MsgGetStats   = 3
	MsgResetGame  = 4
)

// Message types — server to client
const (
	MsgRoundResult  = 101
	MsgHistoryResp  = 102
	MsgStatsResp    = 103
	MsgError        = 104
	MsgStateUpdate  = 105
)

// Error codes
const (
	ErrInvalidMessage   = 1000
	ErrInvalidBetAmount = 1001
	ErrInsufficientBal  = 1002
	ErrInvalidRiskLevel = 1003
	ErrInternal         = 5000
)

const MaxHistorySize = 1000

// RiskConfig holds the multiplier and win probability for a risk level.
type RiskConfig struct {
	Multiplier     float64
	WinProbability float64
}

var riskConfigs = map[int]RiskConfig{
	0: {1.5, 0.70},
	1: {2.0, 0.50},
	2: {3.0, 0.33},
	3: {5.0, 0.20},
}

// GameError carries an error code understood by the protocol.
type GameError struct {
	Code    int
	Message string
}

func (e *GameError) Error() string { return e.Message }

// GameRound is one completed round, stored in history and sent to the client.
type GameRound struct {
	RoundID      int64   `msgpack:"roundId"`
	Timestamp    int64   `msgpack:"timestamp"`
	RiskLevel    int     `msgpack:"riskLevel"`
	BetAmount    int64   `msgpack:"betAmount"`
	IsWin        bool    `msgpack:"isWin"`
	Multiplier   float64 `msgpack:"multiplier"`
	Payout       int64   `msgpack:"payout"`
	BalanceAfter int64   `msgpack:"balanceAfter"`
}

// GameStats holds aggregate statistics for a session.
type GameStats struct {
	TotalRounds  int64   `msgpack:"totalRounds"`
	Wins         int64   `msgpack:"wins"`
	Losses       int64   `msgpack:"losses"`
	TotalWagered int64   `msgpack:"totalWagered"`
	TotalPayout  int64   `msgpack:"totalPayout"`
	NetPnL       int64   `msgpack:"netPnL"`
	WinRate      float64 `msgpack:"winRate"`
}

// GameState is all mutable state for one connected session.
type GameState struct {
	SessionID      string
	CurrentBalance int64
	TotalRounds    int64
	History        [MaxHistorySize]GameRound
	Head           int // next write index (circular buffer)
	Count          int // filled slots, capped at MaxHistorySize
	Stats          GameStats
}

// connKey wraps *websocket.Conn so it can be used as a map key safely.
// We use the pointer value directly since each connection is unique.
type connKey = *websocket.Conn
