package poker

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
)

func TestPokerBotTopUpAndStuckWatchdogRecovery(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pm := NewManager(nil, nil, ManagerConfig{
		AppEnv:        config.EnvProd,
		NextHandDelay: 10 * time.Second,
	}, logger)
	defer pm.Stop()

	tbl := newTable(TableConfig{
		ID:              1,
		Name:            "Test 5-Max",
		MaxSeats:        5,
		SmallBlind:      decimal.RequireFromString("0.05"),
		BigBlind:        decimal.RequireFromString("0.10"),
		MinBuyIn:        decimal.RequireFromString("2.00"),
		MaxBuyIn:        decimal.RequireFromString("10.00"),
		RakePct:         decimal.RequireFromString("5.00"),
		RakeCap:         decimal.RequireFromString("0.50"),
		TurnSeconds:     20,
		TimeBankSeconds: 30,
		IsActive:        true,
	})
	tbl.seats[0] = &seatState{
		index:        0,
		userID:       1,
		username:     "bot_alpha",
		isBot:        true,
		lockedBuyIn:  decimal.Zero,
		stack:        decimal.Zero,
		isSittingOut: true,
	}
	tbl.seats[1] = &seatState{
		index:        1,
		userID:       2,
		username:     "bot_beta",
		isBot:        true,
		lockedBuyIn:  decimal.Zero,
		stack:        decimal.RequireFromString("5.00"),
		isSittingOut: false,
	}
	tbl.idleSince = time.Now().UTC().Add(-20 * time.Second)
	pm.mu.Lock()
	pm.tables[1] = tbl
	pm.mu.Unlock()

	recovered := pm.ReattachOrCleanBotSeats(context.Background())
	if recovered != 1 {
		t.Fatalf("expected 1 recovered poker table, got %d", recovered)
	}

	tbl.mu.Lock()
	if tbl.seats[0].isSittingOut || !tbl.seats[0].stack.GreaterThan(decimal.Zero) {
		tbl.mu.Unlock()
		t.Fatalf("expected busted sitting-out bot to be topped up and active")
	}
	tbl.mu.Unlock()

	acted, err := pm.ForceAdvanceOrDeal(1, time.Now().UTC())
	if err != nil || !acted {
		t.Fatalf("expected ForceAdvanceOrDeal to deal a hand, acted=%v err=%v", acted, err)
	}

	snaps := pm.SnapshotTables()
	if len(snaps) != 1 || !snaps[0].HandActive {
		t.Fatalf("expected active hand after recovery, got %+v", snaps)
	}

	tbl.mu.Lock()
	firstTurn := tbl.seats[tbl.actionSeat].userID
	tbl.lastActivityAt = time.Now().UTC().Add(-30 * time.Second)
	tbl.mu.Unlock()

	acted, err = pm.ForceAdvanceOrDeal(1, time.Now().UTC())
	if err != nil || !acted {
		t.Fatalf("expected ForceAdvanceOrDeal to advance stalled bot turn=%d, acted=%v err=%v", firstTurn, acted, err)
	}
}

func TestPokerFullBotVsBotHandCompletesCleanly(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pm := NewManager(nil, nil, ManagerConfig{
		AppEnv:        config.EnvProd,
		NextHandDelay: 5 * time.Second,
	}, logger)
	defer pm.Stop()

	tbl := newTable(TableConfig{
		ID:              2,
		Name:            "Bot Hand Table",
		MaxSeats:        5,
		SmallBlind:      decimal.RequireFromString("0.05"),
		BigBlind:        decimal.RequireFromString("0.10"),
		MinBuyIn:        decimal.RequireFromString("2.00"),
		MaxBuyIn:        decimal.RequireFromString("10.00"),
		RakePct:         decimal.RequireFromString("5.00"),
		RakeCap:         decimal.RequireFromString("0.50"),
		TurnSeconds:     20,
		TimeBankSeconds: 30,
		IsActive:        true,
	})
	pm.mu.Lock()
	pm.tables[2] = tbl
	pm.mu.Unlock()

	if err := pm.SeatHouseBot(context.Background(), 2, 0, 10, "bot_a", decimal.RequireFromString("5.00")); err != nil {
		t.Fatalf("seat bot_a: %v", err)
	}
	if err := pm.SeatHouseBot(context.Background(), 2, 1, 11, "bot_b", decimal.RequireFromString("5.00")); err != nil {
		t.Fatalf("seat bot_b: %v", err)
	}

	finished := make(chan struct{}, 1)
	pm.SetOnHousePokerHandFinished(func(tableID int64, state TableView) {
		select {
		case finished <- struct{}{}:
		default:
		}
	})

	for step := 0; step < 20; step++ {
		view, err := pm.GetTableState(2, 0)
		if err != nil {
			t.Fatalf("GetTableState: %v", err)
		}
		if !view.HandActive {
			break
		}
		heroView, err := pm.GetTableState(2, view.CurrentTurn)
		if err != nil {
			t.Fatalf("GetTableState hero: %v", err)
		}
		action := "fold"
		if heroView.CanCheck {
			action = "check"
		} else {
			toCall, _ := decimal.NewFromString(heroView.ToCall)
			if toCall.LessThanOrEqual(decimal.RequireFromString("0.10")) {
				action = "call"
			}
		}
		if err := pm.ApplyHouseBotAction(context.Background(), 2, view.CurrentTurn, action, decimal.Zero); err != nil {
			t.Fatalf("ApplyHouseBotAction step %d failed: %v", step, err)
		}
	}

	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected poker hand to finish and notify callback")
	}
}
