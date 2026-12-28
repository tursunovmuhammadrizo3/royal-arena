package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/db"
)

const (
	inviteCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	inviteCodeLength   = 8
	inviteCodeRetries  = 8
	rngNonceBytes      = 32
)

type QuickMatchResponse struct {
	Matched             bool      `json:"matched"`
	MatchID             int64     `json:"match_id"`
	GameCode            string    `json:"game_code"`
	StakeAmount         string    `json:"stake_amount"`
	PotAmount           string    `json:"pot_amount"`
	NetPayout           string    `json:"net_payout"`
	TimeControlSec      int       `json:"time_control_sec"`
	WhiteTimeMs         int64     `json:"white_time_ms"`
	BlackTimeMs         int64     `json:"black_time_ms"`
	TurnStartedAtUnixMs int64     `json:"turn_started_at_unix_ms"`
	Status              string    `json:"status"`
	IsFreeGame          bool      `json:"is_free_game,omitempty"`
	PlayerIDs           []int64   `json:"player_ids"`
	CurrentTurn         int64     `json:"current_turn"`
	RNGSeedHash         string    `json:"rng_seed_hash,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

type ActiveMatchSummary struct {
	ID                  int64     `json:"id"`
	GameCode            string    `json:"game_code"`
	GameName            string    `json:"game_name"`
	StakeAmount         string    `json:"stake_amount"`
	PotAmount           string    `json:"pot_amount"`
	NetPayout           string    `json:"net_payout"`
	TimeControlSec      int       `json:"time_control_sec"`
	WhiteTimeMs         int64     `json:"white_time_ms"`
	BlackTimeMs         int64     `json:"black_time_ms"`
	TurnStartedAtUnixMs int64     `json:"turn_started_at_unix_ms"`
	Status              string    `json:"status"`
	IsPrivate           bool      `json:"is_private"`
	IsFreeGame          bool      `json:"is_free_game,omitempty"`
	InviteCode          string    `json:"invite_code,omitempty"`
	RNGSeedHash         string    `json:"rng_seed_hash,omitempty"`
	PlayerIDs           []int64   `json:"player_ids"`
	CurrentTurn         int64     `json:"current_turn"`
	OpponentUsername    string    `json:"opponent_username"`
	OpponentDisplay     string    `json:"opponent_display_name"`
	CreatedAt           time.Time `json:"created_at"`
}

type MatchHistoryItem struct {
	ID               int64     `json:"id"`
	GameCode         string    `json:"game_code"`
	GameName         string    `json:"game_name"`
	StakeAmount      string    `json:"stake_amount"`
	PotAmount        string    `json:"pot_amount"`
	NetPayout        string    `json:"net_payout"`
	CommissionAmount string    `json:"commission_amount"`
	BetAmount        string    `json:"bet_amount"`
	PayoutAmount     string    `json:"payout_amount"`
	NetAmount        string    `json:"net_amount"`
	WinnerID         *int64    `json:"winner_id,omitempty"`
	IsDraw           bool      `json:"is_draw"`
	IsFreeGame       bool      `json:"is_free_game,omitempty"`
	Outcome          string    `json:"outcome"`
	OpponentID       *int64    `json:"opponent_id,omitempty"`
	OpponentUsername string    `json:"opponent_username"`
	RNGSeedHash      string    `json:"rng_seed_hash"`
	TournamentID     *int64    `json:"tournament_id,omitempty"`
	FinishedAt       time.Time `json:"finished_at"`
}

type turnSnapshot struct {
	code       string
	turnUserID int64
	state      any
	serialized json.RawMessage
}

func newTurnSnapshot(game GameEngine, turnUserID int64, serialized json.RawMessage) GameEngine {
	copied := make(json.RawMessage, len(serialized))
	copy(copied, serialized)
	return &turnSnapshot{
		code:       game.Code(),
		turnUserID: turnUserID,
		state:      game.StateForPlayer(turnUserID),
		serialized: copied,
	}
}

func (s *turnSnapshot) Code() string {
	return s.code
}

func (s *turnSnapshot) Init([]int64) error {
	return ErrForbidden
}

func (s *turnSnapshot) ApplyMove(int64, json.RawMessage) (Result, error) {
	return Result{}, ErrForbidden
}

func (s *turnSnapshot) CurrentTurn() int64 {
	return s.turnUserID
}

func (s *turnSnapshot) StateForPlayer(int64) any {
	return s.state
}

func (s *turnSnapshot) Serialize() (json.RawMessage, error) {
	out := make(json.RawMessage, len(s.serialized))
	copy(out, s.serialized)
	return out, nil
}

type gameBounds struct {
	id            int16
	code          string
	name          string
	commissionPct decimal.Decimal
}

type waitingCandidate struct {
	matchID   int64
	creatorID int64
	createdAt time.Time
}

func loadGameBoundsTx(ctx context.Context, tx pgx.Tx, rawGameCode string, stake decimal.Decimal) (gameBounds, error) {
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	if stake.LessThanOrEqual(decimal.Zero) || !stake.Equal(stake.Round(moneyScale)) {
		return gameBounds{}, ErrInvalidStake
	}
	systemMinStake := db.GetMinStakeTON(ctx, tx)
	if stake.LessThan(systemMinStake) {
		return gameBounds{}, ErrMinStake
	}

	var (
		gb       gameBounds
		commStr  string
		minStr   string
		maxStr   string
		isActive bool
	)
	err := tx.QueryRow(ctx, `
		SELECT id, name, commission_pct::text, min_stake::text, max_stake::text, is_active
		FROM games
		WHERE code = $1
	`, gameCode).Scan(&gb.id, &gb.name, &commStr, &minStr, &maxStr, &isActive)
	if errors.Is(err, pgx.ErrNoRows) || !isActive {
		return gameBounds{}, ErrGameUnavailable
	}
	if err != nil {
		return gameBounds{}, fmt.Errorf("query game: %w", err)
	}

	minStake, err := decimal.NewFromString(minStr)
	if err != nil {
		return gameBounds{}, fmt.Errorf("parse min stake: %w", err)
	}
	if minStake.LessThan(systemMinStake) {
		minStake = systemMinStake
	}
	maxStake, err := decimal.NewFromString(maxStr)
	if err != nil {
		return gameBounds{}, fmt.Errorf("parse max stake: %w", err)
	}
	if stake.LessThan(minStake) {
		return gameBounds{}, ErrMinStake
	}
	if stake.GreaterThan(maxStake) {
		return gameBounds{}, ErrInvalidStake
	}

	commissionPct, err := decimal.NewFromString(commStr)
	if err != nil {
		return gameBounds{}, fmt.Errorf("parse commission pct: %w", err)
	}
	gb.code = gameCode
	gb.commissionPct = commissionPct
	return gb, nil
}

func (m *MatchManager) createTableTx(ctx context.Context, tx pgx.Tx, creatorID int64, rawGameCode string, stake decimal.Decimal, rawTimeControlSec int, isPrivate bool) (TableSummary, error) {
	return m.createTableTxWithMode(ctx, tx, creatorID, rawGameCode, stake, rawTimeControlSec, isPrivate, false)
}

func (m *MatchManager) createTableTxWithMode(ctx context.Context, tx pgx.Tx, creatorID int64, rawGameCode string, stake decimal.Decimal, rawTimeControlSec int, isPrivate bool, isFreeGame bool) (TableSummary, error) {
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	if _, ok := m.getFactory(gameCode); !ok {
		return TableSummary{}, ErrGameUnavailable
	}
	timeControlSec, err := normalizeTimeControl(gameCode, rawTimeControlSec)
	if err != nil {
		return TableSummary{}, err
	}

	var gb gameBounds
	if isFreeGame {
		stake = decimal.Zero
		gb, err = loadFreeGameBoundsTx(ctx, tx, gameCode)
		if err != nil {
			return TableSummary{}, err
		}
		if err := resetAndCheckFreeGameSlotTx(ctx, tx, creatorID, true); err != nil {
			return TableSummary{}, err
		}
	} else {
		gb, err = loadGameBoundsTx(ctx, tx, gameCode, stake)
		if err != nil {
			return TableSummary{}, err
		}
	}
	initialMs := int64(timeControlSec) * 1000

	var creatorIsTest bool
	if err := tx.QueryRow(ctx, `SELECT is_test FROM users WHERE id = $1`, creatorID).Scan(&creatorIsTest); err != nil {
		return TableSummary{}, fmt.Errorf("query creator test flag: %w", err)
	}

	var (
		matchID    int64
		createdAt  time.Time
		inviteCode string
	)
	if isPrivate {
		inserted := false
		for range inviteCodeRetries {
			candidate, genErr := generateInviteCode()
			if genErr != nil {
				return TableSummary{}, fmt.Errorf("generate invite code: %w", genErr)
			}
			err = tx.QueryRow(ctx, `
				INSERT INTO matches (game_id, stake_amount, time_control_sec, white_time_ms, black_time_ms, status, is_private, is_free_game, invite_code, is_test_match, game_state)
				VALUES ($1, $2, $3, $4, $4, $5, TRUE, $6, $7, $8, '{}'::jsonb)
				RETURNING id, created_at
			`, gb.id, stake.StringFixed(moneyScale), timeControlSec, initialMs, statusWaiting, isFreeGame, candidate, creatorIsTest).Scan(&matchID, &createdAt)
			if err == nil {
				inviteCode = candidate
				inserted = true
				break
			}
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue
			}
			return TableSummary{}, fmt.Errorf("insert private match: %w", err)
		}
		if !inserted {
			return TableSummary{}, fmt.Errorf("failed to allocate unique invite code")
		}
	} else {
		if err := tx.QueryRow(ctx, `
			INSERT INTO matches (game_id, stake_amount, time_control_sec, white_time_ms, black_time_ms, status, is_private, is_free_game, is_test_match, game_state)
			VALUES ($1, $2, $3, $4, $4, $5, FALSE, $6, $7, '{}'::jsonb)
			RETURNING id, created_at
		`, gb.id, stake.StringFixed(moneyScale), timeControlSec, initialMs, statusWaiting, isFreeGame, creatorIsTest).Scan(&matchID, &createdAt); err != nil {
			return TableSummary{}, fmt.Errorf("insert match: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, bet_amount, seat)
		VALUES ($1, $2, $3, 0)
	`, matchID, creatorID, stake.StringFixed(moneyScale)); err != nil {
		return TableSummary{}, fmt.Errorf("insert match creator: %w", err)
	}

	if !isFreeGame {
		if err := m.walletService.LockStakeTx(ctx, tx, creatorID, stake, matchID); err != nil {
			return TableSummary{}, err
		}
	}

	var username string
	if err := tx.QueryRow(ctx, "SELECT COALESCE(username, '') FROM users WHERE id = $1", creatorID).Scan(&username); err != nil {
		return TableSummary{}, fmt.Errorf("query creator username: %w", err)
	}

	potAmount, netPayout := calculatePotAndNetPayout(stake, gb.commissionPct)
	return TableSummary{
		ID:              matchID,
		GameCode:        gb.code,
		GameName:        gb.name,
		CreatorID:       creatorID,
		CreatorUsername: username,
		StakeAmount:     stake.StringFixed(moneyScale),
		PotAmount:       potAmount,
		NetPayout:       netPayout,
		TimeControlSec:  timeControlSec,
		WhiteTimeMs:     initialMs,
		BlackTimeMs:     initialMs,
		Status:          statusWaiting,
		IsPrivate:       isPrivate,
		IsFreeGame:      isFreeGame,
		InviteCode:      inviteCode,
		CreatedAt:       createdAt,
	}, nil
}

