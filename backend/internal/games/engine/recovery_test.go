package engine

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
)

func TestTerminateStuckBotOnlyMatchBroadcastsSpectators(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mm := NewMatchManager(nil, nil, Config{AppEnv: config.EnvProd}, logger)
	broadcaster := &captureBroadcaster{messages: make(map[int64][]any)}
	mm.SetBroadcaster(broadcaster)

	var lobbyEvents int
	mm.SetOnLobbyChanged(func(gameCode string, reason string) {
		lobbyEvents++
	})

	game := &fakeCardGame{}
	if err := game.Init([]int64{101, 102}); err != nil {
		t.Fatalf("init game: %v", err)
	}
	am := &activeMatch{
		id:               77,
		gameCode:         "fake_cards",
		stake:            decimal.RequireFromString("0.50"),
		playerIDs:        []int64{101, 102},
		isBotOnly:        true,
		game:             game,
		startedAt:        time.Now().UTC().Add(-9 * time.Minute),
		lastActivityAt:   time.Now().UTC().Add(-1 * time.Minute),
		spectators:       map[int64]struct{}{999: {}},
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}
	mm.registerActiveMatch(am)

	snaps := mm.SnapshotActiveMatches()
	if len(snaps) != 1 || !snaps[0].IsBotOnly {
		t.Fatalf("expected 1 bot-only snapshot, got %+v", snaps)
	}

	if err := mm.TerminateStuckMatch(context.Background(), 77, "bot_stuck"); err != nil {
		t.Fatalf("TerminateStuckMatch failed: %v", err)
	}
	if mm.HasActiveMatch(77) {
		t.Fatalf("expected match 77 removed from memory")
	}
	if len(broadcaster.messages[999]) == 0 {
		t.Fatalf("expected spectator 999 to receive match_finished broadcast")
	}
	if lobbyEvents == 0 {
		t.Fatalf("expected lobby changed notification")
	}
}

func TestTerminateStuckRefusesHumanMatch(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mm := NewMatchManager(nil, nil, Config{AppEnv: config.EnvProd}, logger)
	game := &fakeCardGame{}
	_ = game.Init([]int64{101, 202})
	am := &activeMatch{
		id:               88,
		gameCode:         "fake_cards",
		playerIDs:        []int64{101, 202},
		isBotOnly:        false,
		game:             game,
		spectators:       make(map[int64]struct{}),
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}
	mm.registerActiveMatch(am)

	if err := mm.TerminateStuckMatch(context.Background(), 88, "bot_stuck"); err != ErrForbidden {
		t.Fatalf("expected ErrForbidden for human match, got %v", err)
	}
}
