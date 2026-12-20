package devsim

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/notnil/chess"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	chessgame "pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/wallet"
)

const (
	defaultAutoJoinDelay    = 1500 * time.Millisecond
	defaultMinMoveDelay     = 1200 * time.Millisecond
	defaultMaxMoveDelay     = 2200 * time.Millisecond
	defaultActionTimeout    = 10 * time.Second
	liveShowcasePerGame     = 2
	liveShowcaseCheckPeriod = 15 * time.Second
)

var (
	showcaseGameCodes    = []string{checkers.GameCode, bura.GameCode, chessgame.GameCode}
	showcaseStakes       = []string{"0.5", "1", "2"}
	showcaseChessClocks  = []int{180, 300, 600}
)

type MatchBotConfig struct {
	AutoJoinDelay time.Duration
	MinMoveDelay  time.Duration
	MaxMoveDelay  time.Duration
}

type MatchBotSimulator struct {
	scheduler     *botScheduler
	pool          *pgxpool.Pool
	walletService *wallet.Service
	matchManager  *engine.MatchManager
	cfg           MatchBotConfig
	logger        *slog.Logger
	showcaseOnce  sync.Once
	showcaseWG    sync.WaitGroup
}

func NewMatchBotSimulator(
	parentCtx context.Context,
	pool *pgxpool.Pool,
	walletService *wallet.Service,
	matchManager *engine.MatchManager,
	cfg MatchBotConfig,
	logger *slog.Logger,
) *MatchBotSimulator {
	if cfg.AutoJoinDelay <= 0 {
		cfg.AutoJoinDelay = defaultAutoJoinDelay
	}
	if cfg.MinMoveDelay <= 0 {
		cfg.MinMoveDelay = defaultMinMoveDelay
	}
	if cfg.MaxMoveDelay < cfg.MinMoveDelay {
		cfg.MaxMoveDelay = defaultMaxMoveDelay
		if cfg.MaxMoveDelay < cfg.MinMoveDelay {
			cfg.MaxMoveDelay = cfg.MinMoveDelay
		}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &MatchBotSimulator{
		scheduler:     newBotScheduler(parentCtx),
		pool:          pool,
		walletService: walletService,
		matchManager:  matchManager,
		cfg:           cfg,
		logger:        logger,
	}
}

func (s *MatchBotSimulator) Stop() {
	s.scheduler.Stop()
	s.showcaseWG.Wait()
}

func (s *MatchBotSimulator) StartLiveShowcase() {
	if s.pool == nil || s.walletService == nil || s.matchManager == nil {
		return
	}
	s.showcaseOnce.Do(func() {
		s.showcaseWG.Add(1)
		go func() {
			defer s.showcaseWG.Done()
			s.cleanupOrphanedBotMatches()
			s.ensureLiveShowcaseMatches()

			ticker := time.NewTicker(liveShowcaseCheckPeriod)
			defer ticker.Stop()
			for {
				select {
				case <-s.scheduler.Context().Done():
					return
				case <-ticker.C:
					s.ensureLiveShowcaseMatches()
				}
			}
		}()
	})
}

func (s *MatchBotSimulator) cleanupOrphanedBotMatches() {
	ctx, cancel := context.WithTimeout(s.scheduler.Context(), defaultActionTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT m.id, m.stake_amount::text
		FROM matches m
		WHERE m.status = 'active'
		  AND m.tournament_id IS NULL
		  AND NOT EXISTS (
		      SELECT 1 FROM match_players mp
		      JOIN users u ON u.id = mp.user_id
		      WHERE mp.match_id = m.id AND u.is_bot = FALSE
		  )
	`)
	if err != nil {
		s.logger.Warn("devsim_query_orphaned_matches_failed", "error", err)
		return
	}
	type orphanRow struct {
		id    int64
		stake decimal.Decimal
	}
	orphans := make([]orphanRow, 0)
	for rows.Next() {
		var (
			id       int64
			stakeStr string
		)
		if scanErr := rows.Scan(&id, &stakeStr); scanErr != nil {
			continue
		}
		if s.matchManager.HasActiveMatch(id) {
			continue
		}
		stake, parseErr := decimal.NewFromString(stakeStr)
		if parseErr != nil {
			continue
		}
		orphans = append(orphans, orphanRow{id: id, stake: stake})
	}
	rows.Close()

	for _, o := range orphans {
		s.cancelOrphanedBotMatch(ctx, o.id, o.stake)
	}
}

func (s *MatchBotSimulator) cancelOrphanedBotMatch(ctx context.Context, matchID int64, stake decimal.Decimal) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var status string
	if err := tx.QueryRow(ctx, "SELECT status FROM matches WHERE id = $1 FOR UPDATE", matchID).Scan(&status); err != nil || status != "active" {
		return
	}

	pRows, err := tx.Query(ctx, "SELECT user_id FROM match_players WHERE match_id = $1 ORDER BY user_id ASC", matchID)
	if err != nil {
		return
	}
	playerIDs := make([]int64, 0, 2)
	for pRows.Next() {
		var uid int64
		if scanErr := pRows.Scan(&uid); scanErr == nil {
			playerIDs = append(playerIDs, uid)
		}
	}
	pRows.Close()

	if _, err := tx.Exec(ctx, "UPDATE matches SET status = 'canceled', finished_at = NOW() WHERE id = $1", matchID); err != nil {
		return
	}
	if stake.GreaterThan(decimal.Zero) {
		for _, uid := range playerIDs {
			_ = s.walletService.RefundStakeTx(ctx, tx, uid, stake, matchID)
		}
	}
	_ = tx.Commit(ctx)
}

func (s *MatchBotSimulator) ensureLiveShowcaseMatches() {
	ctx, cancel := context.WithTimeout(s.scheduler.Context(), 20*time.Second)
	defer cancel()

	botIDs, err := listBotIDs(ctx, s.pool)
	if err != nil || len(botIDs) < 2 {
		return
	}

	for _, gameCode := range showcaseGameCodes {
		if ctx.Err() != nil {
			return
		}
		activeCount := s.countLiveBotMatches(ctx, gameCode)
		for activeCount < liveShowcasePerGame {
			if ctx.Err() != nil {
				return
			}
			if !s.spawnBotVsBotMatch(ctx, gameCode, botIDs) {
				break
			}
			activeCount++
		}
	}
}

func (s *MatchBotSimulator) countLiveBotMatches(ctx context.Context, gameCode string) int {
	ids := s.matchManager.ActiveMatchIDsByGame(gameCode)
	if len(ids) == 0 {
		return 0
	}
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM matches m
		WHERE m.id = ANY($1)
		  AND m.status = 'active'
		  AND NOT EXISTS (
		      SELECT 1 FROM match_players mp
		      JOIN users u ON u.id = mp.user_id
		      WHERE mp.match_id = m.id AND u.is_bot = FALSE
		  )
	`, ids).Scan(&count)
	if err != nil {
		return len(ids)
	}
	return count
}

func (s *MatchBotSimulator) spawnBotVsBotMatch(ctx context.Context, gameCode string, botIDs []int64) bool {
	if len(botIDs) < 2 {
		return false
	}
	firstIdx := cryptoRandInt(len(botIDs))
	secondIdx := cryptoRandInt(len(botIDs) - 1)
	if secondIdx >= firstIdx {
		secondIdx++
	}
	bot1 := botIDs[firstIdx]
	bot2 := botIDs[secondIdx]

	stake := decimal.RequireFromString(showcaseStakes[cryptoRandInt(len(showcaseStakes))])
	timeControlSec := 0
	if gameCode == chessgame.GameCode {
		timeControlSec = showcaseChessClocks[cryptoRandInt(len(showcaseChessClocks))]
	}

	if err := EnsureBotBalance(ctx, s.pool, s.walletService, bot1, stake); err != nil {
		s.logger.Warn("devsim_showcase_topup_failed", "bot_id", bot1, "error", err)
		return false
	}
	if err := EnsureBotBalance(ctx, s.pool, s.walletService, bot2, stake); err != nil {
		s.logger.Warn("devsim_showcase_topup_failed", "bot_id", bot2, "error", err)
		return false
	}

	table, err := s.matchManager.CreateTable(ctx, bot1, gameCode, stake, timeControlSec, "127.0.0.1")
	if err != nil {
		s.logger.Warn("devsim_showcase_create_failed", "game", gameCode, "error", err)
		return false
	}
	if _, err := s.matchManager.JoinTable(ctx, table.ID, bot2, "127.0.0.1"); err != nil {
		_ = s.matchManager.CancelTable(ctx, table.ID, bot1)
		s.logger.Warn("devsim_showcase_join_failed", "game", gameCode, "match_id", table.ID, "error", err)
		return false
	}
	s.logger.Info("devsim_showcase_match_started", "match_id", table.ID, "game", gameCode, "bot1", bot1, "bot2", bot2, "time_control_sec", timeControlSec)
	return true
}

func (s *MatchBotSimulator) OnTableCreated(matchID int64, gameCode string, creatorID int64, stake decimal.Decimal) {
	if s.matchManager == nil || matchID <= 0 || creatorID <= 0 {
		return
	}
	if isBotUser(s.scheduler.Context(), s.pool, creatorID) {
		return
	}

	s.scheduler.Schedule(s.cfg.AutoJoinDelay, func() {
		s.autoJoinMatch(matchID, gameCode, creatorID, stake)
	})
}

func (s *MatchBotSimulator) OnMatchTurn(matchID int64, gameCode string, turnUserID int64, game engine.GameEngine) {
	if s.matchManager == nil || matchID <= 0 || turnUserID <= 0 || game == nil {
		return
	}
	if !isBotUser(s.scheduler.Context(), s.pool, turnUserID) {
		return
	}

	state := game.StateForPlayer(turnUserID)
	delay := randomDelay(s.cfg.MinMoveDelay, s.cfg.MaxMoveDelay)
	s.scheduler.Schedule(delay, func() {
		s.playTurn(matchID, gameCode, turnUserID, state)
	})
}

func (s *MatchBotSimulator) autoJoinMatch(matchID int64, gameCode string, creatorID int64, stake decimal.Decimal) {
	ctx, cancel := context.WithTimeout(s.scheduler.Context(), defaultActionTimeout)
	defer cancel()

	botID, ok := s.pickAvailableBot(ctx, creatorID)
	if !ok {
		s.logger.Warn("devsim_no_available_bot", "match_id", matchID, "game", gameCode)
		return
	}

	if err := EnsureBotBalance(ctx, s.pool, s.walletService, botID, stake); err != nil {
		s.logger.Warn("devsim_bot_balance_topup_failed", "bot_id", botID, "error", err)
		return
	}

	if _, err := s.matchManager.JoinTable(ctx, matchID, botID, "127.0.0.1"); err != nil {
		if errors.Is(err, engine.ErrMatchNotWaiting) || errors.Is(err, engine.ErrMatchNotFound) || errors.Is(err, engine.ErrSelfJoin) {
			return
		}
		s.logger.Warn("devsim_auto_join_failed", "match_id", matchID, "bot_id", botID, "error", err)
		return
	}
	s.logger.Info("devsim_bot_auto_joined", "match_id", matchID, "game", gameCode, "bot_id", botID)
}

func (s *MatchBotSimulator) pickAvailableBot(ctx context.Context, excludeUserID int64) (int64, bool) {
	if s.pool == nil {
		return 0, false
	}

	idleRows, err := s.pool.Query(ctx, `
		SELECT u.id
		FROM users u
		WHERE u.is_bot = TRUE
		  AND u.is_blocked = FALSE
		  AND u.id <> $1
		  AND NOT EXISTS (
		      SELECT 1
		      FROM match_players mp
		      JOIN matches m ON m.id = mp.match_id
		      WHERE mp.user_id = u.id AND m.status = 'active'
		  )
	`, excludeUserID)
	if err == nil {
		candidates := make([]int64, 0)
		for idleRows.Next() {
			var id int64
			if scanErr := idleRows.Scan(&id); scanErr == nil {
				candidates = append(candidates, id)
			}
		}
		idleRows.Close()
		if len(candidates) > 0 {
			return candidates[cryptoRandInt(len(candidates))], true
		}
	}

	allIDs, err := listBotIDs(ctx, s.pool)
	if err != nil {
		return 0, false
	}
	filtered := make([]int64, 0, len(allIDs))
	for _, id := range allIDs {
		if id != excludeUserID {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 0 {
		return 0, false
	}
	return filtered[cryptoRandInt(len(filtered))], true
}

func (s *MatchBotSimulator) playTurn(matchID int64, gameCode string, botUserID int64, state any) {
	payload, ok := chooseMovePayload(gameCode, state)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(s.scheduler.Context(), defaultActionTimeout)
	defer cancel()

	if err := s.matchManager.SubmitBotMove(ctx, matchID, botUserID, payload); err != nil {
		if errors.Is(err, engine.ErrMatchNotActive) ||
			errors.Is(err, checkers.ErrGameFinished) ||
			errors.Is(err, checkers.ErrNotYourTurn) ||
			errors.Is(err, bura.ErrGameFinished) ||
			errors.Is(err, bura.ErrNotYourTurn) ||
			errors.Is(err, chessgame.ErrGameFinished) ||
			errors.Is(err, chessgame.ErrNotYourTurn) ||
			errors.Is(err, poker.ErrGameFinished) ||
			errors.Is(err, poker.ErrNotYourTurn) {
			return
		}
		s.logger.Warn("devsim_bot_move_failed", "match_id", matchID, "game", gameCode, "bot_id", botUserID, "error", err)
	}
}

func chooseMovePayload(gameCode string, state any) (json.RawMessage, bool) {
	switch gameCode {
	case checkers.GameCode:
		view, ok := extractCheckersView(state)
		if !ok {
			return nil, false
		}
		return chooseCheckersMove(view)
	case bura.GameCode:
		view, ok := extractBuraView(state)
		if !ok {
			return nil, false
		}
		return chooseBuraMove(view)
	case chessgame.GameCode:
		view, ok := extractChessView(state)
		if !ok {
			return nil, false
		}
		return chooseChessMove(view)
	case poker.GameCode:
		view, ok := extractHeadsUpPokerView(state)
		if !ok {
			return nil, false
		}
		return chooseHeadsUpPokerMove(view)
	default:
		return nil, false
	}
}

func extractCheckersView(state any) (checkers.PlayerView, bool) {
	if v, ok := state.(checkers.PlayerView); ok {
		return v, true
	}
	if v, ok := state.(*checkers.PlayerView); ok && v != nil {
		return *v, true
	}
	return checkers.PlayerView{}, false
}

func extractBuraView(state any) (bura.PlayerView, bool) {
	if v, ok := state.(bura.PlayerView); ok {
		return v, true
	}
	if v, ok := state.(*bura.PlayerView); ok && v != nil {
		return *v, true
	}
	return bura.PlayerView{}, false
}

func extractChessView(state any) (chessgame.PlayerView, bool) {
	if v, ok := state.(chessgame.PlayerView); ok {
		return v, true
	}
	if v, ok := state.(*chessgame.PlayerView); ok && v != nil {
		return *v, true
	}
	return chessgame.PlayerView{}, false
}

func extractHeadsUpPokerView(state any) (poker.PlayerView, bool) {
	if v, ok := state.(poker.PlayerView); ok {
		return v, true
	}
	if v, ok := state.(*poker.PlayerView); ok && v != nil {
		return *v, true
	}
	return poker.PlayerView{}, false
}

func chooseCheckersMove(view checkers.PlayerView) (json.RawMessage, bool) {
	if view.Finished || len(view.LegalMoves) == 0 {
		return nil, false
	}

	captures := make([]checkers.LegalMove, 0)
	for _, mv := range view.LegalMoves {
		if mv.Capture {
			captures = append(captures, mv)
		}
	}

	pool := view.LegalMoves
	if len(captures) > 0 {
		pool = captures
	}

	bestScore := -1000
	bestMoves := make([]checkers.LegalMove, 0, len(pool))
	for _, mv := range pool {
		score := scoreCheckersMove(mv, view.YouAre)
		if score > bestScore {
			bestScore = score
			bestMoves = []checkers.LegalMove{mv}
		} else if score == bestScore {
			bestMoves = append(bestMoves, mv)
		}
	}

	chosen := bestMoves[cryptoRandInt(len(bestMoves))]
	raw, err := json.Marshal(map[string][2]int{
		"from": chosen.From,
		"to":   chosen.To,
	})
	return raw, err == nil
}

func scoreCheckersMove(mv checkers.LegalMove, side string) int {
	score := 0
	if mv.Capture {
		score += 100
	}
	switch side {
	case "white":
		score += (7 - mv.To[0]) * 3
		if mv.To[0] == 0 {
			score += 25
		}
	case "black":
		score += mv.To[0] * 3
		if mv.To[0] == 7 {
			score += 25
		}
	}
	if mv.To[1] >= 2 && mv.To[1] <= 5 {
		score += 2
	}
	return score
}

type buraCardInfo struct {
	code     string
	suit     string
	points   int
	strength int
}

func chooseBuraMove(view bura.PlayerView) (json.RawMessage, bool) {
	if view.Finished || len(view.Hand) == 0 {
		return nil, false
	}

	hand := make([]buraCardInfo, 0, len(view.Hand))
	for _, code := range view.Hand {
		if c, ok := parseBuraCardInfo(code); ok {
			hand = append(hand, c)
		}
	}
	if len(hand) == 0 {
		return nil, false
	}

	if view.Phase == "attack" {
		if view.CanDeclareBura {
			raw, err := json.Marshal(map[string]any{"action": "declare_bura"})
			return raw, err == nil
		}
		if view.OwnPoints >= 31 {
			raw, err := json.Marshal(map[string]any{"action": "declare_win"})
			return raw, err == nil
		}
		attackCodes := pickBuraAttackCards(hand, view.TrumpSuit)
		raw, err := json.Marshal(map[string]any{
			"action": "attack",
			"cards":  attackCodes,
		})
		return raw, err == nil
	}

	if view.Phase == "defend" {
		need := len(view.AttackCards)
		if need <= 0 || need > len(hand) {
			return nil, false
		}
		attack := make([]buraCardInfo, 0, need)
		for _, code := range view.AttackCards {
			if c, ok := parseBuraCardInfo(code); ok {
				attack = append(attack, c)
			}
		}
		if len(attack) != need {
			return nil, false
		}

		if beatCodes, ok := findCheapestBuraDefense(attack, hand, view.TrumpSuit); ok {
			raw, err := json.Marshal(map[string]any{
				"action": "defend",
				"cards":  beatCodes,
				"take":   true,
			})
			return raw, err == nil
		}

		discard := pickLowestBuraCards(hand, need, view.TrumpSuit)
		raw, err := json.Marshal(map[string]any{
			"action": "defend",
			"cards":  discard,
			"take":   false,
		})
		return raw, err == nil
	}

	return nil, false
}

func pickBuraAttackCards(hand []buraCardInfo, trumpSuit string) []string {
	bySuit := make(map[string][]buraCardInfo)
	for _, c := range hand {
		bySuit[c.suit] = append(bySuit[c.suit], c)
	}

	bestCost := 10000
	var bestGroup []buraCardInfo
	for suit, cards := range bySuit {
		slices.SortFunc(cards, func(a buraCardInfo, b buraCardInfo) int {
			if a.points != b.points {
				return a.points - b.points
			}
			return a.strength - b.strength
		})
		suitPenalty := 0
		if suit == trumpSuit {
			suitPenalty = 200
		}
		cost := suitPenalty + cards[0].points*10 + cards[0].strength
		if len(cards) > 1 && suit != trumpSuit {
			cost -= 5
		}
		if cost < bestCost {
			bestCost = cost
			bestGroup = cards
		}
	}

	if len(bestGroup) == 0 {
		return []string{hand[0].code}
	}
	if len(bestGroup) > 1 && bestGroup[0].suit != trumpSuit {
		totalPts := 0
		for _, c := range bestGroup {
			totalPts += c.points
		}
		if totalPts <= 11 {
			out := make([]string, len(bestGroup))
			for i, c := range bestGroup {
				out[i] = c.code
			}
			return out
		}
	}
	return []string{bestGroup[0].code}
}

func findCheapestBuraDefense(attack []buraCardInfo, hand []buraCardInfo, trumpSuit string) ([]string, bool) {
	need := len(attack)
	bestScore := 100000
	var best []string

	var search func(start int, picked []buraCardInfo)
	search = func(start int, picked []buraCardInfo) {
		if len(picked) == need {
			if !buraCanBeatAll(attack, picked, trumpSuit) {
				return
			}
			cost := 0
			for _, c := range picked {
				if c.suit == trumpSuit {
					cost += 100
				}
				cost += c.points*5 + c.strength
			}
			if cost < bestScore {
				bestScore = cost
				best = make([]string, need)
				for i, c := range picked {
					best[i] = c.code
				}
			}
			return
		}
		for i := start; i <= len(hand)-(need-len(picked)); i++ {
			search(i+1, append(picked, hand[i]))
		}
	}

	search(0, make([]buraCardInfo, 0, need))
	if best == nil {
		return nil, false
	}
	return best, true
}

func pickLowestBuraCards(hand []buraCardInfo, need int, trumpSuit string) []string {
	sorted := slices.Clone(hand)
	slices.SortFunc(sorted, func(a buraCardInfo, b buraCardInfo) int {
		aTrump := 0
		if a.suit == trumpSuit {
			aTrump = 1
		}
		bTrump := 0
		if b.suit == trumpSuit {
			bTrump = 1
		}
		if aTrump != bTrump {
			return aTrump - bTrump
		}
		if a.points != b.points {
			return a.points - b.points
		}
		return a.strength - b.strength
	})

	out := make([]string, need)
	for i := range need {
		out[i] = sorted[i].code
	}
	return out
}

func buraCanBeatAll(attack []buraCardInfo, defense []buraCardInfo, trumpSuit string) bool {
	used := make([]bool, len(defense))
	var match func(int) bool
	match = func(atkIdx int) bool {
		if atkIdx == len(attack) {
			return true
		}
		for defIdx := range defense {
			if used[defIdx] {
				continue
			}
			if buraCardBeats(defense[defIdx], attack[atkIdx], trumpSuit) {
				used[defIdx] = true
				if match(atkIdx + 1) {
					return true
				}
				used[defIdx] = false
			}
		}
		return false
	}
	return match(0)
}

func buraCardBeats(defender buraCardInfo, attacker buraCardInfo, trumpSuit string) bool {
	if defender.suit == attacker.suit {
		return defender.strength > attacker.strength
	}
	return defender.suit == trumpSuit && attacker.suit != trumpSuit
}

func parseBuraCardInfo(code string) (buraCardInfo, bool) {
	if len(code) < 2 || len(code) > 3 {
		return buraCardInfo{}, false
	}
	suit := code[len(code)-1:]
	rank := code[:len(code)-1]
	var strength, points int
	switch rank {
	case "6":
		strength, points = 0, 0
	case "7":
		strength, points = 1, 0
	case "8":
		strength, points = 2, 0
	case "9":
		strength, points = 3, 0
	case "J":
		strength, points = 4, 2
	case "Q":
		strength, points = 5, 3
	case "K":
		strength, points = 6, 4
	case "10":
		strength, points = 7, 10
	case "A":
		strength, points = 8, 11
	default:
		return buraCardInfo{}, false
	}
	return buraCardInfo{
		code:     code,
		suit:     suit,
		points:   points,
		strength: strength,
	}, true
}

func chooseChessMove(view chessgame.PlayerView) (json.RawMessage, bool) {
	if view.Finished || len(view.LegalMoves) == 0 {
		return nil, false
	}

	chosen := view.LegalMoves[cryptoRandInt(len(view.LegalMoves))]
	if view.FEN != "" {
		if best, ok := selectBestChessUCI(view.FEN, view.LegalMoves); ok {
			chosen = best
		}
	}

	raw, err := json.Marshal(map[string]string{"uci": chosen})
	return raw, err == nil
}

func selectBestChessUCI(fen string, legalMoves []string) (string, bool) {
	fenOpt, err := chess.FEN(fen)
	if err != nil {
		return "", false
	}
	baseGame := chess.NewGame(fenOpt, chess.UseNotation(chess.UCINotation{}))
	basePos := baseGame.Position()
	notation := chess.UCINotation{}
	allowed := make(map[string]struct{}, len(legalMoves))
	for _, u := range legalMoves {
		allowed[u] = struct{}{}
	}

	bestScore := -1000000
	candidates := make([]string, 0)
	for _, mv := range basePos.ValidMoves() {
		uci := notation.Encode(basePos, mv)
		if _, ok := allowed[uci]; !ok {
			continue
		}
		score := scoreChessMove(basePos, mv)
		if score > bestScore {
			bestScore = score
			candidates = []string{uci}
		} else if score == bestScore {
			candidates = append(candidates, uci)
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	return candidates[cryptoRandInt(len(candidates))], true
}

func scoreChessMove(pos *chess.Position, mv *chess.Move) int {
	nextPos := pos.Update(mv)
	if nextPos.Status() == chess.Checkmate {
		return 100000
	}

	score := 0
	if captured := pos.Board().Piece(mv.S2()); captured != chess.NoPiece {
		attacker := pos.Board().Piece(mv.S1())
		score += chessPieceValue(captured.Type())*10 - chessPieceValue(attacker.Type())
	}
	if mv.Promo() != chess.NoPieceType {
		score += chessPieceValue(mv.Promo()) * 9
	}
	if mv.HasTag(chess.Check) {
		score += 45
	}

	sq := mv.S2()
	file := int(sq.File())
	rank := int(sq.Rank())
	if file >= 2 && file <= 5 && rank >= 2 && rank <= 5 {
		score += 8
	}

	worstReply := 0
	for _, reply := range nextPos.ValidMoves() {
		afterReply := nextPos.Update(reply)
		if afterReply.Status() == chess.Checkmate {
			return -90000
		}
		if victim := nextPos.Board().Piece(reply.S2()); victim != chess.NoPiece {
			val := chessPieceValue(victim.Type()) * 8
			if val > worstReply {
				worstReply = val
			}
		}
	}
	score -= worstReply
	return score
}

func chessPieceValue(pt chess.PieceType) int {
	switch pt {
	case chess.Pawn:
		return 10
	case chess.Knight, chess.Bishop:
		return 30
	case chess.Rook:
		return 50
	case chess.Queen:
		return 90
	case chess.King:
		return 500
	default:
		return 0
	}
}

func chooseHeadsUpPokerMove(view poker.PlayerView) (json.RawMessage, bool) {
	if view.Finished || view.Street == "showdown" {
		return nil, false
	}
	var payload map[string]any
	if view.ToCall == 0 {
		if view.YourChips > view.MinRaise && cryptoRandInt(100) < 25 {
			target := view.CurrentBet + view.MinRaise
			if target-view.YourStreetBet <= view.YourChips {
				payload = map[string]any{"action": "raise", "amount": target}
			}
		}
		if payload == nil {
			payload = map[string]any{"action": "check"}
		}
	} else {
		if view.ToCall > view.BigBlind*4 && cryptoRandInt(100) < 55 {
			payload = map[string]any{"action": "fold"}
		} else {
			payload = map[string]any{"action": "call"}
		}
	}
	raw, err := json.Marshal(payload)
	return raw, err == nil
}
