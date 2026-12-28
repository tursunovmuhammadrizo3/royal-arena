package bots

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	"pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
)

const (
	schedulerTickInterval   = 15 * time.Second
	watchdogTickInterval    = 15 * time.Second
	schedulerAliveWindow    = 45 * time.Second
	staleWaitingTableMaxAge = 2 * time.Minute
	botVsBotStuckIdle       = 25 * time.Second
	botVsBotNudgeGrace      = 10 * time.Second
	botVsBotMaxDuration     = 8 * time.Minute
	botVsHumanStuckIdle     = 15 * time.Second
	pokerHandStuckIdle      = 25 * time.Second
	pokerTableIdleMax       = 15 * time.Second
	botVsBotMinThinkMs      = 1500
	botVsBotMaxThinkMs      = 4000
	pokerBotMinThinkMs      = 1500
	pokerBotMaxThinkMs      = 4000
	moveHistoryWindow       = 5 * time.Minute
	jitterMinSeconds        = 180
	jitterMaxSeconds        = 420
	sharkCacheTTL           = 15 * time.Second
)

var tashkentZone = time.FixedZone("Asia/Tashkent", 5*3600)

type gameActivityPlan struct {
	waiting int
	live    int
}

type circadianActivityPlan struct {
	targetOnlineBots int
	pokerActiveSeats int
	pokerTables      int
	games            map[string]gameActivityPlan
}

type sharkCacheEntry struct {
	blocked   bool
	expiresAt time.Time
}

type reservation struct {
	mode     SkillMode
	reserved decimal.Decimal
	humanID  int64
}

type pokerSeatSession struct {
	tableID   int64
	botUserID int64
	leaveAt   time.Time
}

type RuntimeHealth struct {
	SchedulerAlive          bool
	LastSchedulerTickAt     *time.Time
	LastBotMoveAt           *time.Time
	MovesLast5m             int
	WatchdogRecoveriesToday int
}

type RecoveryResult struct {
	CleanedMatches       int `json:"cleaned_matches"`
	RecoveredPokerTables int `json:"recovered_poker_tables"`
	ActiveTablesAfter    int `json:"active_tables_after"`
}

type Scheduler struct {
	ctx          context.Context
	cancel       context.CancelFunc
	pool         *pgxpool.Pool
	governor     *Governor
	matchManager *engine.MatchManager
	pokerManager *poker.Manager
	logger       *slog.Logger

	recoverWakeCh chan struct{}

	mu                    sync.Mutex
	paused                bool
	botsByID              map[int64]BotRecord
	botList               []BotRecord
	matchReservations     map[int64]reservation
	pokerHandReservations map[int64]reservation
	pokerSessions         map[int64]pokerSeatSession
	pendingTables         map[int64]struct{}
	sharkCache            map[int64]sharkCacheEntry
	cachedPlan            circadianActivityPlan
	nextJitterAt          time.Time
	wg                    sync.WaitGroup

	metricsMu               sync.Mutex
	schedulerAlive          bool
	lastSchedulerTickAt     time.Time
	lastBotMoveAt           time.Time
	recentMoveTimestamps    []time.Time
	watchdogRecoveriesToday int
	watchdogDayKey          string
}

func NewScheduler(
	parentCtx context.Context,
	pool *pgxpool.Pool,
	governor *Governor,
	matchManager *engine.MatchManager,
	pokerManager *poker.Manager,
	bots []BotRecord,
	logger *slog.Logger,
) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	byID := make(map[int64]BotRecord, len(bots))
	list := make([]BotRecord, len(bots))
	copy(list, bots)
	for _, b := range bots {
		byID[b.UserID] = b
	}
	return &Scheduler{
		ctx:                   ctx,
		cancel:                cancel,
		pool:                  pool,
		governor:              governor,
		matchManager:          matchManager,
		pokerManager:          pokerManager,
		logger:                logger,
		recoverWakeCh:         make(chan struct{}, 1),
		botsByID:              byID,
		botList:               list,
		matchReservations:     make(map[int64]reservation),
		pokerHandReservations: make(map[int64]reservation),
		pokerSessions:         make(map[int64]pokerSeatSession),
		pendingTables:         make(map[int64]struct{}),
		sharkCache:            make(map[int64]sharkCacheEntry),
		watchdogDayKey:        time.Now().UTC().Format("2006-01-02"),
	}
}

func (s *Scheduler) Start() {
	if s.matchManager != nil {
		s.matchManager.SetOnHouseTableCreated(s.OnTableCreated)
		s.matchManager.SetOnHouseMatchTurn(s.OnMatchTurn)
		s.matchManager.SetOnHumanJoinedHouseTable(s.OnHumanJoinedHouseTable)
		s.matchManager.SetHouseMatchSettler(s.OnHouseMatchSettled)
		if s.governor != nil {
			s.matchManager.SetBotJoinGate(s.governor.CanBotJoin1v1)
			s.matchManager.SetBotRematchGate(func(ctx context.Context, humanID int64, _ int64, stake decimal.Decimal, isFreeGame bool) (bool, error) {
				if isFreeGame {
					settings, err := s.governor.GetSettings(ctx)
					if err != nil {
						return false, err
					}
					return settings.Enabled, nil
				}
				return s.governor.CanBotJoin1v1(ctx, humanID, stake)
			})
		}
	}
	if s.pokerManager != nil {
		s.pokerManager.SetOnHousePokerTurn(s.OnPokerTurn)
		s.pokerManager.SetOnHousePokerHandFinished(s.OnPokerHandFinished)
		s.pokerManager.SetHouseHandSettler(s.OnHousePokerHandSettled)
	}

	recoveryCtx, cancelRecovery := context.WithTimeout(s.ctx, 15*time.Second)
	if res, err := s.RecoverOrphanedState(recoveryCtx); err != nil {
		s.logger.Error("bot_startup_recovery_failed", "error", err)
	} else {
		s.logger.Info("bot_startup_recovery_completed",
			"cleaned_matches", res.CleanedMatches,
			"recovered_poker_tables", res.RecoveredPokerTables,
			"active_tables_after", res.ActiveTablesAfter,
		)
	}
	cancelRecovery()

	s.metricsMu.Lock()
	s.schedulerAlive = true
	s.metricsMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		runSupervised(s.ctx, s.logger, "bot_scheduler_loop", defaultSupervisorBackoff, s.schedulerLoop)
		s.metricsMu.Lock()
		s.schedulerAlive = false
		s.metricsMu.Unlock()
	}()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		runSupervised(s.ctx, s.logger, "bot_watchdog_loop", defaultSupervisorBackoff, s.watchdogLoop)
	}()
}

func (s *Scheduler) Stop() {
	s.cancel()
	s.wg.Wait()
	s.metricsMu.Lock()
	s.schedulerAlive = false
	s.metricsMu.Unlock()
}

func (s *Scheduler) PauseAndClearRuntime() {
	s.mu.Lock()
	s.paused = true
	clear(s.matchReservations)
	clear(s.pokerHandReservations)
	clear(s.pokerSessions)
	clear(s.pendingTables)
	clear(s.sharkCache)
	s.nextJitterAt = time.Time{}
	s.mu.Unlock()

	if s.matchManager != nil {
		s.matchManager.ClearAllMatches()
	}
	if s.pokerManager != nil {
		s.pokerManager.ClearAllTables()
	}
}

func (s *Scheduler) ResumeAfterReset() {
	s.mu.Lock()
	s.paused = false
	s.nextJitterAt = time.Time{}
	clear(s.sharkCache)
	s.mu.Unlock()
	s.wakeScheduler()
}

