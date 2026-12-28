package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/wallet"
)

const (
	freeGameCodeChess    = "chess"
	freeGameCodeCheckers = "checkers"
	freeGameCodeBura     = "bura"

	errCodeFreeGamesLimit = "FREE_GAMES_LIMIT_REACHED"
	rematchOfferTTL       = 15 * time.Second
	eloKFactor            = 24.0
	minELORating          = 100

	referralTicketMessageRU = "🎟 Ваш друг сыграл первую игру! Вы получили 1 билет на еженедельный бесплатный турнир."
)

var (
	ErrFreeGamesLimitReached = errors.New("daily free games limit reached")
	ErrFreeGameUnsupported   = errors.New("free games are supported only for chess, checkers, and bura")
	ErrRematchUnavailable    = errors.New("rematch is not available for this match")
)

type ShareCardCreator func(ctx context.Context, userID int64, username string, gameCode string, winAmount decimal.Decimal, isFreeGame bool) (shareCardURL string, shareBotLink string, err error)

type TelegramNotifier func(ctx context.Context, chatID int64, text string) error

type BotRematchGate func(ctx context.Context, humanID int64, botID int64, stake decimal.Decimal, isFreeGame bool) (bool, error)

type RematchResponse struct {
	Status         string     `json:"status"`
	SourceMatchID  int64      `json:"source_match_id"`
	MatchID        int64      `json:"match_id,omitempty"`
	GameCode       string     `json:"game_code"`
	StakeAmount    string     `json:"stake_amount"`
	IsFreeGame     bool       `json:"is_free_game"`
	TimeControlSec int        `json:"time_control_sec"`
	OpponentID     int64      `json:"opponent_id"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

type RematchOfferMessage struct {
	Type           string    `json:"type"`
	MatchID        int64     `json:"match_id"`
	NewMatchID     int64     `json:"new_match_id,omitempty"`
	FromUserID     int64     `json:"from_user_id,omitempty"`
	FromUsername   string    `json:"from_username,omitempty"`
	GameCode       string    `json:"game_code"`
	StakeAmount    string    `json:"stake_amount"`
	IsFreeGame     bool      `json:"is_free_game"`
	TimeControlSec int       `json:"time_control_sec"`
	ExpiresAt      time.Time `json:"expires_at,omitempty"`
}

type pendingRematchOffer struct {
	sourceMatchID  int64
	fromUserID     int64
	toUserID       int64
	gameCode       string
	stake          decimal.Decimal
	isFreeGame     bool
	timeControlSec int
	expiresAt      time.Time
	timer          *time.Timer
}

func isAllowedFreeGameCode(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case freeGameCodeChess, freeGameCodeCheckers, freeGameCodeBura:
		return true
	default:
		return false
	}
}

func resetAndCheckFreeGameSlotTx(ctx context.Context, tx pgx.Tx, userID int64, consume bool) error {
	var (
		usedToday  int
		needsReset bool
		isBot      bool
	)
	if err := tx.QueryRow(ctx, `
		SELECT free_games_used_today, (free_games_reset_date < CURRENT_DATE), is_bot
		FROM users
		WHERE id = $1
		FOR UPDATE
	`, userID).Scan(&usedToday, &needsReset, &isBot); err != nil {
		return fmt.Errorf("lock user free game state: %w", err)
	}
	if isBot {
		return nil
	}

	if needsReset {
		usedToday = 0
		if _, err := tx.Exec(ctx, `
			UPDATE users
			SET free_games_used_today = 0, free_games_reset_date = CURRENT_DATE
			WHERE id = $1
		`, userID); err != nil {
			return fmt.Errorf("reset user free game counter: %w", err)
		}
	}

	limit := db.GetFreeDailyGamesLimit(ctx, tx)
	if usedToday >= limit {
		return ErrFreeGamesLimitReached
	}

	if consume {
		if _, err := tx.Exec(ctx, `
			UPDATE users
			SET free_games_used_today = $1, free_games_reset_date = CURRENT_DATE
			WHERE id = $2
		`, usedToday+1, userID); err != nil {
			return fmt.Errorf("increment user free game counter: %w", err)
		}
	}
	return nil
}

func refundFreeGameSlotTx(ctx context.Context, tx pgx.Tx, userID int64) error {
	if _, err := tx.Exec(ctx, `
		UPDATE users
		SET free_games_used_today = GREATEST(0, free_games_used_today - 1)
		WHERE id = $1 AND is_bot = FALSE AND free_games_reset_date = CURRENT_DATE AND free_games_used_today > 0
	`, userID); err != nil {
		return fmt.Errorf("refund user free game slot: %w", err)
	}
	return nil
}

func loadFreeGameBoundsTx(ctx context.Context, tx pgx.Tx, rawGameCode string) (gameBounds, error) {
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	if !isAllowedFreeGameCode(gameCode) {
		return gameBounds{}, ErrFreeGameUnsupported
	}
	var (
		gb       gameBounds
		isActive bool
	)
	err := tx.QueryRow(ctx, `
		SELECT id, name, is_active
		FROM games
		WHERE code = $1
	`, gameCode).Scan(&gb.id, &gb.name, &isActive)
	if errors.Is(err, pgx.ErrNoRows) || !isActive {
		return gameBounds{}, ErrGameUnavailable
	}
	if err != nil {
		return gameBounds{}, fmt.Errorf("query free game bounds: %w", err)
	}
	gb.code = gameCode
	gb.commissionPct = decimal.Zero
	return gb, nil
}

func updateELORatingsTx(ctx context.Context, tx pgx.Tx, playerIDs []int64, winnerID int64, isDraw bool) error {
	if len(playerIDs) != 2 {
		return nil
	}
	sorted := slices.Clone(playerIDs)
	slices.Sort(sorted)

	type eloRow struct {
		id     int64
		rating int
		isBot  bool
	}
	rows := make([]eloRow, 0, 2)
	for _, uid := range sorted {
		var r eloRow
		r.id = uid
		if err := tx.QueryRow(ctx, `SELECT elo_rating, is_bot FROM users WHERE id = $1 FOR UPDATE`, uid).Scan(&r.rating, &r.isBot); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("lock user elo: %w", err)
		}
		rows = append(rows, r)
	}
	if rows[0].isBot && rows[1].isBot {
		return nil
	}

	s0, s1 := 0.5, 0.5
	if !isDraw {
		if winnerID == rows[0].id {
			s0, s1 = 1.0, 0.0
		} else if winnerID == rows[1].id {
			s0, s1 = 0.0, 1.0
		} else {
			return nil
		}
	}

	e0 := 1.0 / (1.0 + math.Pow(10, float64(rows[1].rating-rows[0].rating)/400.0))
	e1 := 1.0 - e0

	next0 := max(minELORating, int(math.Round(float64(rows[0].rating)+eloKFactor*(s0-e0))))
	next1 := max(minELORating, int(math.Round(float64(rows[1].rating)+eloKFactor*(s1-e1))))

	updates := []struct {
		row    eloRow
		rating int
	}{
		{row: rows[0], rating: next0},
		{row: rows[1], rating: next1},
	}
	for _, u := range updates {
		if u.row.isBot {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET elo_rating = $1 WHERE id = $2`, u.rating, u.row.id); err != nil {
			return fmt.Errorf("update user elo: %w", err)
		}
	}
	return nil
}