func (m *MatchManager) joinLockedMatchTx(
	ctx context.Context,
	tx pgx.Tx,
	matchID int64,
	gameCode string,
	commissionPct decimal.Decimal,
	stake decimal.Decimal,
	timeControlSec int,
	creatorID int64,
	joinerID int64,
	clientIP string,
) (*activeMatch, GameEngine, int64, json.RawMessage, error) {
	return m.joinLockedMatchTxWithMode(ctx, tx, matchID, gameCode, commissionPct, stake, timeControlSec, false, creatorID, joinerID, clientIP)
}

func (m *MatchManager) joinLockedMatchTxWithMode(
	ctx context.Context,
	tx pgx.Tx,
	matchID int64,
	gameCode string,
	commissionPct decimal.Decimal,
	stake decimal.Decimal,
	timeControlSec int,
	isFreeGame bool,
	creatorID int64,
	joinerID int64,
	clientIP string,
) (*activeMatch, GameEngine, int64, json.RawMessage, error) {
	creatorIP := m.getWaitingIP(matchID)
	if err := checkJoinAllowed(m.cfg.AppEnv, creatorID, joinerID, creatorIP, clientIP); err != nil {
		return nil, nil, 0, nil, err
	}

	factory, ok := m.getFactory(gameCode)
	if !ok {
		return nil, nil, 0, nil, ErrGameUnavailable
	}

	playerIDs := []int64{creatorID, joinerID}
	game := factory()
	if err := game.Init(playerIDs); err != nil {
		return nil, nil, 0, nil, fmt.Errorf("init game %s: %w", gameCode, err)
	}

	tcSec, err := normalizeTimeControl(gameCode, timeControlSec)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	if tcSec > 0 {
		if cg, ok := game.(ClockedGame); ok {
			if err := cg.SetTimeControl(tcSec); err != nil {
				return nil, nil, 0, nil, err
			}
		}
	}
	_, whiteMs, blackMs, _ := readClockState(game)

	stateJSON, err := game.Serialize()
	if err != nil {
		return nil, nil, 0, nil, fmt.Errorf("serialize initial game state: %w", err)
	}

	rngSeed, rngSeedHash, err := generateRNGCommitment(stateJSON)
	if err != nil {
		return nil, nil, 0, nil, fmt.Errorf("generate rng commitment: %w", err)
	}

	var (
		creatorIsBot  bool
		creatorIsTest bool
		joinerIsBot   bool
		joinerIsTest  bool
	)
	if err := tx.QueryRow(ctx, `SELECT is_bot, is_test FROM users WHERE id = $1`, creatorID).Scan(&creatorIsBot, &creatorIsTest); err != nil {
		return nil, nil, 0, nil, fmt.Errorf("check creator flags: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT is_bot, is_test FROM users WHERE id = $1`, joinerID).Scan(&joinerIsBot, &joinerIsTest); err != nil {
		return nil, nil, 0, nil, fmt.Errorf("check joiner flags: %w", err)
	}
	if !isFreeGame && creatorIsBot && !joinerIsBot && !joinerIsTest {
		m.mu.Lock()
		gate := m.botJoinGate
		m.mu.Unlock()
		if gate != nil {
			allowed, gateErr := gate(ctx, joinerID, stake)
			if gateErr != nil || !allowed {
				return nil, nil, 0, nil, ErrTableTaken
			}
		}
	}
	isTestMatch := creatorIsTest || joinerIsTest

	if isFreeGame {
		stake = decimal.Zero
		commissionPct = decimal.Zero
		if !joinerIsBot {
			if err := resetAndCheckFreeGameSlotTx(ctx, tx, joinerID, true); err != nil {
				return nil, nil, 0, nil, err
			}
		}
	} else {
		if err := m.walletService.LockStakeTx(ctx, tx, joinerID, stake, matchID); err != nil {
			return nil, nil, 0, nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, bet_amount, seat)
		VALUES ($1, $2, $3, 1)
	`, matchID, joinerID, stake.StringFixed(moneyScale)); err != nil {
		return nil, nil, 0, nil, fmt.Errorf("insert match joiner: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $1, game_state = $2, rng_seed_hash = $3, time_control_sec = $4, white_time_ms = $5, black_time_ms = $6,
		    is_test_match = (is_test_match OR $8)
		WHERE id = $7
	`, statusActive, stateJSON, rngSeedHash, tcSec, whiteMs, blackMs, matchID, isTestMatch); err != nil {
		return nil, nil, 0, nil, fmt.Errorf("activate match: %w", err)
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
	if creatorIsBot {
		am.botUserID = creatorID
		am.humanUserID = joinerID
	}

	turnUserID := game.CurrentTurn()
	turnSnap := newTurnSnapshot(game, turnUserID, stateJSON)
	return am, turnSnap, turnUserID, stateJSON, nil
}

func (m *MatchManager) activateStartedMatch(am *activeMatch, turnUserID int64, turnSnap GameEngine) {
	now := time.Now().UTC()
	m.registerActiveMatch(am)

	am.mu.Lock()
	am.startedAt = now
	am.lastActivityAt = now
	am.nudgeSentAt = time.Time{}
	m.resetTurnTimerLocked(am)
	m.broadcastStateLocked(am)
	am.mu.Unlock()

	m.notifyLobbyChanged(am.gameCode, "match_started")
	m.notifyMatchTurn(am.id, am.gameCode, turnUserID, turnSnap)
}

func (m *MatchManager) CreatePrivateTable(ctx context.Context, creatorID int64, rawGameCode string, stake decimal.Decimal, timeControlSec int, clientIP string) (TableSummary, error) {
	return m.CreatePrivateTableWithMode(ctx, creatorID, rawGameCode, stake, timeControlSec, false, clientIP)
}

func (m *MatchManager) CreatePrivateTableWithMode(ctx context.Context, creatorID int64, rawGameCode string, stake decimal.Decimal, timeControlSec int, isFreeGame bool, clientIP string) (TableSummary, error) {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return TableSummary{}, fmt.Errorf("begin create private table tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	table, err := m.createTableTxWithMode(ctx, tx, creatorID, rawGameCode, stake, timeControlSec, true, isFreeGame)
	if err != nil {
		return TableSummary{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return TableSummary{}, fmt.Errorf("commit create private table tx: %w", err)
	}

	m.mu.Lock()
	m.waitingIPs[table.ID] = normalizeIP(clientIP)
	m.mu.Unlock()

	return table, nil
}

func (m *MatchManager) JoinByInviteCode(ctx context.Context, rawCode string, joinerID int64, clientIP string) (MatchInfo, error) {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" || len(code) > 24 {
		return MatchInfo{}, ErrInvalidInviteCode
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return MatchInfo{}, fmt.Errorf("begin join invite tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		matchID        int64
		gameCode       string
		commissionStr  string
		stakeStr       string
		timeControlSec int
		status         string
		isPrivate      bool
		isFreeGame     bool
		inviteCode     string
		createdAt      time.Time
	)
	err = tx.QueryRow(ctx, `
		SELECT m.id, g.code, g.commission_pct::text, m.stake_amount::text, m.time_control_sec,
		       m.status, m.is_private, m.is_free_game, COALESCE(m.invite_code, ''), m.created_at
		FROM matches m
		JOIN games g ON g.id = m.game_id
		WHERE m.invite_code = $1
		FOR UPDATE
	`, code).Scan(&matchID, &gameCode, &commissionStr, &stakeStr, &timeControlSec, &status, &isPrivate, &isFreeGame, &inviteCode, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MatchInfo{}, ErrMatchNotFound
	}
	if err != nil {
		return MatchInfo{}, fmt.Errorf("lock match by invite code: %w", err)
	}
	if status != statusWaiting {
		return MatchInfo{}, ErrMatchNotWaiting
	}

	var creatorID int64
	if err := tx.QueryRow(ctx, "SELECT user_id FROM match_players WHERE match_id = $1 ORDER BY seat ASC LIMIT 1", matchID).Scan(&creatorID); err != nil {
		return MatchInfo{}, fmt.Errorf("query match creator: %w", err)
	}

	stake, err := decimal.NewFromString(stakeStr)
	if err != nil {
		return MatchInfo{}, fmt.Errorf("parse match stake: %w", err)
	}
	commissionPct, err := decimal.NewFromString(commissionStr)
	if err != nil {
		return MatchInfo{}, fmt.Errorf("parse commission pct: %w", err)
	}
	if isFreeGame {
		stake = decimal.Zero
		commissionPct = decimal.Zero
	}

	am, turnSnap, turnUserID, _, err := m.joinLockedMatchTxWithMode(ctx, tx, matchID, gameCode, commissionPct, stake, timeControlSec, isFreeGame, creatorID, joinerID, clientIP)
	if err != nil {
		return MatchInfo{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return MatchInfo{}, fmt.Errorf("commit join invite tx: %w", err)
	}

	m.activateStartedMatch(am, turnUserID, turnSnap)

	tc, whiteMs, blackMs, turnStartMs := readClockState(am.game)
	potAmount, netPayout := calculatePotAndNetPayout(stake, commissionPct)

	return MatchInfo{
		ID:                  am.id,
		GameCode:            am.gameCode,
		StakeAmount:         stake.StringFixed(moneyScale),
		PotAmount:           potAmount,
		NetPayout:           netPayout,
		TimeControlSec:      tc,
		WhiteTimeMs:         whiteMs,
		BlackTimeMs:         blackMs,
		TurnStartedAtUnixMs: turnStartMs,
		Status:              statusActive,
		PlayerIDs:           am.playerIDs,
		CurrentTurn:         turnUserID,
		RNGSeedHash:         am.rngSeedHash,
		IsPrivate:           isPrivate,
		IsFreeGame:          isFreeGame,
		InviteCode:          inviteCode,
		CreatedAt:           createdAt,
	}, nil
}

func (m *MatchManager) QuickMatch(ctx context.Context, userID int64, rawGameCode string, stake decimal.Decimal, rawTimeControlSec int, clientIP string) (QuickMatchResponse, error) {
	return m.QuickMatchWithMode(ctx, userID, rawGameCode, stake, rawTimeControlSec, false, clientIP)
}

func (m *MatchManager) QuickMatchWithMode(ctx context.Context, userID int64, rawGameCode string, stake decimal.Decimal, rawTimeControlSec int, isFreeGame bool, clientIP string) (QuickMatchResponse, error) {
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	if _, ok := m.getFactory(gameCode); !ok {
		return QuickMatchResponse{}, ErrGameUnavailable
	}
	if isFreeGame {
		if !isAllowedFreeGameCode(gameCode) {
			return QuickMatchResponse{}, ErrFreeGameUnsupported
		}
		stake = decimal.Zero
	} else if stake.LessThanOrEqual(decimal.Zero) || !stake.Equal(stake.Round(moneyScale)) {
		return QuickMatchResponse{}, ErrInvalidStake
	}
	timeControlSec, err := normalizeTimeControl(gameCode, rawTimeControlSec)
	if err != nil {
		return QuickMatchResponse{}, err
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return QuickMatchResponse{}, fmt.Errorf("begin quick match tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	lockKey := fmt.Sprintf("quick_match:%s:%s:%d:%t", gameCode, stake.StringFixed(moneyScale), timeControlSec, isFreeGame)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", lockKey); err != nil {
		return QuickMatchResponse{}, fmt.Errorf("acquire quick match lock: %w", err)
	}

	var gb gameBounds
	if isFreeGame {
		gb, err = loadFreeGameBoundsTx(ctx, tx, gameCode)
	} else {
		gb, err = loadGameBoundsTx(ctx, tx, gameCode, stake)
	}
	if err != nil {
		return QuickMatchResponse{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT m.id, mp.user_id, m.created_at
		FROM matches m
		JOIN match_players mp ON mp.match_id = m.id
		JOIN users u ON u.id = mp.user_id
		WHERE m.game_id = $1
		  AND m.stake_amount = $2
		  AND m.time_control_sec = $3
		  AND m.status = $4
		  AND m.is_private = FALSE
		  AND m.is_free_game = $5
		  AND m.tournament_id IS NULL
		  AND u.is_bot = FALSE
		ORDER BY m.created_at ASC, m.id ASC
		FOR UPDATE OF m SKIP LOCKED
	`, gb.id, stake.StringFixed(moneyScale), timeControlSec, statusWaiting, isFreeGame)
	if err != nil {
		return QuickMatchResponse{}, fmt.Errorf("find quick match candidates: %w", err)
	}

	candidates := make([]waitingCandidate, 0)
	var existingOwn *waitingCandidate
	for rows.Next() {
		var c waitingCandidate
		if err := rows.Scan(&c.matchID, &c.creatorID, &c.createdAt); err != nil {
			rows.Close()
			return QuickMatchResponse{}, fmt.Errorf("scan quick match candidate: %w", err)
		}
		if c.creatorID == userID {
			if existingOwn == nil {
				copyCandidate := c
				existingOwn = &copyCandidate
			}
			continue
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return QuickMatchResponse{}, fmt.Errorf("iterate quick match candidates: %w", err)
	}
	rows.Close()

	potAmount, netPayout := calculatePotAndNetPayout(stake, gb.commissionPct)
	initialMs := int64(timeControlSec) * 1000

	for _, candidate := range candidates {
		creatorIP := m.getWaitingIP(candidate.matchID)
		if err := checkJoinAllowed(m.cfg.AppEnv, candidate.creatorID, userID, creatorIP, clientIP); err != nil {
			continue
		}
		am, turnSnap, turnUserID, _, err := m.joinLockedMatchTxWithMode(ctx, tx, candidate.matchID, gb.code, gb.commissionPct, stake, timeControlSec, isFreeGame, candidate.creatorID, userID, clientIP)
		if err != nil {
			return QuickMatchResponse{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return QuickMatchResponse{}, fmt.Errorf("commit quick match join tx: %w", err)
		}
		m.activateStartedMatch(am, turnUserID, turnSnap)
		tc, whiteMs, blackMs, turnStartMs := readClockState(am.game)
		return QuickMatchResponse{
			Matched:             true,
			MatchID:             am.id,
			GameCode:            am.gameCode,
			StakeAmount:         stake.StringFixed(moneyScale),
			PotAmount:           potAmount,
			NetPayout:           netPayout,
			TimeControlSec:      tc,
			WhiteTimeMs:         whiteMs,
			BlackTimeMs:         blackMs,
			TurnStartedAtUnixMs: turnStartMs,
			Status:              statusActive,
			IsFreeGame:          isFreeGame,
			PlayerIDs:           am.playerIDs,
			CurrentTurn:         turnUserID,
			RNGSeedHash:         am.rngSeedHash,
			CreatedAt:           candidate.createdAt,
		}, nil
	}

	if existingOwn != nil {
		if err := tx.Commit(ctx); err != nil {
			return QuickMatchResponse{}, fmt.Errorf("commit existing quick match tx: %w", err)
		}
		return QuickMatchResponse{
			Matched:        false,
			MatchID:        existingOwn.matchID,
			GameCode:       gb.code,
			StakeAmount:    stake.StringFixed(moneyScale),
			PotAmount:      potAmount,
			NetPayout:      netPayout,
			TimeControlSec: timeControlSec,
			WhiteTimeMs:    initialMs,
			BlackTimeMs:    initialMs,
			Status:         statusWaiting,
			IsFreeGame:     isFreeGame,
			PlayerIDs:      []int64{userID},
			CreatedAt:      existingOwn.createdAt,
		}, nil
	}

	table, err := m.createTableTxWithMode(ctx, tx, userID, gb.code, stake, timeControlSec, false, isFreeGame)
	if err != nil {
		return QuickMatchResponse{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return QuickMatchResponse{}, fmt.Errorf("commit quick match create tx: %w", err)
	}

	m.mu.Lock()
	m.waitingIPs[table.ID] = normalizeIP(clientIP)
	m.mu.Unlock()
	m.notifyTableCreated(table.ID, table.GameCode, userID, stake)

	return QuickMatchResponse{
		Matched:        false,
		MatchID:        table.ID,
		GameCode:       table.GameCode,
		StakeAmount:    table.StakeAmount,
		PotAmount:      table.PotAmount,
		NetPayout:      table.NetPayout,
		TimeControlSec: table.TimeControlSec,
		WhiteTimeMs:    table.WhiteTimeMs,
		BlackTimeMs:    table.BlackTimeMs,
		Status:         statusWaiting,
		IsFreeGame:     isFreeGame,
		PlayerIDs:      []int64{userID},
		CreatedAt:      table.CreatedAt,
	}, nil
}

func (m *MatchManager) ListActiveMatches(ctx context.Context, userID int64) ([]ActiveMatchSummary, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT m.id, g.code, g.name, g.commission_pct::text, m.stake_amount::text,
		       m.time_control_sec, m.white_time_ms, m.black_time_ms,
		       m.status, m.is_private, m.is_free_game, COALESCE(m.invite_code, ''), COALESCE(m.rng_seed_hash, ''),
		       ARRAY(SELECT mp2.user_id FROM match_players mp2 WHERE mp2.match_id = m.id ORDER BY mp2.seat ASC, mp2.user_id ASC),
		       COALESCE((SELECT COALESCE(u.username, '') FROM match_players mp3 JOIN users u ON u.id = mp3.user_id WHERE mp3.match_id = m.id AND mp3.user_id <> $1 LIMIT 1), ''),
		       COALESCE((SELECT COALESCE(u.display_name, '') FROM match_players mp3 JOIN users u ON u.id = mp3.user_id WHERE mp3.match_id = m.id AND mp3.user_id <> $1 LIMIT 1), ''),
		       m.created_at
		FROM matches m
		JOIN games g ON g.id = m.game_id
		JOIN match_players mp ON mp.match_id = m.id
		WHERE mp.user_id = $1 AND m.status IN ($2, $3)
		ORDER BY m.created_at DESC, m.id DESC
	`, userID, statusWaiting, statusActive)
	if err != nil {
		return nil, fmt.Errorf("list active matches: %w", err)
	}
	defer rows.Close()

	items := make([]ActiveMatchSummary, 0)
	for rows.Next() {
		var (
			item     ActiveMatchSummary
			commStr  string
			stakeStr string
		)
		if err := rows.Scan(
			&item.ID,
			&item.GameCode,
			&item.GameName,
			&commStr,
			&stakeStr,
			&item.TimeControlSec,
			&item.WhiteTimeMs,
			&item.BlackTimeMs,
			&item.Status,
			&item.IsPrivate,
			&item.IsFreeGame,
			&item.InviteCode,
			&item.RNGSeedHash,
			&item.PlayerIDs,
			&item.OpponentUsername,
			&item.OpponentDisplay,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan active match: %w", err)
		}
		stake, err := decimal.NewFromString(stakeStr)
		if err != nil {
			return nil, fmt.Errorf("parse active match stake: %w", err)
		}
		commPct, err := decimal.NewFromString(commStr)
		if err != nil {
			return nil, fmt.Errorf("parse active match commission: %w", err)
		}
		item.StakeAmount = stake.StringFixed(moneyScale)
		item.PotAmount, item.NetPayout = calculatePotAndNetPayout(stake, commPct)
		if !item.IsPrivate {
			item.InviteCode = ""
		}
		if am := m.getActiveMatch(item.ID); am != nil {
			am.mu.Lock()
			item.CurrentTurn = am.game.CurrentTurn()
			tc, whiteMs, blackMs, turnStartMs := readClockState(am.game)
			if tc > 0 {
				item.TimeControlSec = tc
				item.WhiteTimeMs = whiteMs
				item.BlackTimeMs = blackMs
				item.TurnStartedAtUnixMs = turnStartMs
			}
			am.mu.Unlock()
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active matches: %w", err)
	}
	return items, nil
}

func (m *MatchManager) ListMatchHistory(ctx context.Context, userID int64, limit int, offset int) ([]MatchHistoryItem, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT m.id, g.code, g.name, m.stake_amount::text, m.commission_amount::text,
		       mp.bet_amount::text, mp.payout_amount::text, m.winner_id, m.is_draw, m.is_free_game,
		       opp.user_id, COALESCE(u.username, ''), COALESCE(m.rng_seed_hash, ''),
		       m.tournament_id, m.finished_at
		FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		JOIN games g ON g.id = m.game_id
		LEFT JOIN match_players opp ON opp.match_id = m.id AND opp.user_id <> mp.user_id
		LEFT JOIN users u ON u.id = opp.user_id
		WHERE mp.user_id = $1 AND m.status = $2 AND m.finished_at IS NOT NULL
		ORDER BY m.finished_at DESC, m.id DESC
		LIMIT $3 OFFSET $4
	`, userID, statusFinished, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list match history: %w", err)
	}
	defer rows.Close()

	items := make([]MatchHistoryItem, 0)
	for rows.Next() {
		var (
			item     MatchHistoryItem
			stakeStr string
			commStr  string
			betStr   string
			payStr   string
		)
		if err := rows.Scan(
			&item.ID,
			&item.GameCode,
			&item.GameName,
			&stakeStr,
			&commStr,
			&betStr,
			&payStr,
			&item.WinnerID,
			&item.IsDraw,
			&item.IsFreeGame,
			&item.OpponentID,
			&item.OpponentUsername,
			&item.RNGSeedHash,
			&item.TournamentID,
			&item.FinishedAt,
		); err != nil {
			return nil, fmt.Errorf("scan match history: %w", err)
		}

		stake, err := decimal.NewFromString(stakeStr)
		if err != nil {
			return nil, fmt.Errorf("parse history stake: %w", err)
		}
		comm, err := decimal.NewFromString(commStr)
		if err != nil {
			return nil, fmt.Errorf("parse history commission: %w", err)
		}
		bet, err := decimal.NewFromString(betStr)
		if err != nil {
			return nil, fmt.Errorf("parse history bet: %w", err)
		}
		payout, err := decimal.NewFromString(payStr)
		if err != nil {
			return nil, fmt.Errorf("parse history payout: %w", err)
		}

		pot := stake.Mul(decimalTwo)
		item.StakeAmount = stake.StringFixed(moneyScale)
		item.PotAmount = pot.StringFixed(moneyScale)
		item.CommissionAmount = comm.StringFixed(moneyScale)
		item.BetAmount = bet.StringFixed(moneyScale)
		item.PayoutAmount = payout.StringFixed(moneyScale)
		item.NetPayout = pot.Sub(comm).StringFixed(moneyScale)
		item.NetAmount = payout.Sub(bet).StringFixed(moneyScale)

		switch {
		case item.IsDraw || item.WinnerID == nil:
			item.Outcome = "draw"
		case *item.WinnerID == userID:
			item.Outcome = "win"
		default:
			item.Outcome = "loss"
		}

		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate match history: %w", err)
	}
	return items, nil
}

func generateRNGCommitment(initialState json.RawMessage) (string, string, error) {
	nonce := make([]byte, rngNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", "", err
	}
	seed := hex.EncodeToString(nonce) + ":" + string(initialState)
	sum := sha256.Sum256([]byte(seed))
	return seed, hex.EncodeToString(sum[:]), nil
}

func generateInviteCode() (string, error) {
	alphabetLen := big.NewInt(int64(len(inviteCodeAlphabet)))
	out := make([]byte, inviteCodeLength)
	for i := range out {
		n, err := rand.Int(rand.Reader, alphabetLen)
		if err != nil {
			return "", err
		}
		out[i] = inviteCodeAlphabet[n.Int64()]
	}
	return string(out), nil
}