func (s *Scheduler) isPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

func (s *Scheduler) IsBot(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.botsByID[userID]
	return ok
}

func (s *Scheduler) HealthSnapshot() RuntimeHealth {
	now := time.Now().UTC()
	s.metricsMu.Lock()
	defer s.metricsMu.Unlock()

	s.pruneMoveTimestampsLocked(now)
	s.syncWatchdogDayLocked(now)

	var lastTick *time.Time
	alive := s.schedulerAlive
	if !s.lastSchedulerTickAt.IsZero() {
		t := s.lastSchedulerTickAt
		lastTick = &t
		if now.Sub(s.lastSchedulerTickAt) > schedulerAliveWindow {
			alive = false
		}
	} else {
		alive = false
	}

	var lastMove *time.Time
	if !s.lastBotMoveAt.IsZero() {
		t := s.lastBotMoveAt
		lastMove = &t
	}

	return RuntimeHealth{
		SchedulerAlive:          alive,
		LastSchedulerTickAt:     lastTick,
		LastBotMoveAt:           lastMove,
		MovesLast5m:             len(s.recentMoveTimestamps),
		WatchdogRecoveriesToday: s.watchdogRecoveriesToday,
	}
}

func (s *Scheduler) recordSchedulerTick() {
	now := time.Now().UTC()
	s.metricsMu.Lock()
	s.schedulerAlive = true
	s.lastSchedulerTickAt = now
	s.metricsMu.Unlock()
}

func (s *Scheduler) recordBotMove() {
	now := time.Now().UTC()
	s.metricsMu.Lock()
	s.lastBotMoveAt = now
	s.recentMoveTimestamps = append(s.recentMoveTimestamps, now)
	s.pruneMoveTimestampsLocked(now)
	s.metricsMu.Unlock()
}

func (s *Scheduler) recordWatchdogRecovery(count int) {
	if count <= 0 {
		return
	}
	now := time.Now().UTC()
	s.metricsMu.Lock()
	s.syncWatchdogDayLocked(now)
	s.watchdogRecoveriesToday += count
	s.metricsMu.Unlock()
}

func (s *Scheduler) pruneMoveTimestampsLocked(now time.Time) {
	cutoff := now.Add(-moveHistoryWindow)
	idx := 0
	for idx < len(s.recentMoveTimestamps) && s.recentMoveTimestamps[idx].Before(cutoff) {
		idx++
	}
	if idx > 0 {
		copy(s.recentMoveTimestamps, s.recentMoveTimestamps[idx:])
		s.recentMoveTimestamps = s.recentMoveTimestamps[:len(s.recentMoveTimestamps)-idx]
	}
}

func (s *Scheduler) syncWatchdogDayLocked(now time.Time) {
	key := now.Format("2006-01-02")
	if s.watchdogDayKey != key {
		s.watchdogDayKey = key
		s.watchdogRecoveriesToday = 0
	}
}

func (s *Scheduler) wakeScheduler() {
	select {
	case s.recoverWakeCh <- struct{}{}:
	default:
	}
}

func (s *Scheduler) RecoverOrphanedState(ctx context.Context) (RecoveryResult, error) {
	rCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var result RecoveryResult
	var firstErr error

	if s.matchManager != nil {
		cleaned, err := s.matchManager.RecoverOrphanedBotMatches(rCtx, staleWaitingTableMaxAge)
		if err != nil {
			firstErr = err
			s.logger.Error("bot_recover_orphaned_matches_failed", "error", err)
		}
		result.CleanedMatches = cleaned
	}

	keepReserved := s.pruneStaleReservations()
	if s.governor != nil {
		if released, err := s.governor.ReleaseOrphanedReserve(rCtx, keepReserved); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			s.logger.Error("bot_release_orphaned_reserve_failed", "error", err)
		} else if released.GreaterThan(decimal.Zero) {
			s.logger.Info("bot_released_orphaned_reserve", "amount", released.StringFixed(moneyScale))
		}
	}

	if s.pokerManager != nil {
		result.RecoveredPokerTables = s.pokerManager.ReattachOrCleanBotSeats(rCtx)
		s.syncPokerSessionsFromLive()
	}

	if result.CleanedMatches > 0 || result.RecoveredPokerTables > 0 {
		s.recordWatchdogRecovery(result.CleanedMatches + result.RecoveredPokerTables)
	}

	s.wakeScheduler()
	result.ActiveTablesAfter = s.countActiveTables()
	return result, firstErr
}

func (s *Scheduler) pruneStaleReservations() decimal.Decimal {
	s.mu.Lock()
	defer s.mu.Unlock()

	keep := decimal.Zero
	for matchID, res := range s.matchReservations {
		if s.matchManager == nil || !s.matchManager.HasActiveMatch(matchID) {
			delete(s.matchReservations, matchID)
			continue
		}
		keep = keep.Add(res.reserved)
	}

	activeHands := make(map[int64]bool)
	if s.pokerManager != nil {
		for _, snap := range s.pokerManager.SnapshotTables() {
			if snap.HandActive {
				activeHands[snap.TableID] = true
			}
		}
	}
	for tableID, res := range s.pokerHandReservations {
		if !activeHands[tableID] {
			delete(s.pokerHandReservations, tableID)
			continue
		}
		keep = keep.Add(res.reserved)
	}
	return keep
}

func (s *Scheduler) syncPokerSessionsFromLive() {
	if s.pokerManager == nil {
		return
	}
	now := time.Now().UTC()
	live := make(map[int64]int64)
	for _, snap := range s.pokerManager.SnapshotTables() {
		for _, seat := range snap.Seats {
			if seat.Occupied && seat.IsBot {
				live[seat.UserID] = snap.TableID
			}
		}
	}

	s.mu.Lock()
	for botID, sess := range s.pokerSessions {
		tblID, ok := live[botID]
		if !ok || tblID != sess.tableID {
			delete(s.pokerSessions, botID)
		}
	}
	for botID, tblID := range live {
		if _, exists := s.pokerSessions[botID]; !exists {
			mins := 25
			if r, err := cryptoRoll(40); err == nil {
				mins += int(r)
			}
			s.pokerSessions[botID] = pokerSeatSession{
				tableID:   tblID,
				botUserID: botID,
				leaveAt:   now.Add(time.Duration(mins) * time.Minute),
			}
		}
	}
	s.mu.Unlock()
}

func (s *Scheduler) countActiveTables() int {
	total := 0
	if s.matchManager != nil {
		for _, snap := range s.matchManager.SnapshotActiveMatches() {
			if snap.IsBotOnly || snap.BotUserID > 0 {
				total++
			}
		}
	}
	if s.pokerManager != nil {
		for _, snap := range s.pokerManager.SnapshotTables() {
			if snap.IsActive && snap.BotCount > 0 {
				total++
			}
		}
	}
	return total
}

func (s *Scheduler) schedulerLoop(ctx context.Context) error {
	s.runSchedulerTick(ctx)

	ticker := time.NewTicker(schedulerTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.recoverWakeCh:
			s.runSchedulerTick(ctx)
		case <-ticker.C:
			s.runSchedulerTick(ctx)
		}
	}
}

func (s *Scheduler) runSchedulerTick(ctx context.Context) {
	if s.isPaused() {
		return
	}
	tickCtx, cancel := context.WithTimeout(ctx, defaultTickTimeout)
	defer cancel()

	s.recordSchedulerTick()
	s.reconcileAmbientMatches(tickCtx)
	s.reconcilePokerTables(tickCtx)
}