func (m *MatchManager) SetShareCardCreator(fn ShareCardCreator) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shareCardCreator = fn
}

func (m *MatchManager) SetTelegramNotifier(fn TelegramNotifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.telegramNotifier = fn
}

func (m *MatchManager) SetBotRematchGate(fn BotRematchGate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.botRematchGate = fn
}

func (m *MatchManager) IsFreeMatch(ctx context.Context, matchID int64) bool {
	if m.pool == nil || matchID <= 0 {
		return false
	}
	var isFree bool
	if err := m.pool.QueryRow(ctx, `SELECT is_free_game FROM matches WHERE id = $1`, matchID).Scan(&isFree); err != nil {
		return false
	}
	return isFree
}

func (m *MatchManager) awardReferralTicketIfFirstMatch(ctx context.Context, userID int64) (int64, int64, error) {
	if m.pool == nil || userID <= 0 {
		return 0, 0, nil
	}

	var (
		referrerID  int64
		providerUID string
	)
	err := m.pool.QueryRow(ctx, `
		WITH claimed AS (
			UPDATE users
			SET referral_ticket_awarded = TRUE
			WHERE id = $1
			  AND is_bot = FALSE
			  AND is_test = FALSE
			  AND referrer_id IS NOT NULL
			  AND referrer_id <> id
			  AND referral_ticket_awarded = FALSE
			RETURNING referrer_id
		)
		UPDATE users AS ref
		SET freeroll_tickets = ref.freeroll_tickets + 1
		FROM claimed
		WHERE ref.id = claimed.referrer_id
		  AND ref.is_bot = FALSE
		RETURNING ref.id, COALESCE((
			SELECT ui.provider_uid
			FROM user_identities ui
			WHERE ui.user_id = ref.id AND ui.provider = 'telegram'
			LIMIT 1
		), '')
	`, userID).Scan(&referrerID, &providerUID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("award referral freeroll ticket: %w", err)
	}

	var tgChatID int64
	if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(providerUID), 10, 64); parseErr == nil && parsed > 0 {
		tgChatID = parsed
	}
	return referrerID, tgChatID, nil
}

