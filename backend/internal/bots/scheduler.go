package bots

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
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

type Scheduler struct {
	ctx          context.Context
	cancel       context.CancelFunc
	pool         *pgxpool.Pool
	governor     *Governor
	matchManager *engine.MatchManager
	pokerManager *poker.Manager
	logger       *slog.Logger

	mu                    sync.Mutex
	botsByID              map[int64]BotRecord
	botList               []BotRecord
	matchReservations     map[int64]reservation
	pokerHandReservations map[int64]reservation
	pokerSessions         map[int64]pokerSeatSession
	pendingTables         map[int64]struct{}
	wg                    sync.WaitGroup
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
		botsByID:              byID,
		botList:               list,
		matchReservations:     make(map[int64]reservation),
		pokerHandReservations: make(map[int64]reservation),
		pokerSessions:         make(map[int64]pokerSeatSession),
		pendingTables:         make(map[int64]struct{}),
	}
}

func (s *Scheduler) Start() {
	if s.matchManager != nil {
		s.matchManager.SetOnHouseTableCreated(s.OnTableCreated)
		s.matchManager.SetOnHouseMatchTurn(s.OnMatchTurn)
		s.matchManager.SetOnHumanJoinedHouseTable(s.OnHumanJoinedHouseTable)
		s.matchManager.SetHouseMatchSettler(s.OnHouseMatchSettled)
	}
	if s.pokerManager != nil {
		s.pokerManager.SetOnHousePokerTurn(s.OnPokerTurn)
		s.pokerManager.SetOnHousePokerHandFinished(s.OnPokerHandFinished)
		s.pokerManager.SetHouseHandSettler(s.OnHousePokerHandSettled)
	}

	s.wg.Add(1)
	go s.loop()
}

func (s *Scheduler) Stop() {
	s.cancel()
	s.wg.Wait()
}

func (s *Scheduler) IsBot(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.botsByID[userID]
	return ok
}

func (s *Scheduler) loop() {
	defer s.wg.Done()

	s.reconcileAmbientMatches()
	s.reconcilePokerTables()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	watchdogTicker := time.NewTicker(30 * time.Second)
	defer watchdogTicker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.reconcileAmbientMatches()
			s.reconcilePokerTables()
		case <-watchdogTicker.C:
			s.runWatchdog()
		}
	}
}

func (s *Scheduler) runWatchdog() {
	if s.matchManager == nil {
		return
	}
	cleaned, err := s.matchManager.CleanupStaleBotMatches(s.ctx, 10*time.Minute)
	if err != nil {
		s.logger.Debug("bot_watchdog_cleanup_failed", "error", err)
		return
	}
	if cleaned > 0 {
		s.logger.Info("bot_watchdog_cleaned_stale_matches", "count", cleaned)
		s.reconcileAmbientMatches()
	}
}