func (s *Scheduler) watchdogLoop(ctx context.Context) error {
	ticker := time.NewTicker(watchdogTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			tickCtx, cancel := context.WithTimeout(ctx, defaultTickTimeout)
			s.runWatchdog(tickCtx)
			cancel()
		}
	}
}

func (s *Scheduler) runWatchdog(ctx context.Context) {
	s.runWatchdogAt(ctx, time.Now().UTC())
}

func (s *Scheduler) runWatchdogAt(ctx context.Context, now time.Time) {
	if s.isPaused() {
		return
	}
	recoveries := 0

	if s.matchManager != nil {
		cleaned, err := s.matchManager.RecoverOrphanedBotMatches(ctx, staleWaitingTableMaxAge)
		if err != nil {
			s.logger.Warn("bot_watchdog_orphan_cleanup_failed", "error", err)
		} else if cleaned > 0 {
			s.logger.Info("bot_watchdog_cleaned_orphan_matches", "count", cleaned)
			recoveries += cleaned
		}

		for _, snap := range s.matchManager.SnapshotActiveMatches() {
			if snap.IsBotOnly {
				if !snap.StartedAt.IsZero() && now.Sub(snap.StartedAt) > botVsBotMaxDuration {
					if err := s.matchManager.TerminateStuckMatch(ctx, snap.MatchID, "max_duration"); err == nil {
						s.logger.Warn("bot_watchdog_terminated_max_duration", "match_id", snap.MatchID, "game", snap.GameCode)
						recoveries++
					}
					continue
				}
				if !snap.LastActivityAt.IsZero() && now.Sub(snap.LastActivityAt) > botVsBotStuckIdle {
					if snap.NudgeSentAt.IsZero() {
						s.matchManager.MarkMatchNudged(snap.MatchID, now)
						if snap.TurnUserID > 0 {
							if viewEng, gCode, ok := s.matchManager.GetMatchTurnSnapshot(snap.MatchID, snap.TurnUserID); ok {
								view := viewEng.StateForPlayer(snap.TurnUserID)
								mode := s.skillModeForBot(snap.MatchID, snap.TurnUserID)
								mID := snap.MatchID
								tUID := snap.TurnUserID
								safeGo(&s.wg, s.logger, "bot_watchdog_nudge", func() {
									s.execute1v1BotMove(mID, gCode, tUID, view, mode, true)
								})
								s.logger.Warn("bot_watchdog_nudged_bot_match", "match_id", snap.MatchID, "game", snap.GameCode, "turn_user_id", snap.TurnUserID)
								recoveries++
							}
						}
					} else if now.Sub(snap.NudgeSentAt) >= botVsBotNudgeGrace {
						if err := s.matchManager.TerminateStuckMatch(ctx, snap.MatchID, "bot_stuck"); err == nil {
							s.logger.Warn("bot_watchdog_terminated_stuck_match", "match_id", snap.MatchID, "game", snap.GameCode)
							recoveries++
						}
					}
				}
				continue
			}

			if snap.TurnUserID > 0 && s.IsBot(snap.TurnUserID) && !snap.LastActivityAt.IsZero() && now.Sub(snap.LastActivityAt) > botVsHumanStuckIdle {
				if viewEng, gCode, ok := s.matchManager.GetMatchTurnSnapshot(snap.MatchID, snap.TurnUserID); ok {
					view := viewEng.StateForPlayer(snap.TurnUserID)
					mode := s.skillModeForBot(snap.MatchID, snap.TurnUserID)
					if s.execute1v1BotMoveWithCtx(ctx, snap.MatchID, gCode, snap.TurnUserID, view, mode, true) {
						s.logger.Warn("bot_watchdog_forced_human_match_move", "match_id", snap.MatchID, "game", snap.GameCode, "bot_id", snap.TurnUserID)
						recoveries++
					}
				}
			}
		}
	}

	if s.pokerManager != nil {
		for _, tbl := range s.pokerManager.SnapshotTables() {
			if !tbl.IsActive || tbl.OccupiedCount < 2 {
				continue
			}
			if tbl.HandActive {
				if !tbl.LastActivityAt.IsZero() && now.Sub(tbl.LastActivityAt) > pokerHandStuckIdle && tbl.CurrentTurn > 0 && s.IsBot(tbl.CurrentTurn) {
					if acted, err := s.pokerManager.ForceAdvanceOrDeal(tbl.TableID, now); err == nil && acted {
						s.recordBotMove()
						recoveries++
						s.logger.Warn("bot_watchdog_advanced_poker_hand", "table_id", tbl.TableID, "bot_id", tbl.CurrentTurn)
					}
				}
				continue
			}
			if !tbl.IdleSince.IsZero() && now.Sub(tbl.IdleSince) > pokerTableIdleMax {
				s.topUpVirtualBotsOnTable(ctx, tbl)
				if acted, err := s.pokerManager.ForceAdvanceOrDeal(tbl.TableID, now); err == nil && acted {
					recoveries++
					s.logger.Warn("bot_watchdog_restarted_poker_table", "table_id", tbl.TableID)
				}
			}
		}
	}

	if recoveries > 0 {
		s.recordWatchdogRecovery(recoveries)
		s.wakeScheduler()
	}
}

func (s *Scheduler) topUpVirtualBotsOnTable(ctx context.Context, tbl poker.TableSnapshot) {
	if s.pokerManager == nil {
		return
	}
	threshold := tbl.BigBlind.Mul(decimal.NewFromInt(30))
	target := tbl.MinBuyIn.Add(tbl.MaxBuyIn).Div(decimal.NewFromInt(2)).Round(moneyScale)
	if target.LessThan(tbl.MinBuyIn) {
		target = tbl.MinBuyIn
	}
	if target.GreaterThan(tbl.MaxBuyIn) {
		target = tbl.MaxBuyIn
	}
	for _, seat := range tbl.Seats {
		if !seat.Occupied || !seat.IsBot || !seat.LockedBuyIn.IsZero() {
			continue
		}
		if seat.IsSittingOut || seat.Stack.LessThan(threshold) {
			if err := s.pokerManager.TopUpHouseBot(ctx, tbl.TableID, seat.UserID, target); err != nil {
				s.logger.Debug("poker_bot_topup_skipped", "table_id", tbl.TableID, "bot_id", seat.UserID, "error", err)
			}
		}
	}
}

func (s *Scheduler) OnHumanJoinedHouseTable(matchID int64, gameCode string, humanID int64, _ int64, stake decimal.Decimal) {
	if s.governor == nil || s.IsBot(humanID) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, defaultTickTimeout)
	defer cancel()

	mode, reserved, err := s.governor.DecideSkillModeAndReserve(ctx, gameCode, humanID, stake)
	if err != nil {
		s.logger.Error("bot_decide_skill_on_join_failed", "match_id", matchID, "error", err)
		return
	}
	s.mu.Lock()
	s.matchReservations[matchID] = reservation{
		mode:     mode,
		reserved: reserved,
		humanID:  humanID,
	}
	s.mu.Unlock()
}

func computeHumanWaitDelayMs(minSec int, maxSec int, rollFn func(int64) (int64, error)) int64 {
	if minSec <= 0 {
		minSec = 8
	}
	if maxSec < minSec {
		maxSec = minSec
	}
	baseMs := int64(minSec) * 1000
	spanMs := int64(maxSec-minSec) * 1000
	if spanMs <= 0 || rollFn == nil {
		return baseMs
	}
	if r, err := rollFn(spanMs + 1); err == nil {
		return baseMs + r
	}
	return baseMs
}

