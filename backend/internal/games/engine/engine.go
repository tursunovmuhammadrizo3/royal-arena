package engine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/shopspring/decimal"
)

var ErrInvalidTimeControl = errors.New("time_control_sec must be 180, 300, or 600")

type Result struct {
	Finished      bool  `json:"finished"`
	WinnerID      int64 `json:"winner_id,omitempty"`
	IsDraw        bool  `json:"is_draw,omitempty"`
	WagerEligible bool  `json:"wager_eligible"`
}

type GameEngine interface {
	Code() string
	Init(playerIDs []int64) error
	ApplyMove(playerID int64, rawPayload json.RawMessage) (Result, error)
	CurrentTurn() int64
	StateForPlayer(playerID int64) any
	Serialize() (json.RawMessage, error)
}

type ClockedGame interface {
	SetTimeControl(sec int) error
	ClockState() (timeControlSec int, whiteTimeMs int64, blackTimeMs int64, turnStartedAtUnixMs int64)
	CheckTimeout() (Result, bool)
}

type Factory func() GameEngine

type Broadcaster interface {
	SendToUser(userID int64, payload any)
}

type OnMatchFinished func(ctx context.Context, matchID int64, result Result)

type OnMatchTurn func(matchID int64, gameCode string, turnUserID int64, game GameEngine)

type OnTableCreated func(matchID int64, gameCode string, creatorID int64, stake decimal.Decimal)