func (s *Scheduler) OnHumanJoinedHouseTable(matchID int64, gameCode string, humanID int64, _ int64, stake decimal.Decimal) {
	if s.governor == nil || s.IsBot(humanID) {
		return
	}
	mode, reserved, err := s.governor.DecideSkillModeAndReserve(s.ctx, gameCode, humanID, stake)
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

func (s *Scheduler) OnTableCreated(matchID int64, gameCode string, creatorID int64, stake decimal.Decimal) {
	if s.IsBot(creatorID) {
		return
	}
	s.mu.Lock()
	if _, exists := s.pendingTables[matchID]; exists {
		s.mu.Unlock()
		return
	}
	s.pendingTables[matchID] = struct{}{}
	s.mu.Unlock()

	delayMs := int64(4000)
	if r, err := cryptoRoll(10000); err == nil {
		delayMs += r
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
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

		canJoin, err := s.governor.CanBotJoin1v1(s.ctx, creatorID, stake)
		if err != nil || !canJoin {
			return
		}

		bot, ok := s.pickBotForGame(gameCode)
		if !ok {
			return
		}

		mode, reserved, err := s.governor.DecideSkillModeAndReserve(s.ctx, gameCode, creatorID, stake)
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

		if err := s.matchManager.JoinHouseBotTable(s.ctx, matchID, bot.UserID); err != nil {
			if reserved.GreaterThan(decimal.Zero) {
				_ = s.governor.SettleBotVsHuman(s.ctx, SettlementInput{
					GameCode:       gameCode,
					ReferenceType:  "match_abort",
					ReferenceID:    matchID,
					HumanUserID:    creatorID,
					BotUserID:      bot.UserID,
					HumanBet:       decimal.Zero,
					HumanPayout:    decimal.Zero,
					SkillModeUsed:  mode,
					ReservedAmount: reserved,
				})
			}
			s.mu.Lock()
			delete(s.matchReservations, matchID)
			s.mu.Unlock()
		}
	}()
}

func (s *Scheduler) OnMatchTurn(matchID int64, gameCode string, turnUserID int64, eng engine.GameEngine) {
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

	view := eng.StateForPlayer(turnUserID)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		thinkMs := bot.MinThinkMs
		if bot.MaxThinkMs > bot.MinThinkMs {
			if r, err := cryptoRoll(int64(bot.MaxThinkMs - bot.MinThinkMs)); err == nil {
				thinkMs += int(r)
			}
		}
		timer := time.NewTimer(time.Duration(thinkMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}

		payload, err := compute1v1Move(gameCode, view, mode)
		if err != nil || len(payload) == 0 {
			return
		}
		if err := s.matchManager.SubmitHouseBotMove(s.ctx, matchID, turnUserID, payload); err != nil {
			s.logger.Debug("house_bot_move_skipped", "match_id", matchID, "bot_id", turnUserID, "error", err)
		}
	}()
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
	s.mu.Lock()
	bot, isBot := s.botsByID[seatUserID]
	s.mu.Unlock()
	if !isBot {
		return
	}

	mode := s.resolvePokerSkillMode(tableID, state, bot)

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		thinkMs := 1200
		if r, err := cryptoRoll(3300); err == nil {
			thinkMs += int(r)
		}
		timer := time.NewTimer(time.Duration(thinkMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}

		decision := ChoosePokerAction(state, seatUserID, mode, bot.Aggression)
		if err := s.pokerManager.ApplyHouseBotAction(s.ctx, tableID, seatUserID, decision.Action, decision.Amount); err != nil {
			s.logger.Debug("house_poker_action_skipped", "table_id", tableID, "bot_id", seatUserID, "error", err)
		}
	}()
}

func (s *Scheduler) OnPokerHandFinished(tableID int64, _ poker.TableView) {
	s.mu.Lock()
	res, ok := s.pokerHandReservations[tableID]
	delete(s.pokerHandReservations, tableID)
	s.mu.Unlock()
	if ok && res.reserved.GreaterThan(decimal.Zero) {
		_ = s.governor.SettleBotVsHuman(s.ctx, SettlementInput{
			GameCode:       "poker",
			ReferenceType:  "poker_hand_release",
			ReferenceID:    tableID,
			HumanUserID:    res.humanID,
			BotUserID:      0,
			HumanBet:       decimal.Zero,
			HumanPayout:    decimal.Zero,
			SkillModeUsed:  res.mode,
			ReservedAmount: res.reserved,
		})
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

	bb, _ := decimal.NewFromString(state.BigBlind)
	if bb.LessThanOrEqual(decimal.Zero) {
		bb = decimal.RequireFromString("0.10")
	}
	exposure := bb.Mul(decimal.NewFromInt(8))
	mode, reserved, err := s.governor.DecideSkillModeAndReserve(s.ctx, "poker", humanID, exposure)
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

func (s *Scheduler) reconcileAmbientMatches() {
	if s.pool == nil || s.matchManager == nil {
		return
	}
	settings, err := s.governor.GetSettings(s.ctx)
	if err != nil || !settings.Enabled {
		return
	}

	games := []string{"bura", "chess", "checkers"}
	microStakes := []string{"0.20", "0.25", "0.50"}
	chessClocks := []int{180, 300, 600}

	for idx, gameCode := range games {
		var openWaitingCount int
		if err := s.pool.QueryRow(s.ctx, `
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
		`, gameCode).Scan(&openWaitingCount); err != nil {
			continue
		}

		var liveAmbientCount int
		if err := s.pool.QueryRow(s.ctx, `
			SELECT COUNT(*)
			FROM matches m
			JOIN games g ON g.id = m.game_id
			WHERE m.status = 'active'
			  AND m.is_bot_only = TRUE
			  AND g.code = $1
		`, gameCode).Scan(&liveAmbientCount); err != nil {
			continue
		}

		desiredOpen := 1
		if r, rErr := cryptoRoll(2); rErr == nil && r == 1 {
			desiredOpen = 2
		}
		for i := openWaitingCount; i < desiredOpen; i++ {
			bot, ok := s.pickBotForGame(gameCode)
			if !ok {
				break
			}
			stakeIdx, _ := cryptoRoll(int64(len(microStakes)))
			stake := decimal.RequireFromString(microStakes[stakeIdx])
			tc := 300
			if gameCode == "chess" {
				tcIdx, _ := cryptoRoll(int64(len(chessClocks)))
				tc = chessClocks[tcIdx]
			}
			if _, err := s.matchManager.CreateHouseBotWaitingTable(s.ctx, bot.UserID, gameCode, stake, tc); err != nil {
				s.logger.Debug("ambient_waiting_table_failed", "game", gameCode, "error", err)
				break
			}
		}

		desiredLive := 1
		if settings.AmbientLiveMatches >= 6 || (idx == 0 && settings.AmbientLiveMatches >= 4) {
			desiredLive = 2
		}
		for i := liveAmbientCount; i < desiredLive; i++ {
			botA, botB, ok := s.pickBotPair(gameCode)
			if !ok {
				break
			}
			stake := decimal.RequireFromString("0.50")
			if _, err := s.matchManager.CreateHouseBotOnlyMatch(s.ctx, botA.UserID, botB.UserID, gameCode, stake, 300); err != nil {
				s.logger.Debug("ambient_bot_match_failed", "game", gameCode, "error", err)
				break
			}
			low, high := botA.UserID, botB.UserID
			if low > high {
				low, high = high, low
			}
			_, _ = s.pool.Exec(s.ctx, `
				INSERT INTO bot_pair_cooldowns (bot_a_id, bot_b_id, last_played_at)
				VALUES ($1, $2, NOW())
				ON CONFLICT (bot_a_id, bot_b_id) DO UPDATE SET last_played_at = NOW()
			`, low, high)
		}
	}
}

func (s *Scheduler) reconcilePokerTables() {
	if s.pool == nil || s.pokerManager == nil {
		return
	}
	settings, err := s.governor.GetSettings(s.ctx)
	if err != nil || !settings.Enabled {
		return
	}

	tables, err := s.pokerManager.ListTables(s.ctx, 0)
	if err != nil {
		return
	}

	now := time.Now().UTC()
	for _, tbl := range tables {
		if !tbl.IsActive {
			continue
		}
		bb, _ := decimal.NewFromString(tbl.BigBlind)
		canJoin, err := s.governor.CanBotJoinPoker(s.ctx, bb)
		if err != nil || !canJoin {
			continue
		}

		view, err := s.pokerManager.GetTableState(tbl.ID, 0)
		if err != nil {
			continue
		}

		desiredBots := 3
		maxBots := tbl.MaxSeats - 1
		if tbl.MaxSeats >= 9 {
			desiredBots = 5
			maxBots = tbl.MaxSeats - 2
		}
		if desiredBots > maxBots {
			desiredBots = maxBots
		}

		currentBots := 0
		openSeats := make([]int, 0, tbl.MaxSeats)
		for _, seat := range view.Seats {
			if !seat.Occupied {
				openSeats = append(openSeats, seat.SeatIndex)
				continue
			}
			if s.IsBot(seat.UserID) {
				currentBots++
				s.mu.Lock()
				sess, hasSess := s.pokerSessions[seat.UserID]
				s.mu.Unlock()
				if hasSess && now.After(sess.leaveAt) && !seat.InHand {
					_ = s.pokerManager.LeaveHouseBot(s.ctx, tbl.ID, seat.UserID)
					s.mu.Lock()
					delete(s.pokerSessions, seat.UserID)
					s.mu.Unlock()
					currentBots--
					openSeats = append(openSeats, seat.SeatIndex)
				}
			}
		}

		if currentBots < desiredBots && len(openSeats) > 0 {
			toSeat := minInt(desiredBots-currentBots, len(openSeats))
			minBuy, _ := decimal.NewFromString(tbl.MinBuyIn)
			maxBuy, _ := decimal.NewFromString(tbl.MaxBuyIn)
			buyIn := minBuy.Add(maxBuy).Div(decimal.NewFromInt(2)).Round(moneyScale)
			if buyIn.LessThan(minBuy) {
				buyIn = minBuy
			}
			for i := 0; i < toSeat; i++ {
				bot, ok := s.pickBotForGame("poker")
				if !ok {
					break
				}
				if err := s.pokerManager.SeatHouseBot(s.ctx, tbl.ID, openSeats[i], bot.UserID, bot.Username, buyIn); err == nil {
					mins := 25
					if r, rErr := cryptoRoll(40); rErr == nil {
						mins += int(r)
					}
					s.mu.Lock()
					s.pokerSessions[bot.UserID] = pokerSeatSession{
						tableID:   tbl.ID,
						botUserID: bot.UserID,
						leaveAt:   now.Add(time.Duration(mins) * time.Minute),
					}
					s.mu.Unlock()
				}
			}
		}
	}
}

func (s *Scheduler) pickBotForGame(gameCode string) (BotRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	hour := int16(time.Now().Hour())
	preferred := make([]BotRecord, 0, len(s.botList))
	fallback := make([]BotRecord, 0, len(s.botList))

	for _, b := range s.botList {
		if _, seated := s.pokerSessions[b.UserID]; seated && gameCode == "poker" {
			continue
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
		pool = s.botList
	}
	if len(pool) == 0 {
		return BotRecord{}, false
	}
	idx, _ := cryptoRoll(int64(len(pool)))
	return pool[idx], true
}

func (s *Scheduler) pickBotPair(gameCode string) (BotRecord, BotRecord, bool) {
	s.mu.Lock()
	candidates := make([]BotRecord, 0, len(s.botList))
	for _, b := range s.botList {
		if slices.Contains(b.PreferredGames, gameCode) {
			candidates = append(candidates, b)
		}
	}
	s.mu.Unlock()

	if len(candidates) < 2 {
		return BotRecord{}, BotRecord{}, false
	}

	for attempt := 0; attempt < 25; attempt++ {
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
		if s.pairAllowed(a.UserID, b.UserID, a.DailyMatchCap, b.DailyMatchCap) {
			return a, b, true
		}
	}
	return BotRecord{}, BotRecord{}, false
}

func (s *Scheduler) pairAllowed(botA int64, botB int64, capA int16, capB int16) bool {
	if s.pool == nil {
		return true
	}
	low, high := botA, botB
	if low > high {
		low, high = high, low
	}
	var recentPair bool
	_ = s.pool.QueryRow(s.ctx, `
		SELECT EXISTS(
			SELECT 1 FROM bot_pair_cooldowns
			WHERE bot_a_id = $1 AND bot_b_id = $2 AND last_played_at > NOW() - INTERVAL '48 hours'
		)
	`, low, high).Scan(&recentPair)
	if recentPair {
		return false
	}

	var countA, countB int
	_ = s.pool.QueryRow(s.ctx, `
		SELECT COUNT(*) FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE mp.user_id = $1 AND m.created_at >= CURRENT_DATE
	`, botA).Scan(&countA)
	_ = s.pool.QueryRow(s.ctx, `
		SELECT COUNT(*) FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE mp.user_id = $1 AND m.created_at >= CURRENT_DATE
	`, botB).Scan(&countB)

	return countA < int(capA) && countB < int(capB)
}

func (s *Scheduler) isBotLocked(userID int64) bool {
	_, ok := s.botsByID[userID]
	return ok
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
		return ChooseChessMove(pv, mode)
	case checkers.GameCode:
		var pv checkers.PlayerView
		if err := json.Unmarshal(raw, &pv); err != nil {
			return nil, err
		}
		return ChooseCheckersMove(pv, mode)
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