func (s *Scheduler) OnTableCreated(matchID int64, gameCode string, creatorID int64, stake decimal.Decimal) {
	if s.IsBot(creatorID) || s.isPaused() {
		return
	}
	s.mu.Lock()
	if _, exists := s.pendingTables[matchID]; exists {
		s.mu.Unlock()
		return
	}
	s.pendingTables[matchID] = struct{}{}
	s.mu.Unlock()

	minWait := 8
	maxWait := 18
	if s.governor != nil {
		cfgCtx, cancelCfg := context.WithTimeout(s.ctx, 3*time.Second)
		if settings, err := s.governor.GetSettings(cfgCtx); err == nil {
			minWait = settings.HumanMatchmakingWaitMin
			maxWait = settings.HumanMatchmakingWaitMax
		}
		cancelCfg()
	}
	delayMs := computeHumanWaitDelayMs(minWait, maxWait, cryptoRoll)

	safeGo(&s.wg, s.logger, "bot_join_table", func() {
		defer func() {
			s.mu.Lock()
			delete(s.pendingTables, matchID)
			s.mu.Unlock()
		}()

		timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}
		if s.isPaused() {
			return
		}

		opCtx, cancel := context.WithTimeout(s.ctx, defaultTickTimeout)
		defer cancel()

		isFreeGame := s.matchManager.IsFreeMatch(opCtx, matchID)
		if isFreeGame {
			settings, sErr := s.governor.GetSettings(opCtx)
			if sErr != nil || !settings.Enabled {
				return
			}
		} else {
			canJoin, err := s.governor.CanBotJoin1v1(opCtx, creatorID, stake)
			if err != nil || !canJoin {
				return
			}
		}

		bot, ok := s.pickBotForGameNearELO(opCtx, gameCode, creatorID)
		if !ok {
			return
		}

		mode := SkillStrong
		reserved := decimal.Zero
		if !isFreeGame {
			var err error
			mode, reserved, err = s.governor.DecideSkillModeAndReserve(opCtx, gameCode, creatorID, stake)
			if err != nil {
				s.logger.Error("bot_decide_skill_failed", "match_id", matchID, "error", err)
				return
			}
			s.mu.Lock()
			s.matchReservations[matchID] = reservation{
				mode:     mode,
				reserved: reserved,
				humanID:  creatorID,
			}
			s.mu.Unlock()
		}

		if err := s.matchManager.JoinHouseBotTable(opCtx, matchID, bot.UserID); err != nil {
			if !isFreeGame {
				if reserved.GreaterThan(decimal.Zero) {
					_ = s.governor.ReleaseReservation(opCtx, reserved)
				}
				s.mu.Lock()
				delete(s.matchReservations, matchID)
				s.mu.Unlock()
			}
		}
	})
}

func (s *Scheduler) skillModeForBot(matchID int64, botUserID int64) SkillMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	if res, ok := s.matchReservations[matchID]; ok {
		return res.mode
	}
	if bot, ok := s.botsByID[botUserID]; ok && bot.PersonaTier == string(SkillStrong) {
		return SkillStrong
	}
	return SkillApex
}