func (m *MatchManager) processReferralTicketsAfterMatch(ctx context.Context, playerIDs []int64) {
	m.mu.Lock()
	notifier := m.telegramNotifier
	m.mu.Unlock()

	for _, uid := range playerIDs {
		refID, tgChatID, err := m.awardReferralTicketIfFirstMatch(ctx, uid)
		if err != nil {
			m.logger.Error("award_referral_ticket_failed", "player_id", uid, "error", err)
			continue
		}
		if refID > 0 {
			m.logger.Info("referral_freeroll_ticket_awarded", "player_id", uid, "referrer_id", refID)
			if tgChatID > 0 && notifier != nil {
				chatID := tgChatID
				go func() {
					nCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if nErr := notifier(nCtx, chatID, referralTicketMessageRU); nErr != nil {
						m.logger.Error("referral_ticket_telegram_notify_failed", "referrer_id", refID, "error", nErr)
					}
				}()
			}
		}
	}
}

func (m *MatchManager) settleFreeMatch(ctx context.Context, am *activeMatch, res Result, stateJSON json.RawMessage, whiteMs int64, blackMs int64) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin free match settle tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var winnerID any
	if !res.IsDraw && res.WinnerID > 0 {
		winnerID = res.WinnerID
	}
	if _, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4,
		    commission_amount = 0, winner_id = $5, is_draw = $6, finished_at = NOW()
		WHERE id = $7
	`, statusFinished, stateJSON, whiteMs, blackMs, winnerID, res.IsDraw, am.id); err != nil {
		return fmt.Errorf("finalize free match: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE match_players
		SET payout_amount = 0
		WHERE match_id = $1
	`, am.id); err != nil {
		return fmt.Errorf("finalize free match players: %w", err)
	}

	if !am.isTestMatch {
		if err := updateELORatingsTx(ctx, tx, am.playerIDs, res.WinnerID, res.IsDraw); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

func (m *MatchManager) RequestRematch(ctx context.Context, sourceMatchID int64, requesterID int64, clientIP string) (RematchResponse, error) {
	if sourceMatchID <= 0 || requesterID <= 0 {
		return RematchResponse{}, ErrMatchNotFound
	}

	var (
		gameCode       string
		commissionStr  string
		stakeStr       string
		timeControlSec int
		isFreeGame     bool
		status         string
		tournamentID   *int64
	)
	err := m.pool.QueryRow(ctx, `
		SELECT g.code, g.commission_pct::text, m.stake_amount::text, m.time_control_sec,
		       m.is_free_game, m.status, m.tournament_id
		FROM matches m
		JOIN games g ON g.id = m.game_id
		WHERE m.id = $1
	`, sourceMatchID).Scan(&gameCode, &commissionStr, &stakeStr, &timeControlSec, &isFreeGame, &status, &tournamentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RematchResponse{}, ErrMatchNotFound
	}
	if err != nil {
		return RematchResponse{}, fmt.Errorf("query rematch source match: %w", err)
	}
	if status != statusFinished || tournamentID != nil || !isAllowedFreeGameCode(gameCode) {
		return RematchResponse{}, ErrRematchUnavailable
	}

	rows, err := m.pool.Query(ctx, `
		SELECT mp.user_id, u.is_bot, COALESCE(NULLIF(u.username, ''), NULLIF(u.display_name, ''), '')
		FROM match_players mp
		JOIN users u ON u.id = mp.user_id
		WHERE mp.match_id = $1
		ORDER BY mp.seat ASC
	`, sourceMatchID)
	if err != nil {
		return RematchResponse{}, fmt.Errorf("query rematch players: %w", err)
	}
	type playerMeta struct {
		id       int64
		isBot    bool
		username string
	}
	var players []playerMeta
	for rows.Next() {
		var p playerMeta
		if err := rows.Scan(&p.id, &p.isBot, &p.username); err != nil {
			rows.Close()
			return RematchResponse{}, fmt.Errorf("scan rematch player: %w", err)
		}
		players = append(players, p)
	}
	rows.Close()
	if len(players) != 2 {
		return RematchResponse{}, ErrRematchUnavailable
	}

	var (
		me  playerMeta
		opp playerMeta
	)
	switch requesterID {
	case players[0].id:
		me, opp = players[0], players[1]
	case players[1].id:
		me, opp = players[1], players[0]
	default:
		return RematchResponse{}, ErrForbidden
	}

	stake, err := decimal.NewFromString(stakeStr)
	if err != nil {
		return RematchResponse{}, fmt.Errorf("parse rematch stake: %w", err)
	}
	commissionPct, err := decimal.NewFromString(commissionStr)
	if err != nil {
		return RematchResponse{}, fmt.Errorf("parse rematch commission: %w", err)
	}
	if isFreeGame {
		stake = decimal.Zero
		commissionPct = decimal.Zero
	}

	if err := m.validateRematchEligibility(ctx, requesterID, stake, isFreeGame); err != nil {
		return RematchResponse{}, err
	}

	if opp.isBot {
		m.mu.Lock()
		gate := m.botRematchGate
		m.mu.Unlock()
		if gate != nil {
			allowed, gateErr := gate(ctx, requesterID, opp.id, stake, isFreeGame)
			if gateErr != nil || !allowed {
				return RematchResponse{}, ErrRematchUnavailable
			}
		}
		am, turnSnap, turnUserID, err := m.spawnRematchMatch(ctx, gameCode, commissionPct, stake, timeControlSec, isFreeGame, requesterID, opp.id, true)
		if err != nil {
			return RematchResponse{}, err
		}
		m.activateStartedMatch(am, turnUserID, turnSnap)
		return RematchResponse{
			Status:         "started",
			SourceMatchID:  sourceMatchID,
			MatchID:        am.id,
			GameCode:       gameCode,
			StakeAmount:    stake.StringFixed(moneyScale),
			IsFreeGame:     isFreeGame,
			TimeControlSec: am.timeControlSec,
			OpponentID:     opp.id,
		}, nil
	}

	m.mu.Lock()
	if m.rematchOffers == nil {
		m.rematchOffers = make(map[int64]*pendingRematchOffer)
	}
	existing := m.rematchOffers[sourceMatchID]
	if existing != nil && time.Now().After(existing.expiresAt) {
		if existing.timer != nil {
			existing.timer.Stop()
		}
		delete(m.rematchOffers, sourceMatchID)
		existing = nil
	}
	if existing != nil && existing.fromUserID == opp.id && existing.toUserID == requesterID {
		if existing.timer != nil {
			existing.timer.Stop()
		}
		delete(m.rematchOffers, sourceMatchID)
		m.mu.Unlock()

		am, turnSnap, turnUserID, err := m.spawnRematchMatch(ctx, gameCode, commissionPct, stake, timeControlSec, isFreeGame, opp.id, requesterID, false)
		if err != nil {
			return RematchResponse{}, err
		}
		m.activateStartedMatch(am, turnUserID, turnSnap)

		broadcaster, _ := m.getHooks()
		if broadcaster != nil {
			accepted := RematchOfferMessage{
				Type:           "rematch_accepted",
				MatchID:        sourceMatchID,
				NewMatchID:     am.id,
				GameCode:       gameCode,
				StakeAmount:    stake.StringFixed(moneyScale),
				IsFreeGame:     isFreeGame,
				TimeControlSec: am.timeControlSec,
			}
			broadcaster.SendToUser(opp.id, accepted)
			broadcaster.SendToUser(requesterID, accepted)
		}
		return RematchResponse{
			Status:         "started",
			SourceMatchID:  sourceMatchID,
			MatchID:        am.id,
			GameCode:       gameCode,
			StakeAmount:    stake.StringFixed(moneyScale),
			IsFreeGame:     isFreeGame,
			TimeControlSec: am.timeControlSec,
			OpponentID:     opp.id,
		}, nil
	}

	if existing != nil && existing.timer != nil {
		existing.timer.Stop()
	}
	expiresAt := time.Now().UTC().Add(rematchOfferTTL)
	offer := &pendingRematchOffer{
		sourceMatchID:  sourceMatchID,
		fromUserID:     requesterID,
		toUserID:       opp.id,
		gameCode:       gameCode,
		stake:          stake,
		isFreeGame:     isFreeGame,
		timeControlSec: timeControlSec,
		expiresAt:      expiresAt,
	}
	offer.timer = time.AfterFunc(rematchOfferTTL, func() {
		m.expireRematchOffer(sourceMatchID, offer)
	})
	m.rematchOffers[sourceMatchID] = offer
	m.mu.Unlock()

	broadcaster, _ := m.getHooks()
	if broadcaster != nil {
		broadcaster.SendToUser(opp.id, RematchOfferMessage{
			Type:           "rematch_offer",
			MatchID:        sourceMatchID,
			FromUserID:     requesterID,
			FromUsername:   me.username,
			GameCode:       gameCode,
			StakeAmount:    stake.StringFixed(moneyScale),
			IsFreeGame:     isFreeGame,
			TimeControlSec: timeControlSec,
			ExpiresAt:      expiresAt,
		})
	}

	_ = clientIP
	return RematchResponse{
		Status:         "offered",
		SourceMatchID:  sourceMatchID,
		GameCode:       gameCode,
		StakeAmount:    stake.StringFixed(moneyScale),
		IsFreeGame:     isFreeGame,
		TimeControlSec: timeControlSec,
		OpponentID:     opp.id,
		ExpiresAt:      &expiresAt,
	}, nil
}

func (m *MatchManager) expireRematchOffer(sourceMatchID int64, target *pendingRematchOffer) {
	m.mu.Lock()
	cur := m.rematchOffers[sourceMatchID]
	if cur != target {
		m.mu.Unlock()
		return
	}
	delete(m.rematchOffers, sourceMatchID)
	m.mu.Unlock()

	broadcaster, _ := m.getHooks()
	if broadcaster != nil {
		msg := RematchOfferMessage{
			Type:           "rematch_expired",
			MatchID:        sourceMatchID,
			FromUserID:     target.fromUserID,
			GameCode:       target.gameCode,
			StakeAmount:    target.stake.StringFixed(moneyScale),
			IsFreeGame:     target.isFreeGame,
			TimeControlSec: target.timeControlSec,
		}
		broadcaster.SendToUser(target.fromUserID, msg)
		broadcaster.SendToUser(target.toUserID, msg)
	}
}

func (m *MatchManager) validateRematchEligibility(ctx context.Context, userID int64, stake decimal.Decimal, isFreeGame bool) error {
	if isFreeGame {
		var (
			usedToday  int
			needsReset bool
			isBot      bool
		)
		if err := m.pool.QueryRow(ctx, `
			SELECT free_games_used_today, (free_games_reset_date < CURRENT_DATE), is_bot
			FROM users
			WHERE id = $1
		`, userID).Scan(&usedToday, &needsReset, &isBot); err != nil {
			return fmt.Errorf("check free rematch eligibility: %w", err)
		}
		if isBot {
			return nil
		}
		if needsReset {
			usedToday = 0
		}
		if usedToday >= db.GetFreeDailyGamesLimit(ctx, m.pool) {
			return ErrFreeGamesLimitReached
		}
		return nil
	}

	var balStr string
	if err := m.pool.QueryRow(ctx, `SELECT balance::text FROM wallets WHERE user_id = $1`, userID).Scan(&balStr); err != nil {
		return fmt.Errorf("check rematch wallet balance: %w", err)
	}
	bal, err := decimal.NewFromString(balStr)
	if err != nil {
		return fmt.Errorf("parse rematch wallet balance: %w", err)
	}
	if bal.LessThan(stake) {
		return wallet.ErrInsufficientBalance
	}
	return nil
}

func (m *MatchManager) spawnRematchMatch(
	ctx context.Context,
	gameCode string,
	commissionPct decimal.Decimal,
	stake decimal.Decimal,
	rawTimeControlSec int,
	isFreeGame bool,
	player1 int64,
	player2 int64,
	opponentIsBot bool,
) (*activeMatch, GameEngine, int64, error) {
	factory, ok := m.getFactory(gameCode)
	if !ok {
		return nil, nil, 0, ErrGameUnavailable
	}
	tcSec, err := normalizeTimeControl(gameCode, rawTimeControlSec)
	if err != nil {
		return nil, nil, 0, err
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("begin rematch tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var gameID int16
	if err := tx.QueryRow(ctx, `SELECT id FROM games WHERE code = $1 AND is_active = TRUE`, gameCode).Scan(&gameID); err != nil {
		return nil, nil, 0, ErrGameUnavailable
	}

	lockOrder := []int64{player1, player2}
	slices.Sort(lockOrder)
	var isTestMatch bool
	if isFreeGame {
		for _, uid := range lockOrder {
			if uid == player2 && opponentIsBot {
				continue
			}
			if err := resetAndCheckFreeGameSlotTx(ctx, tx, uid, true); err != nil {
				return nil, nil, 0, err
			}
		}
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = ANY($1) AND is_test = TRUE)`, lockOrder).Scan(&isTestMatch); err != nil {
		return nil, nil, 0, fmt.Errorf("check rematch test flag: %w", err)
	}

	playerIDs := []int64{player1, player2}
	game := factory()
	if err := game.Init(playerIDs); err != nil {
		return nil, nil, 0, fmt.Errorf("init rematch game: %w", err)
	}
	if tcSec > 0 {
		if cg, ok := game.(ClockedGame); ok {
			if err := cg.SetTimeControl(tcSec); err != nil {
				return nil, nil, 0, err
			}
		}
	}
	_, whiteMs, blackMs, _ := readClockState(game)
	stateJSON, err := game.Serialize()
	if err != nil {
		return nil, nil, 0, fmt.Errorf("serialize rematch game state: %w", err)
	}
	rngSeed, rngSeedHash, err := generateRNGCommitment(stateJSON)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("generate rematch rng commitment: %w", err)
	}

	var matchID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO matches (game_id, stake_amount, time_control_sec, white_time_ms, black_time_ms, status, is_private, is_free_game, is_test_match, rng_seed_hash, game_state)
		VALUES ($1, $2, $3, $4, $5, $6, FALSE, $7, $8, $9, $10)
		RETURNING id
	`, gameID, stake.StringFixed(moneyScale), tcSec, whiteMs, blackMs, statusActive, isFreeGame, isTestMatch, rngSeedHash, stateJSON).Scan(&matchID); err != nil {
		return nil, nil, 0, fmt.Errorf("insert rematch match: %w", err)
	}

	if !isFreeGame {
		for _, uid := range lockOrder {
			if uid == player2 && opponentIsBot {
				continue
			}
			if err := m.walletService.LockStakeTx(ctx, tx, uid, stake, matchID); err != nil {
				return nil, nil, 0, err
			}
		}
	}

	bet1 := stake.StringFixed(moneyScale)
	bet2 := stake.StringFixed(moneyScale)
	if opponentIsBot || isFreeGame {
		bet2 = "0.000000000"
	}
	if isFreeGame {
		bet1 = "0.000000000"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, bet_amount, seat)
		VALUES ($1, $2, $3, 0), ($1, $4, $5, 1)
	`, matchID, player1, bet1, player2, bet2); err != nil {
		return nil, nil, 0, fmt.Errorf("insert rematch players: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, nil, 0, fmt.Errorf("commit rematch tx: %w", err)
	}

	am := &activeMatch{
		id:               matchID,
		gameCode:         gameCode,
		timeControlSec:   tcSec,
		stake:            stake,
		commissionPct:    commissionPct,
		playerIDs:        playerIDs,
		isFreeGame:       isFreeGame,
		isTestMatch:      isTestMatch,
		game:             game,
		rngSeed:          rngSeed,
		rngSeedHash:      rngSeedHash,
		spectators:       make(map[int64]struct{}),
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}
	if opponentIsBot {
		am.botUserID = player2
		am.humanUserID = player1
		if !isFreeGame && !isTestMatch {
			m.mu.Lock()
			cb := m.onHumanJoinedHouseTable
			m.mu.Unlock()
			if cb != nil {
				cb(matchID, gameCode, player1, player2, stake)
			}
		}
	}

	turnUserID := game.CurrentTurn()
	turnSnap := newTurnSnapshot(game, turnUserID, stateJSON)
	return am, turnSnap, turnUserID, nil
}
