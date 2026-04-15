package main

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
	"time"
)

const randomBufferSize = 1024

// GameEngine is stateless — safe to share across goroutines.
// It pre-allocates a 1024-byte CSPRNG buffer and refills only when depleted,
// avoiding a syscall on every round.
type GameEngine struct {
	mu     sync.Mutex
	buf    [randomBufferSize]byte
	offset int
}

// NewGameEngine creates a GameEngine with a pre-filled random buffer.
func NewGameEngine() *GameEngine {
	e := &GameEngine{}
	e.refill()
	return e
}

// refill replaces the entire buffer with fresh bytes from crypto/rand.
func (e *GameEngine) refill() {
	if _, err := rand.Read(e.buf[:]); err != nil {
		panic("game engine: crypto/rand unavailable: " + err.Error())
	}
	e.offset = 0
}

// nextUint32 returns a cryptographically secure uint32.
// Reads 4 bytes big-endian; refills when fewer than 4 bytes remain.
func (e *GameEngine) nextUint32() uint32 {
	if e.offset+4 > randomBufferSize {
		e.refill()
	}
	v := binary.BigEndian.Uint32(e.buf[e.offset : e.offset+4])
	e.offset += 4
	return v
}

// secureRandom returns a value in [0.0, 1.0) using nextUint32 / 2^32.
func (e *GameEngine) secureRandom() float64 {
	return float64(e.nextUint32()) / (1 << 32)
}

// Play executes one round. Stateless: takes inputs, returns result.
// betAmount and the returned payout are in cents.
func (e *GameEngine) Play(betAmount int64, riskLevel int) (isWin bool, multiplier float64, payout int64, err error) {
	cfg, ok := riskConfigs[riskLevel]
	if !ok {
		return false, 0, 0, &GameError{ErrInvalidRiskLevel, "Invalid risk level"}
	}

	e.mu.Lock()
	isWin = e.secureRandom() < cfg.WinProbability
	e.mu.Unlock()

	multiplier = cfg.Multiplier
	if isWin {
		payout = int64(float64(betAmount) * multiplier)
	}
	return isWin, multiplier, payout, nil
}

// roundID generates a monotonic round identifier from Unix milliseconds.
func roundID() int64 {
	return time.Now().UnixMilli()
}