func (s *Scheduler) OnMatchTurn(matchID int64, gameCode string, turnUserID int64, eng engine.GameEngine) {
	if s.isPaused() {
		return
	}
	s.mu.Lock()
	bot, isBot := s.botsByID[turnUserID]
	res, hasRes := s.matchReservations[matchID]
	s.mu.Unlock()
	if !isBot {
		return
	}

	mode := SkillApex
	if hasRes {
		mode = res.mode
	} else if bot.PersonaTier == string(SkillStrong) {
		mode = SkillStrong
	}

	thinkMs := computeThinkMs(bot, !hasRes)
	view := eng.StateForPlayer(turnUserID)
	safeGo(&s.wg, s.logger, "bot_1v1_turn", func() {
		timer := time.NewTimer(time.Duration(thinkMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}
		s.execute1v1BotMove(matchID, gameCode, turnUserID, view, mode, false)
	})
}

func computeThinkMs(bot BotRecord, isBotVsBot bool) int {
	minMs := bot.MinThinkMs
	maxMs := bot.MaxThinkMs
	if isBotVsBot {
		minMs = botVsBotMinThinkMs
		maxMs = botVsBotMaxThinkMs
	} else {
		if minMs < 800 {
			minMs = 800
		}
		if maxMs <= minMs {
			maxMs = minMs + 1500
		}
	}
	delay := minMs
	if r, err := cryptoRoll(int64(maxMs - minMs)); err == nil {
		delay += int(r)
	}
	return delay
}

func (s *Scheduler) execute1v1BotMove(matchID int64, gameCode string, turnUserID int64, view any, mode SkillMode, forceFallback bool) bool {
	opCtx, cancel := context.WithTimeout(s.ctx, defaultTickTimeout)
	defer cancel()
	return s.execute1v1BotMoveWithCtx(opCtx, matchID, gameCode, turnUserID, view, mode, forceFallback)
}

func (s *Scheduler) execute1v1BotMoveWithCtx(ctx context.Context, matchID int64, gameCode string, turnUserID int64, view any, mode SkillMode, forceFallback bool) bool {
	if s.matchManager == nil {
		return false
	}

	var payload json.RawMessage
	var err error
	if forceFallback {
		payload, err = fallback1v1MoveSafe(gameCode, view, s.logger)
	} else {
		payload, err = compute1v1MoveSafe(gameCode, view, mode, s.logger)
		if err != nil || isEmptyJSONPayload(payload) {
			s.logger.Warn("bot_ai_move_failed_using_fallback", "match_id", matchID, "game", gameCode, "bot_id", turnUserID, "error", err)
			payload, err = fallback1v1MoveSafe(gameCode, view, s.logger)
		}
	}

	if err != nil || isEmptyJSONPayload(payload) {
		s.logger.Warn("bot_fallback_move_empty", "match_id", matchID, "game", gameCode, "bot_id", turnUserID, "error", err)
		return false
	}

	submitErr := s.matchManager.SubmitHouseBotMove(ctx, matchID, turnUserID, payload)
	if submitErr == nil {
		s.recordBotMove()
		return true
	}
	if errors.Is(submitErr, engine.ErrMatchNotActive) || errors.Is(submitErr, engine.ErrForbidden) {
		return false
	}
	if forceFallback {
		s.logger.Debug("bot_forced_fallback_move_rejected", "match_id", matchID, "game", gameCode, "bot_id", turnUserID, "error", submitErr)
		return false
	}

	s.logger.Warn("bot_move_rejected_retrying_fallback", "match_id", matchID, "game", gameCode, "bot_id", turnUserID, "payload", string(payload), "error", submitErr)
	fallbackPayload, fbErr := fallback1v1MoveSafe(gameCode, view, s.logger)
	if fbErr != nil || isEmptyJSONPayload(fallbackPayload) {
		return false
	}
	if retryErr := s.matchManager.SubmitHouseBotMove(ctx, matchID, turnUserID, fallbackPayload); retryErr != nil {
		s.logger.Warn("bot_fallback_move_rejected", "match_id", matchID, "game", gameCode, "bot_id", turnUserID, "payload", string(fallbackPayload), "error", retryErr)
		return false
	}
	s.recordBotMove()
	return true
}

func (s *Scheduler) OnHouseMatchSettled(ctx context.Context, matchID int64, gameCode string, humanID int64, botID int64, stake decimal.Decimal, humanPayout decimal.Decimal) error {
	s.mu.Lock()
	res, ok := s.matchReservations[matchID]
	delete(s.matchReservations, matchID)
	s.mu.Unlock()

	mode := SkillApex
	reserved := decimal.Zero
	if ok {
		mode = res.mode
		reserved = res.reserved
	}

	s.wakeScheduler()
	return s.governor.SettleBotVsHuman(ctx, SettlementInput{
		GameCode:       gameCode,
		ReferenceType:  "match",
		ReferenceID:    matchID,
		HumanUserID:    humanID,
		BotUserID:      botID,
		HumanBet:       stake,
		HumanPayout:    humanPayout,
		SkillModeUsed:  mode,
		ReservedAmount: reserved,
	})
}

func (s *Scheduler) OnPokerTurn(tableID int64, seatUserID int64, state poker.TableView) {
	if s.isPaused() {
		return
	}
	s.mu.Lock()
	bot, isBot := s.botsByID[seatUserID]
	s.mu.Unlock()
	if !isBot {
		return
	}

	mode := s.resolvePokerSkillMode(tableID, state, bot)
	headsUpVsShark := s.isTableHeadsUpVsShark(tableID, state)

	safeGo(&s.wg, s.logger, "bot_poker_turn", func() {
		thinkMs := pokerBotMinThinkMs
		if r, err := cryptoRoll(int64(pokerBotMaxThinkMs - pokerBotMinThinkMs)); err == nil {
			thinkMs += int(r)
		}
		timer := time.NewTimer(time.Duration(thinkMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}
		if s.isPaused() {
			return
		}

		s.executePokerBotAction(tableID, seatUserID, state, bot, mode, headsUpVsShark)
	})
}

func (s *Scheduler) isTableHeadsUpVsShark(_ int64, state poker.TableView) bool {
	if s.governor == nil {
		return false
	}
	activeCount := 0
	var humanID int64
	humanCount := 0
	for _, seat := range state.Seats {
		if !seat.Occupied || !seat.InHand || seat.Folded {
			continue
		}
		activeCount++
		if !s.IsBot(seat.UserID) {
			humanCount++
			humanID = seat.UserID
		}
	}
	if activeCount > 2 || humanCount != 1 || humanID <= 0 {
		return false
	}
	return s.isHumanSharkBlockedCached(s.ctx, humanID)
}

func (s *Scheduler) isHumanSharkBlockedCached(ctx context.Context, userID int64) bool {
	if s.governor == nil || userID <= 0 {
		return false
	}
	now := time.Now().UTC()
	s.mu.Lock()
	entry, ok := s.sharkCache[userID]
	s.mu.Unlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.blocked
	}
	opCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	blocked, err := s.governor.IsUserSharkBlocked(opCtx, userID)
	cancel()
	if err != nil {
		return false
	}
	s.mu.Lock()
	s.sharkCache[userID] = sharkCacheEntry{
		blocked:   blocked,
		expiresAt: now.Add(sharkCacheTTL),
	}
	s.mu.Unlock()
	return blocked
}

func (s *Scheduler) executePokerBotAction(tableID int64, seatUserID int64, state poker.TableView, bot BotRecord, mode SkillMode, headsUpVsShark bool) bool {
	if s.pokerManager == nil {
		return false
	}
	opCtx, cancel := context.WithTimeout(s.ctx, defaultTickTimeout)
	defer cancel()

	decision := choosePokerActionSafe(state, seatUserID, mode, bot.Aggression, headsUpVsShark, s.logger)
	err := s.pokerManager.ApplyHouseBotAction(opCtx, tableID, seatUserID, decision.Action, decision.Amount)
	if err == nil {
		s.recordBotMove()
		return true
	}
	if errors.Is(err, poker.ErrNotYourTurn) || errors.Is(err, poker.ErrGameFinished) || errors.Is(err, poker.ErrTableNotFound) || errors.Is(err, poker.ErrNotSeated) {
		return false
	}

	s.logger.Warn("bot_poker_action_rejected_retrying_fallback", "table_id", tableID, "bot_id", seatUserID, "action", decision.Action, "error", err)
	fallback := FallbackPokerAction(state, seatUserID)
	if fbErr := s.pokerManager.ApplyHouseBotAction(opCtx, tableID, seatUserID, fallback.Action, fallback.Amount); fbErr != nil {
		s.logger.Warn("bot_poker_fallback_rejected", "table_id", tableID, "bot_id", seatUserID, "action", fallback.Action, "error", fbErr)
		return false
	}
	s.recordBotMove()
	return true
}

func (s *Scheduler) OnPokerHandFinished(tableID int64, _ poker.TableView) {
	s.mu.Lock()
	res, ok := s.pokerHandReservations[tableID]
	delete(s.pokerHandReservations, tableID)
	s.mu.Unlock()
	if ok && res.reserved.GreaterThan(decimal.Zero) && s.governor != nil {
		opCtx, cancel := context.WithTimeout(s.ctx, defaultTickTimeout)
		defer cancel()
		_ = s.governor.ReleaseReservation(opCtx, res.reserved)
	}
}

func (s *Scheduler) OnHousePokerHandSettled(ctx context.Context, tableID int64, handID int64, players []poker.HandPlayerSettlement) error {
	s.mu.Lock()
	res, hasRes := s.pokerHandReservations[tableID]
	delete(s.pokerHandReservations, tableID)
	s.mu.Unlock()

	var (
		humanPlayers []poker.HandPlayerSettlement
		primaryBotID int64
	)
	for _, p := range players {
		if p.IsBot {
			if primaryBotID == 0 {
				primaryBotID = p.UserID
			}
		} else {
			humanPlayers = append(humanPlayers, p)
		}
	}
	if len(humanPlayers) == 0 || primaryBotID == 0 {
		return nil
	}

	mode := SkillApex
	reserved := decimal.Zero
	if hasRes {
		mode = res.mode
		reserved = res.reserved
	}

	for i, hp := range humanPlayers {
		useRes := decimal.Zero
		if i == 0 && hp.UserID == res.humanID {
			useRes = reserved
		}
		if err := s.governor.SettleBotVsHuman(ctx, SettlementInput{
			GameCode:       "poker",
			ReferenceType:  "poker_hand",
			ReferenceID:    handID,
			HumanUserID:    hp.UserID,
			BotUserID:      primaryBotID,
			HumanBet:       hp.BetAmount,
			HumanPayout:    hp.PayoutAmount,
			SkillModeUsed:  mode,
			ReservedAmount: useRes,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scheduler) resolvePokerSkillMode(tableID int64, state poker.TableView, bot BotRecord) SkillMode {
	s.mu.Lock()
	if existing, ok := s.pokerHandReservations[tableID]; ok {
		s.mu.Unlock()
		return existing.mode
	}
	var humanID int64
	for _, seat := range state.Seats {
		if seat.Occupied && seat.InHand && !s.isBotLocked(seat.UserID) {
			humanID = seat.UserID
			break
		}
	}
	s.mu.Unlock()

	if humanID <= 0 {
		if bot.PersonaTier == string(SkillStrong) {
			return SkillStrong
		}
		return SkillApex
	}

	if state.IsFreeGame {
		return SkillStrong
	}
	bb, _ := decimal.NewFromString(state.BigBlind)
	if bb.LessThanOrEqual(decimal.Zero) {
		bb = decimal.RequireFromString("0.10")
	}
	exposure := bb.Mul(decimal.NewFromInt(8))

	opCtx, cancel := context.WithTimeout(s.ctx, defaultTickTimeout)
	defer cancel()
	mode, reserved, err := s.governor.DecideSkillModeAndReserve(opCtx, "poker", humanID, exposure)
	if err != nil {
		return SkillApex
	}

	s.mu.Lock()
	if _, exists := s.pokerHandReservations[tableID]; !exists {
		s.pokerHandReservations[tableID] = reservation{
			mode:     mode,
			reserved: reserved,
			humanID:  humanID,
		}
	}
	s.mu.Unlock()
	return mode
}

func computeCircadianPlan(now time.Time, minNight int, maxPeak int, rollFn func(int64) (int64, error)) circadianActivityPlan {
	if minNight < 12 {
		minNight = 12
	}
	if maxPeak < minNight {
		maxPeak = minNight + 8
	}
	if maxPeak > 48 {
		maxPeak = 48
	}
	rollRange := func(lo int, hi int) int {
		if hi <= lo {
			return lo
		}
		if rollFn == nil {
			return (lo + hi) / 2
		}
		if r, err := rollFn(int64(hi - lo + 1)); err == nil {
			return lo + int(r)
		}
		return (lo + hi) / 2
	}

	localHour := now.In(tashkentZone).Hour()
	var (
		onlineLo, onlineHi     int
		chessLo, chessHi       int
		buraLo, buraHi         int
		checkersLo, checkersHi int
		pokerTblLo, pokerTblHi int
		pokerPlLo, pokerPlHi   int
	)
	switch {
	case localHour >= 2 && localHour <= 7:
		onlineLo, onlineHi = minNight, minInt(20, maxPeak)
		chessLo, chessHi = 1, 2
		buraLo, buraHi = 1, 2
		checkersLo, checkersHi = 1, 2
		pokerTblLo, pokerTblHi = 2, 3
		pokerPlLo, pokerPlHi = 5, 10
	case localHour >= 8 && localHour <= 12:
		onlineLo, onlineHi = maxInt(minNight, 18), minInt(28, maxPeak)
		chessLo, chessHi = 1, 3
		buraLo, buraHi = 1, 3
		checkersLo, checkersHi = 1, 2
		pokerTblLo, pokerTblHi = 2, 3
		pokerPlLo, pokerPlHi = 7, 13
	case localHour >= 13 && localHour <= 17:
		onlineLo, onlineHi = maxInt(minNight, 24), minInt(36, maxPeak)
		chessLo, chessHi = 2, 4
		buraLo, buraHi = 1, 3
		checkersLo, checkersHi = 1, 3
		pokerTblLo, pokerTblHi = 2, 4
		pokerPlLo, pokerPlHi = 9, 15
	default:
		onlineLo, onlineHi = maxInt(minNight, 32), minInt(48, maxInt(maxPeak, 32))
		chessLo, chessHi = 2, 5
		buraLo, buraHi = 2, 4
		checkersLo, checkersHi = 1, 4
		pokerTblLo, pokerTblHi = 3, 4
		pokerPlLo, pokerPlHi = 11, 18
	}

	targetOnline := rollRange(onlineLo, onlineHi)
	chessTotal := rollRange(chessLo, chessHi)
	buraTotal := rollRange(buraLo, buraHi)
	checkersTotal := rollRange(checkersLo, checkersHi)
	pokerTables := rollRange(pokerTblLo, pokerTblHi)
	pokerSeats := rollRange(pokerPlLo, pokerPlHi)

	if chessTotal == buraTotal && buraTotal == checkersTotal {
		if chessTotal < 5 {
			chessTotal++
		} else if checkersTotal > 1 {
			checkersTotal--
		} else if buraTotal > 1 {
			buraTotal--
		}
	}

	splitWaitLive := func(total int) gameActivityPlan {
		if total <= 1 {
			if rollRange(0, 1) == 0 {
				return gameActivityPlan{waiting: 1, live: 0}
			}
			return gameActivityPlan{waiting: 0, live: 1}
		}
		waiting := 1
		if total >= 4 {
			waiting = rollRange(1, 2)
		}
		live := total - waiting
		if live < 1 {
			live = 1
			waiting = total - 1
		}
		return gameActivityPlan{waiting: waiting, live: live}
	}

	return circadianActivityPlan{
		targetOnlineBots: targetOnline,
		pokerActiveSeats: pokerSeats,
		pokerTables:      pokerTables,
		games: map[string]gameActivityPlan{
			"chess":    splitWaitLive(chessTotal),
			"bura":     splitWaitLive(buraTotal),
			"checkers": splitWaitLive(checkersTotal),
		},
	}
}

func (s *Scheduler) currentCircadianPlan(now time.Time, settings BotSettings) circadianActivityPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.nextJitterAt.IsZero() && now.Before(s.nextJitterAt) && len(s.cachedPlan.games) == 3 {
		return s.cachedPlan
	}
	plan := computeCircadianPlan(now, settings.MinOnlineNight, settings.MaxOnlinePeak, cryptoRoll)
	jitterSec := int64(jitterMinSeconds)
	if r, err := cryptoRoll(int64(jitterMaxSeconds - jitterMinSeconds + 1)); err == nil {
		jitterSec += r
	}
	s.cachedPlan = plan
	s.nextJitterAt = now.Add(time.Duration(jitterSec) * time.Second)
	return plan
}

func (s *Scheduler) reconcileAmbientMatches(ctx context.Context) {
	if s.pool == nil || s.matchManager == nil || s.governor == nil {
		return
	}
	settings, err := s.governor.GetSettings(ctx)
	if err != nil {
		s.logger.Warn("bot_settings_load_failed", "error", err)
		return
	}
	if !settings.Enabled {
		return
	}

	plan := s.currentCircadianPlan(time.Now().UTC(), settings)
	games := []string{"chess", "bura", "checkers"}
	waitingStakes := []string{"0.10", "0.25", "0.50"}
	liveStakes := []string{"0.10", "0.25", "0.50", "1.00"}
	chessClocks := []int{180, 300, 600}

	for _, gameCode := range games {
		gp := plan.games[gameCode]
		var openWaitingCount int
		if err := s.pool.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM matches m
			JOIN games g ON g.id = m.game_id
			WHERE m.status = 'waiting'
			  AND m.is_private = FALSE
			  AND g.code = $1
			  AND EXISTS (
				SELECT 1 FROM match_players mp
				JOIN users u ON u.id = mp.user_id
				WHERE mp.match_id = m.id AND u.is_bot = TRUE
			  )
			  AND NOT EXISTS (
				SELECT 1 FROM match_players mp
				JOIN users u ON u.id = mp.user_id
				WHERE mp.match_id = m.id AND u.is_bot = FALSE
			  )
		`, gameCode).Scan(&openWaitingCount); err != nil {
			s.logger.Warn("bot_count_waiting_tables_failed", "game", gameCode, "error", err)
			continue
		}

		var liveAmbientCount int
		if err := s.pool.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM matches m
			JOIN games g ON g.id = m.game_id
			WHERE m.status = 'active'
			  AND m.is_bot_only = TRUE
			  AND g.code = $1
		`, gameCode).Scan(&liveAmbientCount); err != nil {
			s.logger.Warn("bot_count_live_matches_failed", "game", gameCode, "error", err)
			continue
		}

		desiredOpen := gp.waiting
		if openWaitingCount > desiredOpen {
			excess := openWaitingCount - desiredOpen
			_, _ = s.pool.Exec(ctx, `
				UPDATE matches
				SET status = 'canceled', finished_at = NOW()
				WHERE id IN (
					SELECT m.id
					FROM matches m
					JOIN games g ON g.id = m.game_id
					WHERE m.status = 'waiting'
					  AND m.is_private = FALSE
					  AND g.code = $1
					  AND m.created_at < NOW() - INTERVAL '90 seconds'
					  AND EXISTS (
						SELECT 1 FROM match_players mp
						JOIN users u ON u.id = mp.user_id
						WHERE mp.match_id = m.id AND u.is_bot = TRUE
					  )
					  AND NOT EXISTS (
						SELECT 1 FROM match_players mp
						JOIN users u ON u.id = mp.user_id
						WHERE mp.match_id = m.id AND u.is_bot = FALSE
					  )
					ORDER BY m.created_at ASC
					LIMIT $2
				)
			`, gameCode, excess)
		}

		for i := openWaitingCount; i < desiredOpen; i++ {
			bot, ok := s.pickBotForGame(gameCode)
			if !ok {
				break
			}
			stakeIdx, _ := cryptoRoll(int64(len(waitingStakes)))
			stake := decimal.RequireFromString(waitingStakes[stakeIdx])
			tc := 300
			if gameCode == "chess" {
				tcIdx, _ := cryptoRoll(int64(len(chessClocks)))
				tc = chessClocks[tcIdx]
			}
			if _, err := s.matchManager.CreateHouseBotWaitingTable(ctx, bot.UserID, gameCode, stake, tc); err != nil {
				s.logger.Warn("ambient_waiting_table_failed", "game", gameCode, "error", err)
				break
			}
		}

		desiredLive := gp.live
		for i := liveAmbientCount; i < desiredLive; i++ {
			botA, botB, ok := s.pickBotPair(ctx, gameCode)
			if !ok {
				break
			}
			stakeIdx, _ := cryptoRoll(int64(len(liveStakes)))
			stake := decimal.RequireFromString(liveStakes[stakeIdx])
			if _, err := s.matchManager.CreateHouseBotOnlyMatch(ctx, botA.UserID, botB.UserID, gameCode, stake, 300); err != nil {
				s.logger.Warn("ambient_bot_match_failed", "game", gameCode, "error", err)
				break
			}
			low, high := botA.UserID, botB.UserID
			if low > high {
				low, high = high, low
			}
			_, _ = s.pool.Exec(ctx, `
				INSERT INTO bot_pair_cooldowns (bot_a_id, bot_b_id, last_played_at)
				VALUES ($1, $2, NOW())
				ON CONFLICT (bot_a_id, bot_b_id) DO UPDATE SET last_played_at = NOW()
			`, low, high)
		}
	}
}

func (s *Scheduler) reconcilePokerTables(ctx context.Context) {
	if s.pokerManager == nil || s.governor == nil {
		return
	}
	settings, err := s.governor.GetSettings(ctx)
	if err != nil {
		s.logger.Warn("bot_poker_settings_failed", "error", err)
		return
	}
	if !settings.Enabled {
		return
	}

	s.syncPokerSessionsFromLive()
	tables := s.pokerManager.SnapshotTables()
	now := time.Now().UTC()
	plan := s.currentCircadianPlan(now, settings)

	eligibleTables := make([]poker.TableSnapshot, 0, len(tables))
	for _, tbl := range tables {
		if !tbl.IsActive {
			continue
		}
		if !tbl.IsFreeGame {
			canJoin, err := s.governor.CanBotJoinPoker(ctx, tbl.BigBlind)
			if err != nil || !canJoin {
				continue
			}
		}
		eligibleTables = append(eligibleTables, tbl)
	}
	targetTableCount := minInt(plan.pokerTables, len(eligibleTables))
	remainingBudget := plan.pokerActiveSeats

	for idx, tbl := range eligibleTables {
		humanIDs := make([]int64, 0, tbl.HumanCount)
		for _, seat := range tbl.Seats {
			if seat.Occupied && !s.IsBot(seat.UserID) {
				humanIDs = append(humanIDs, seat.UserID)
			}
		}
		hasOnlySharkHuman := len(humanIDs) == 1 && s.isHumanSharkBlockedCached(ctx, humanIDs[0])

		desiredBots := 0
		if idx < targetTableCount && !hasOnlySharkHuman && remainingBudget > 0 {
			maxBots := tbl.MaxSeats - 1
			if tbl.MaxSeats >= 9 {
				maxBots = tbl.MaxSeats - 2
			}
			tablesLeft := targetTableCount - idx
			share := remainingBudget / tablesLeft
			if share < 2 {
				share = 2
			}
			if share > maxBots {
				share = maxBots
			}
			if tbl.MaxSeats == 5 && share > 4 {
				share = 4
			}
			if tbl.MaxSeats >= 9 && share > 6 {
				share = 6
			}
			desiredBots = share
			remainingBudget -= desiredBots
		}

		minStack := tbl.BigBlind.Mul(decimal.NewFromInt(30))
		midBuyIn := tbl.MinBuyIn.Add(tbl.MaxBuyIn).Div(decimal.NewFromInt(2)).Round(moneyScale)
		if midBuyIn.LessThan(tbl.MinBuyIn) {
			midBuyIn = tbl.MinBuyIn
		}
		if midBuyIn.GreaterThan(tbl.MaxBuyIn) {
			midBuyIn = tbl.MaxBuyIn
		}

		currentBots := 0
		openSeats := make([]int, 0, tbl.MaxSeats)
		for _, seat := range tbl.Seats {
			if !seat.Occupied {
				openSeats = append(openSeats, seat.SeatIndex)
				continue
			}
			if !s.IsBot(seat.UserID) {
				continue
			}
			currentBots++
			s.mu.Lock()
			sess, hasSess := s.pokerSessions[seat.UserID]
			s.mu.Unlock()
			shouldLeave := (hasOnlySharkHuman || (currentBots > desiredBots) || (hasSess && now.After(sess.leaveAt))) && !seat.InHand
			if shouldLeave {
				if err := s.pokerManager.LeaveHouseBot(ctx, tbl.TableID, seat.UserID); err == nil {
					s.mu.Lock()
					delete(s.pokerSessions, seat.UserID)
					s.mu.Unlock()
					currentBots--
					openSeats = append(openSeats, seat.SeatIndex)
					continue
				}
			}
			if seat.LockedBuyIn.IsZero() && (seat.IsSittingOut || seat.Stack.LessThan(minStack)) {
				if err := s.pokerManager.TopUpHouseBot(ctx, tbl.TableID, seat.UserID, midBuyIn); err != nil {
					s.logger.Debug("poker_bot_reconcile_topup_failed", "table_id", tbl.TableID, "bot_id", seat.UserID, "error", err)
				}
			}
		}

		if currentBots < desiredBots && len(openSeats) > 0 && !hasOnlySharkHuman {
			toSeat := minInt(desiredBots-currentBots, len(openSeats))
			for i := 0; i < toSeat; i++ {
				bot, ok := s.pickBotForGame("poker")
				if !ok {
					break
				}
				if err := s.pokerManager.SeatHouseBot(ctx, tbl.TableID, openSeats[i], bot.UserID, bot.Username, midBuyIn); err == nil {
					mins := 25
					if r, rErr := cryptoRoll(40); rErr == nil {
						mins += int(r)
					}
					s.mu.Lock()
					s.pokerSessions[bot.UserID] = pokerSeatSession{
						tableID:   tbl.TableID,
						botUserID: bot.UserID,
						leaveAt:   now.Add(time.Duration(mins) * time.Minute),
					}
					s.mu.Unlock()
				}
			}
		}
	}
}

func (s *Scheduler) pickBotForGameNearELO(ctx context.Context, gameCode string, humanUserID int64) (BotRecord, bool) {
	targetELO := 1200
	if s.pool != nil && humanUserID > 0 {
		_ = s.pool.QueryRow(ctx, `SELECT COALESCE(elo_rating, 1200) FROM users WHERE id = $1`, humanUserID).Scan(&targetELO)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	hour := int16(time.Now().In(tashkentZone).Hour())
	preferred := make([]BotRecord, 0, len(s.botList))
	fallback := make([]BotRecord, 0, len(s.botList))
	for _, b := range s.botList {
		if slices.Contains(b.PreferredGames, gameCode) {
			if hour >= b.ActiveHourStart && hour <= b.ActiveHourEnd {
				preferred = append(preferred, b)
			} else {
				fallback = append(fallback, b)
			}
		}
	}
	pool := preferred
	if len(pool) == 0 {
		pool = fallback
	}
	if len(pool) == 0 {
		pool = s.botList
	}
	if len(pool) == 0 {
		return BotRecord{}, false
	}

	sort.Slice(pool, func(i, j int) bool {
		di := pool[i].EloRating - targetELO
		if di < 0 {
			di = -di
		}
		dj := pool[j].EloRating - targetELO
		if dj < 0 {
			dj = -dj
		}
		return di < dj
	})
	top := minInt(len(pool), 5)
	idx, _ := cryptoRoll(int64(top))
	return pool[idx], true
}

func maxInt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}

func (s *Scheduler) pickBotForGame(gameCode string) (BotRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	hour := int16(time.Now().Hour())
	preferred := make([]BotRecord, 0, len(s.botList))
	fallback := make([]BotRecord, 0, len(s.botList))
	anyFree := make([]BotRecord, 0, len(s.botList))

	for _, b := range s.botList {
		if gameCode == "poker" {
			if _, seated := s.pokerSessions[b.UserID]; seated {
				continue
			}
			anyFree = append(anyFree, b)
		}
		if slices.Contains(b.PreferredGames, gameCode) {
			if hour >= b.ActiveHourStart && hour <= b.ActiveHourEnd {
				preferred = append(preferred, b)
			} else {
				fallback = append(fallback, b)
			}
		}
	}

	pool := preferred
	if len(pool) == 0 {
		pool = fallback
	}
	if len(pool) == 0 {
		if gameCode == "poker" {
			pool = anyFree
		} else {
			pool = s.botList
		}
	}
	if len(pool) == 0 {
		return BotRecord{}, false
	}
	idx, _ := cryptoRoll(int64(len(pool)))
	return pool[idx], true
}

func (s *Scheduler) pickBotPair(ctx context.Context, gameCode string) (BotRecord, BotRecord, bool) {
	s.mu.Lock()
	candidates := make([]BotRecord, 0, len(s.botList))
	for _, b := range s.botList {
		if slices.Contains(b.PreferredGames, gameCode) {
			candidates = append(candidates, b)
		}
	}
	if len(candidates) < 2 {
		candidates = append([]BotRecord(nil), s.botList...)
	}
	s.mu.Unlock()

	if len(candidates) < 2 {
		return BotRecord{}, BotRecord{}, false
	}

	for attempt := 0; attempt < 20; attempt++ {
		i, _ := cryptoRoll(int64(len(candidates)))
		j, _ := cryptoRoll(int64(len(candidates)))
		if i == j {
			continue
		}
		a, b := candidates[i], candidates[j]
		diff := a.EloRating - b.EloRating
		if diff < -180 || diff > 180 {
			continue
		}
		if s.pairAllowed(ctx, a.UserID, b.UserID, a.DailyMatchCap, b.DailyMatchCap) {
			return a, b, true
		}
	}

	i, _ := cryptoRoll(int64(len(candidates)))
	j := (i + 1) % int64(len(candidates))
	if r, err := cryptoRoll(int64(len(candidates) - 1)); err == nil {
		j = (i + 1 + r) % int64(len(candidates))
	}
	return candidates[i], candidates[j], true
}

func (s *Scheduler) pairAllowed(ctx context.Context, botA int64, botB int64, capA int16, capB int16) bool {
	if s.pool == nil {
		return true
	}
	low, high := botA, botB
	if low > high {
		low, high = high, low
	}
	var recentPair bool
	_ = s.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM bot_pair_cooldowns
			WHERE bot_a_id = $1 AND bot_b_id = $2 AND last_played_at > NOW() - INTERVAL '48 hours'
		)
	`, low, high).Scan(&recentPair)
	if recentPair {
		return false
	}

	var countA, countB int
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE mp.user_id = $1 AND m.is_bot_only = FALSE AND m.created_at >= CURRENT_DATE
	`, botA).Scan(&countA)
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE mp.user_id = $1 AND m.is_bot_only = FALSE AND m.created_at >= CURRENT_DATE
	`, botB).Scan(&countB)

	return countA < int(capA) && countB < int(capB)
}

func (s *Scheduler) isBotLocked(userID int64) bool {
	_, ok := s.botsByID[userID]
	return ok
}

func compute1v1MoveSafe(gameCode string, view any, mode SkillMode, logger *slog.Logger) (payload json.RawMessage, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Error("bot_ai_panic_recovered", "game", gameCode, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			payload = nil
			err = fmt.Errorf("ai panic in %s: %v", gameCode, r)
		}
	}()
	return compute1v1Move(gameCode, view, mode)
}

func fallback1v1MoveSafe(gameCode string, view any, logger *slog.Logger) (payload json.RawMessage, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Error("bot_fallback_panic_recovered", "game", gameCode, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			payload = nil
			err = fmt.Errorf("fallback panic in %s: %v", gameCode, r)
		}
	}()
	return fallback1v1Move(gameCode, view)
}

func choosePokerActionSafe(state poker.TableView, botUserID int64, mode SkillMode, aggression int16, headsUpVsShark bool, logger *slog.Logger) (decision PokerDecision) {
	defer func() {
		if r := recover(); r != nil {
			logger.Error("bot_poker_ai_panic_recovered", "table_id", state.ID, "bot_id", botUserID, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			decision = FallbackPokerAction(state, botUserID)
		}
	}()
	return ChoosePokerActionForContext(state, botUserID, mode, aggression, headsUpVsShark)
}

func isEmptyJSONPayload(raw json.RawMessage) bool {
	trimmed := string(raw)
	return len(raw) == 0 || trimmed == "{}" || trimmed == "null"
}

func compute1v1Move(gameCode string, view any, mode SkillMode) (json.RawMessage, error) {
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	switch gameCode {
	case chess.GameCode:
		var pv chess.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return ChooseChessMoveWithBudget(pv, mode, defaultAISearchBudget)
	case checkers.GameCode:
		var pv checkers.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return ChooseCheckersMoveWithBudget(pv, mode, defaultAISearchBudget)
	case bura.GameCode:
		var pv bura.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return ChooseBuraMove(pv, mode)
	default:
		return nil, nil
	}
}

func fallback1v1Move(gameCode string, view any) (json.RawMessage, error) {
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	switch gameCode {
	case chess.GameCode:
		var pv chess.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return FallbackChessMove(pv)
	case checkers.GameCode:
		var pv checkers.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return FallbackCheckersMove(pv)
	case bura.GameCode:
		var pv bura.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return FallbackBuraMove(pv)
	default:
		return nil, nil
	}
}
