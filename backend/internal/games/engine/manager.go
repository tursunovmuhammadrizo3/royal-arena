package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/wallet"
)

const (
	statusWaiting  = "waiting"
	statusActive   = "active"
	statusFinished = "finished"
	statusCanceled = "canceled"

	defaultTurnTimeout     = 30 * time.Second
	defaultDisconnectGrace = 45 * time.Second
	moneyScale       int32 = 9

	reasonCompleted         = "completed"
	reasonDraw              = "draw"
	reasonTurnTimeout       = "turn_timeout"
	reasonDisconnectForfeit = "disconnect_forfeit"
	reasonForfeit           = "forfeit"
)

var (
	ErrGameUnavailable = errors.New("game engine is not available")
	ErrInvalidStake    = errors.New("stake amount is outside allowed range")
	ErrMinStake        = errors.New("Minimal stavka 0.1 TON")
	ErrMatchNotFound   = errors.New("match not found")
	ErrMatchNotWaiting = errors.New("match is not waiting for players")
	ErrMatchNotActive  = errors.New("match is not active")
	ErrTableTaken      = errors.New("Bu stol allaqachon band qilingan")
	ErrSelfJoin              = errors.New("cannot join your own table")
	ErrSameIP                = errors.New("cannot join a table from the same ip address")
	ErrForbidden             = errors.New("forbidden")
	ErrInvalidInviteCode     = errors.New("invalid invite code")
	ErrBotSimulationDisabled = errors.New("bot simulation is disabled outside dev environment")

	decimalTwo = decimal.NewFromInt(2)
)

type Config struct {
	AppEnv           string
	TurnTimeout      time.Duration
	DisconnectGrace  time.Duration
	ClientIPResolver func(*http.Request) string
}

type TableSummary struct {
	ID                  int64     `json:"id"`
	GameCode            string    `json:"game_code"`
	GameName            string    `json:"game_name"`
	CreatorID           int64     `json:"creator_id"`
	CreatorUsername     string    `json:"creator_username"`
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
	CreatedAt           time.Time `json:"created_at"`
}

type MatchInfo struct {
	ID                  int64     `json:"id"`
	GameCode            string    `json:"game_code"`
	StakeAmount         string    `json:"stake_amount"`
	PotAmount           string    `json:"pot_amount"`
	NetPayout           string    `json:"net_payout"`
	TimeControlSec      int       `json:"time_control_sec"`
	WhiteTimeMs         int64     `json:"white_time_ms"`
	BlackTimeMs         int64     `json:"black_time_ms"`
	TurnStartedAtUnixMs int64     `json:"turn_started_at_unix_ms"`
	Status              string    `json:"status"`
	PlayerIDs           []int64   `json:"player_ids"`
	CurrentTurn         int64     `json:"current_turn"`
	RNGSeedHash         string    `json:"rng_seed_hash,omitempty"`
	IsPrivate           bool      `json:"is_private"`
	IsFreeGame          bool      `json:"is_free_game,omitempty"`
	InviteCode          string    `json:"invite_code,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

type StateMessage struct {
	Type         string     `json:"type"`
	MatchID      int64      `json:"match_id"`
	GameCode     string     `json:"game_code"`
	TurnUserID   int64      `json:"turn_user_id"`
	TurnDeadline *time.Time `json:"turn_deadline,omitempty"`
	RNGSeedHash  string     `json:"rng_seed_hash,omitempty"`
	State        any        `json:"state"`
}

type FinishedMessage struct {
	Type         string `json:"type"`
	MatchID      int64  `json:"match_id"`
	GameCode     string `json:"game_code"`
	Result       Result `json:"result"`
	Reason       string `json:"reason"`
	Payout       string `json:"payout"`
	IsFreeGame   bool   `json:"is_free_game,omitempty"`
	ShareCardURL string `json:"share_card_url,omitempty"`
	ShareBotLink string `json:"share_bot_link,omitempty"`
	RNGSeedHash  string `json:"rng_seed_hash,omitempty"`
	RNGSeed      string `json:"rng_seed,omitempty"`
	State        any    `json:"state"`
}

type HouseMatchSettler func(ctx context.Context, matchID int64, gameCode string, humanID int64, botID int64, stake decimal.Decimal, humanPayout decimal.Decimal) error

type OnHumanJoinedHouseTable func(matchID int64, gameCode string, humanID int64, botID int64, stake decimal.Decimal)

type BotJoinGate func(ctx context.Context, humanID int64, stake decimal.Decimal) (bool, error)

type MatchManager struct {
	pool                    *pgxpool.Pool
	walletService           *wallet.Service
	cfg                     Config
	logger                  *slog.Logger
	broadcaster             Broadcaster
	onMatchFinished         OnMatchFinished
	onMatchTurn             OnMatchTurn
	onTableCreated          OnTableCreated
	onHouseMatchTurn        OnMatchTurn
	onHouseTableCreate      OnTableCreated
	onHumanJoinedHouseTable OnHumanJoinedHouseTable
	houseMatchSettler       HouseMatchSettler
	botJoinGate             BotJoinGate
	botRematchGate          BotRematchGate
	shareCardCreator        ShareCardCreator
	telegramNotifier        TelegramNotifier
	onLobbyChanged          func(gameCode string, reason string)
	pokerLive               PokerLiveProvider

	mu             sync.Mutex
	factories      map[string]Factory
	matches        map[int64]*activeMatch
	waitingIPs     map[int64]string
	connectedUsers map[int64]int
	userMatches    map[int64]map[int64]struct{}
	rematchOffers  map[int64]*pendingRematchOffer
}

type ActiveMatchSnapshot struct {
	MatchID        int64
	GameCode       string
	TurnUserID     int64
	PlayerIDs      []int64
	IsBotOnly      bool
	BotUserID      int64
	HumanUserID    int64
	StartedAt      time.Time
	LastActivityAt time.Time
	NudgeSentAt    time.Time
}

type activeMatch struct {
	id             int64
	tournamentID   int64
	gameCode       string
	timeControlSec int
	stake          decimal.Decimal
	commissionPct  decimal.Decimal
	playerIDs      []int64
	isBotOnly      bool
	isFreeGame     bool
	isTestMatch    bool
	botUserID      int64
	humanUserID    int64
	game           GameEngine
	rngSeed        string
	rngSeedHash    string

	mu               sync.Mutex
	finished         bool
	startedAt        time.Time
	lastActivityAt   time.Time
	nudgeSentAt      time.Time
	spectators       map[int64]struct{}
	turnTimer        *time.Timer
	turnTimerGen     uint64
	turnDeadline     time.Time
	disconnectTimers map[int64]*time.Timer
	disconnectGen    map[int64]uint64
}

func NewMatchManager(pool *pgxpool.Pool, walletService *wallet.Service, cfg Config, logger *slog.Logger) *MatchManager {
	if cfg.TurnTimeout <= 0 {
		cfg.TurnTimeout = defaultTurnTimeout
	}
	if cfg.DisconnectGrace <= 0 {
		cfg.DisconnectGrace = defaultDisconnectGrace
	}
	return &MatchManager{
		pool:           pool,
		walletService:  walletService,
		cfg:            cfg,
		logger:         logger,
		factories:      make(map[string]Factory),
		matches:        make(map[int64]*activeMatch),
		waitingIPs:     make(map[int64]string),
		connectedUsers: make(map[int64]int),
		userMatches:    make(map[int64]map[int64]struct{}),
		rematchOffers:  make(map[int64]*pendingRematchOffer),
	}
}

func (m *MatchManager) RegisterGame(factory Factory) {
	if factory == nil {
		return
	}
	sample := factory()
	if sample == nil || sample.Code() == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.factories[sample.Code()] = factory
}

func (m *MatchManager) SetBroadcaster(b Broadcaster) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.broadcaster = b
}

func (m *MatchManager) SetOnMatchFinished(cb OnMatchFinished) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onMatchFinished = cb
}

func (m *MatchManager) SetOnMatchTurn(cb OnMatchTurn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onMatchTurn = cb
}

func (m *MatchManager) SetOnTableCreated(cb OnTableCreated) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onTableCreated = cb
}

func (m *MatchManager) SetOnHouseMatchTurn(cb OnMatchTurn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onHouseMatchTurn = cb
}

func (m *MatchManager) SetOnHouseTableCreated(cb OnTableCreated) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onHouseTableCreate = cb
}

func (m *MatchManager) SetOnHumanJoinedHouseTable(cb OnHumanJoinedHouseTable) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onHumanJoinedHouseTable = cb
}

func (m *MatchManager) SetHouseMatchSettler(cb HouseMatchSettler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.houseMatchSettler = cb
}

func (m *MatchManager) SetBotJoinGate(gate BotJoinGate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.botJoinGate = gate
}

func (m *MatchManager) ClearAllMatches() {
	m.mu.Lock()
	list := make([]*activeMatch, 0, len(m.matches))
	for _, am := range m.matches {
		list = append(list, am)
	}
	clear(m.matches)
	clear(m.waitingIPs)
	clear(m.userMatches)
	m.mu.Unlock()

	for _, am := range list {
		am.mu.Lock()
		am.finished = true
		m.stopTimersLocked(am)
		clear(am.spectators)
		am.mu.Unlock()
	}
	m.notifyLobbyChanged("", "system_reset")
}

func (m *MatchManager) SetOnLobbyChanged(cb func(gameCode string, reason string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onLobbyChanged = cb
}

func (m *MatchManager) notifyLobbyChanged(gameCode string, reason string) {
	m.mu.Lock()
	cb := m.onLobbyChanged
	m.mu.Unlock()
	if cb != nil {
		cb(gameCode, reason)
	}
}

func (m *MatchManager) SnapshotActiveMatches() []ActiveMatchSnapshot {
	m.mu.Lock()
	list := make([]*activeMatch, 0, len(m.matches))
	for _, am := range m.matches {
		list = append(list, am)
	}
	m.mu.Unlock()

	out := make([]ActiveMatchSnapshot, 0, len(list))
	for _, am := range list {
		am.mu.Lock()
		if !am.finished {
			out = append(out, ActiveMatchSnapshot{
				MatchID:        am.id,
				GameCode:       am.gameCode,
				TurnUserID:     am.game.CurrentTurn(),
				PlayerIDs:      slices.Clone(am.playerIDs),
				IsBotOnly:      am.isBotOnly,
				BotUserID:      am.botUserID,
				HumanUserID:    am.humanUserID,
				StartedAt:      am.startedAt,
				LastActivityAt: am.lastActivityAt,
				NudgeSentAt:    am.nudgeSentAt,
			})
		}
		am.mu.Unlock()
	}
	return out
}

func (m *MatchManager) GetMatchTurnSnapshot(matchID int64, userID int64) (GameEngine, string, bool) {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return nil, "", false
	}
	am.mu.Lock()
	defer am.mu.Unlock()
	if am.finished || am.game.CurrentTurn() != userID {
		return nil, "", false
	}
	stateJSON, err := am.game.Serialize()
	if err != nil {
		return nil, "", false
	}
	return newTurnSnapshot(am.game, userID, stateJSON), am.gameCode, true
}

func (m *MatchManager) MarkMatchNudged(matchID int64, at time.Time) {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return
	}
	am.mu.Lock()
	if !am.finished {
		am.nudgeSentAt = at
	}
	am.mu.Unlock()
}

func (m *MatchManager) TerminateStuckMatch(ctx context.Context, matchID int64, reason string) error {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return ErrMatchNotActive
	}
	am.mu.Lock()
	defer am.mu.Unlock()
	if am.finished {
		return nil
	}
	if !am.isBotOnly {
		return ErrForbidden
	}
	stateJSON, err := am.game.Serialize()
	if err != nil {
		stateJSON = json.RawMessage(`{}`)
	}
	res := Result{
		Finished:      true,
		IsDraw:        true,
		WagerEligible: false,
	}
	if reason == "" {
		reason = "watchdog_reset"
	}
	return m.finishMatchLocked(ctx, am, res, stateJSON, reason)
}

func (m *MatchManager) CreateHouseBotWaitingTable(ctx context.Context, botID int64, rawGameCode string, stake decimal.Decimal, rawTimeControlSec int) (int64, error) {
	if botID <= 0 {
		return 0, ErrForbidden
	}
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	if _, ok := m.getFactory(gameCode); !ok {
		return 0, ErrGameUnavailable
	}
	timeControlSec, err := normalizeTimeControl(gameCode, rawTimeControlSec)
	if err != nil {
		return 0, err
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin bot waiting table tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var isBot bool
	if err := tx.QueryRow(ctx, `SELECT is_bot FROM users WHERE id = $1`, botID).Scan(&isBot); err != nil || !isBot {
		return 0, ErrForbidden
	}

	gb, err := loadGameBoundsTx(ctx, tx, gameCode, stake)
	if err != nil {
		return 0, err
	}
	initialMs := int64(timeControlSec) * 1000

	var matchID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO matches (game_id, stake_amount, time_control_sec, white_time_ms, black_time_ms, status, is_private, is_bot_only, game_state)
		VALUES ($1, $2, $3, $4, $4, $5, FALSE, FALSE, '{}'::jsonb)
		RETURNING id
	`, gb.id, stake.StringFixed(moneyScale), timeControlSec, initialMs, statusWaiting).Scan(&matchID); err != nil {
		return 0, fmt.Errorf("insert bot waiting table: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, bet_amount, seat) VALUES ($1, $2, 0, 0)
	`, matchID, botID); err != nil {
		return 0, fmt.Errorf("insert bot waiting player: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit bot waiting table: %w", err)
	}
	m.notifyLobbyChanged(gameCode, "waiting_table_created")
	return matchID, nil
}

func (m *MatchManager) RecoverOrphanedBotMatches(ctx context.Context, staleWaitingAge time.Duration) (int, error) {
	if m.pool == nil {
		return 0, nil
	}
	if staleWaitingAge <= 0 {
		staleWaitingAge = 2 * time.Minute
	}

	rows, err := m.pool.Query(ctx, `
		SELECT id FROM matches
		WHERE is_bot_only = TRUE AND status IN ('waiting', 'playing', 'active')
	`)
	if err != nil {
		return 0, fmt.Errorf("query orphaned bot-only matches: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	cleaned := 0
	for _, id := range ids {
		if m.HasActiveMatch(id) {
			continue
		}
		tag, execErr := m.pool.Exec(ctx, `
			UPDATE matches
			SET status = 'canceled', finished_at = NOW()
			WHERE id = $1 AND is_bot_only = TRUE AND status IN ('waiting', 'playing', 'active')
		`, id)
		if execErr == nil {
			cleaned += int(tag.RowsAffected())
		}
	}

	cutoff := time.Now().UTC().Add(-staleWaitingAge)
	tag, err := m.pool.Exec(ctx, `
		UPDATE matches m
		SET status = 'canceled', finished_at = NOW()
		WHERE m.status = $1
		  AND m.is_private = FALSE
		  AND m.created_at < $2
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
	`, statusWaiting, cutoff)
	if err != nil {
		return cleaned, fmt.Errorf("cleanup stale bot waiting tables: %w", err)
	}
	cleaned += int(tag.RowsAffected())
	if cleaned > 0 {
		m.notifyLobbyChanged("", "orphans_recovered")
	}
	return cleaned, nil
}

func (m *MatchManager) CleanupStaleBotMatches(ctx context.Context, maxAge time.Duration) (int, error) {
	if m.pool == nil {
		return 0, nil
	}
	if maxAge <= 0 {
		maxAge = 10 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-maxAge)

	staleActiveRows, err := m.pool.Query(ctx, `
		SELECT id FROM matches
		WHERE status IN ('waiting', 'playing', 'active') AND is_bot_only = TRUE AND created_at < $1
	`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("query stale bot active matches: %w", err)
	}
	var staleActiveIDs []int64
	for staleActiveRows.Next() {
		var id int64
		if scanErr := staleActiveRows.Scan(&id); scanErr == nil {
			staleActiveIDs = append(staleActiveIDs, id)
		}
	}
	staleActiveRows.Close()

	cleaned := 0
	for _, id := range staleActiveIDs {
		if am := m.getActiveMatch(id); am != nil {
			if err := m.TerminateStuckMatch(ctx, id, "stale_cleanup"); err == nil {
				cleaned++
			}
			continue
		}
		tag, execErr := m.pool.Exec(ctx, `
			UPDATE matches
			SET status = 'canceled', finished_at = NOW()
			WHERE id = $1 AND status IN ('waiting', 'playing', 'active') AND is_bot_only = TRUE
		`, id)
		if execErr == nil {
			cleaned += int(tag.RowsAffected())
		}
	}

	tag, err := m.pool.Exec(ctx, `
		UPDATE matches m
		SET status = 'canceled', finished_at = NOW()
		WHERE m.status = $1
		  AND m.is_private = FALSE
		  AND m.created_at < $2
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
	`, statusWaiting, cutoff)
	if err != nil {
		return cleaned, fmt.Errorf("cleanup stale bot waiting tables: %w", err)
	}
	cleaned += int(tag.RowsAffected())
	if cleaned > 0 {
		m.notifyLobbyChanged("", "stale_cleanup")
	}
	return cleaned, nil
}

func (m *MatchManager) CreateHouseBotOnlyMatch(ctx context.Context, bot1ID int64, bot2ID int64, rawGameCode string, stake decimal.Decimal, timeControlSec int) (int64, error) {
	if bot1ID <= 0 || bot2ID <= 0 || bot1ID == bot2ID {
		return 0, ErrForbidden
	}
	if stake.LessThan(db.HardMinStakeTON) {
		return 0, ErrMinStake
	}
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	factory, ok := m.getFactory(gameCode)
	if !ok {
		return 0, ErrGameUnavailable
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin bot-only match tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var gameID int16
	if err := tx.QueryRow(ctx, `SELECT id FROM games WHERE code = $1 AND is_active = TRUE`, gameCode).Scan(&gameID); err != nil {
		return 0, ErrGameUnavailable
	}

	game := factory()
	if err := game.Init([]int64{bot1ID, bot2ID}); err != nil {
		return 0, err
	}
	if timeControlSec > 0 {
		if cg, ok := game.(ClockedGame); ok {
			if err := cg.SetTimeControl(timeControlSec); err != nil {
				return 0, err
			}
		}
	}
	stateJSON, err := game.Serialize()
	if err != nil {
		return 0, err
	}
	seed, seedHash, err := generateRNGCommitment(stateJSON)
	if err != nil {
		return 0, err
	}
	tc, whiteMs, blackMs, _ := readClockState(game)

	var matchID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO matches (game_id, stake_amount, time_control_sec, white_time_ms, black_time_ms, status, is_private, is_bot_only, rng_seed_hash, game_state)
		VALUES ($1, $2, $3, $4, $5, $6, FALSE, TRUE, $7, $8)
		RETURNING id
	`, gameID, stake.StringFixed(moneyScale), tc, whiteMs, blackMs, statusActive, seedHash, stateJSON).Scan(&matchID); err != nil {
		return 0, fmt.Errorf("insert bot-only match: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, bet_amount, seat) VALUES ($1, $2, 0, 0), ($1, $3, 0, 1)
	`, matchID, bot1ID, bot2ID); err != nil {
		return 0, fmt.Errorf("insert bot-only players: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit bot-only match: %w", err)
	}

	am := &activeMatch{
		id:               matchID,
		gameCode:         gameCode,
		timeControlSec:   tc,
		stake:            stake,
		commissionPct:    decimal.Zero,
		playerIDs:        []int64{bot1ID, bot2ID},
		isBotOnly:        true,
		game:             game,
		rngSeed:          seed,
		rngSeedHash:      seedHash,
		spectators:       make(map[int64]struct{}),
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}

	turnUserID := game.CurrentTurn()
	turnSnap := newTurnSnapshot(game, turnUserID, stateJSON)
	m.activateStartedMatch(am, turnUserID, turnSnap)
	return matchID, nil
}

func (m *MatchManager) JoinHouseBotTable(ctx context.Context, matchID int64, botUserID int64) error {
	if botUserID <= 0 {
		return ErrForbidden
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin house bot join tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var isBot bool
	if err := tx.QueryRow(ctx, `SELECT is_bot FROM users WHERE id = $1`, botUserID).Scan(&isBot); err != nil || !isBot {
		return ErrForbidden
	}

	var (
		gameCode       string
		commissionStr  string
		stakeStr       string
		timeControlSec int
		isFreeGame     bool
		status         string
	)
	err = tx.QueryRow(ctx, `
		SELECT g.code, g.commission_pct::text, m.stake_amount::text, m.time_control_sec, m.is_free_game, m.status
		FROM matches m
		JOIN games g ON g.id = m.game_id
		WHERE m.id = $1
		FOR UPDATE
	`, matchID).Scan(&gameCode, &commissionStr, &stakeStr, &timeControlSec, &isFreeGame, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMatchNotFound
	}
	if err != nil {
		return fmt.Errorf("lock match for bot join: %w", err)
	}
	if status != statusWaiting {
		return ErrMatchNotWaiting
	}

	var (
		creatorID     int64
		creatorIsTest bool
	)
	if err := tx.QueryRow(ctx, `
		SELECT mp.user_id, u.is_test
		FROM match_players mp
		JOIN users u ON u.id = mp.user_id
		WHERE mp.match_id = $1
		ORDER BY mp.seat ASC
		LIMIT 1
	`, matchID).Scan(&creatorID, &creatorIsTest); err != nil {
		return fmt.Errorf("query match creator: %w", err)
	}
	if creatorID == botUserID {
		return ErrSelfJoin
	}

	stake, err := decimal.NewFromString(stakeStr)
	if err != nil {
		return err
	}
	commissionPct, err := decimal.NewFromString(commissionStr)
	if err != nil {
		return err
	}
	if isFreeGame {
		stake = decimal.Zero
		commissionPct = decimal.Zero
	}

	factory, ok := m.getFactory(gameCode)
	if !ok {
		return ErrGameUnavailable
	}

	playerIDs := []int64{creatorID, botUserID}
	game := factory()
	if err := game.Init(playerIDs); err != nil {
		return err
	}
	if timeControlSec > 0 {
		if cg, ok := game.(ClockedGame); ok {
			if err := cg.SetTimeControl(timeControlSec); err != nil {
				return err
			}
		}
	}
	stateJSON, err := game.Serialize()
	if err != nil {
		return err
	}
	seed, seedHash, err := generateRNGCommitment(stateJSON)
	if err != nil {
		return err
	}
	tc, whiteMs, blackMs, _ := readClockState(game)

	if _, err := tx.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, bet_amount, seat) VALUES ($1, $2, 0, 1)
	`, matchID, botUserID); err != nil {
		return fmt.Errorf("insert bot player: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $1, time_control_sec = $2, white_time_ms = $3, black_time_ms = $4,
		    rng_seed_hash = $5, game_state = $6, is_test_match = (is_test_match OR $8)
		WHERE id = $7
	`, statusActive, tc, whiteMs, blackMs, seedHash, stateJSON, matchID, creatorIsTest); err != nil {
		return fmt.Errorf("activate bot match: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit house bot join: %w", err)
	}

	am := &activeMatch{
		id:               matchID,
		gameCode:         gameCode,
		timeControlSec:   tc,
		stake:            stake,
		commissionPct:    commissionPct,
		playerIDs:        playerIDs,
		isFreeGame:       isFreeGame,
		isTestMatch:      creatorIsTest,
		botUserID:        botUserID,
		humanUserID:      creatorID,
		game:             game,
		rngSeed:          seed,
		rngSeedHash:      seedHash,
		spectators:       make(map[int64]struct{}),
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}

	turnUserID := game.CurrentTurn()
	turnSnap := newTurnSnapshot(game, turnUserID, stateJSON)
	m.activateStartedMatch(am, turnUserID, turnSnap)
	return nil
}

func (m *MatchManager) SubmitHouseBotMove(ctx context.Context, matchID int64, botUserID int64, rawPayload json.RawMessage) error {
	if m.pool != nil {
		var isBot bool
		err := m.pool.QueryRow(ctx, "SELECT is_bot FROM users WHERE id = $1", botUserID).Scan(&isBot)
		if errors.Is(err, pgx.ErrNoRows) || !isBot {
			return ErrForbidden
		}
		if err != nil {
			return fmt.Errorf("verify house bot user: %w", err)
		}
	}
	return m.SubmitMove(ctx, matchID, botUserID, rawPayload)
}

func (m *MatchManager) CreateTable(ctx context.Context, creatorID int64, rawGameCode string, stake decimal.Decimal, timeControlSec int, clientIP string) (TableSummary, error) {
	return m.CreateTableWithMode(ctx, creatorID, rawGameCode, stake, timeControlSec, false, clientIP)
}

func (m *MatchManager) CreateTableWithMode(ctx context.Context, creatorID int64, rawGameCode string, stake decimal.Decimal, timeControlSec int, isFreeGame bool, clientIP string) (TableSummary, error) {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return TableSummary{}, fmt.Errorf("begin create table tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	table, err := m.createTableTxWithMode(ctx, tx, creatorID, rawGameCode, stake, timeControlSec, false, isFreeGame)
	if err != nil {
		return TableSummary{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return TableSummary{}, fmt.Errorf("commit create table tx: %w", err)
	}

	m.mu.Lock()
	m.waitingIPs[table.ID] = normalizeIP(clientIP)
	m.mu.Unlock()

	if isFreeGame {
		stake = decimal.Zero
	}
	m.notifyTableCreated(table.ID, table.GameCode, creatorID, stake)
	m.notifyLobbyChanged(table.GameCode, "table_created")
	return table, nil
}

func (m *MatchManager) ListOpenTables(ctx context.Context, rawGameCode string) ([]TableSummary, error) {
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	rows, err := m.pool.Query(ctx, `
		SELECT m.id, g.code, g.name, g.commission_pct::text, mp.user_id, COALESCE(u.username, ''),
		       m.stake_amount::text, m.time_control_sec, m.white_time_ms, m.black_time_ms,
		       m.status, m.is_private, m.is_free_game, m.created_at
		FROM matches m
		JOIN games g ON g.id = m.game_id
		JOIN match_players mp ON mp.match_id = m.id
		JOIN users u ON u.id = mp.user_id
		WHERE m.status = $1
		  AND m.is_private = FALSE
		  AND m.tournament_id IS NULL
		  AND ($2 = '' OR g.code = $2)
		ORDER BY m.created_at DESC, m.id DESC
	`, statusWaiting, gameCode)
	if err != nil {
		return nil, fmt.Errorf("list open tables: %w", err)
	}
	defer rows.Close()

	tables := make([]TableSummary, 0)
	for rows.Next() {
		var (
			table    TableSummary
			commStr  string
			stakeStr string
		)
		if err := rows.Scan(
			&table.ID,
			&table.GameCode,
			&table.GameName,
			&commStr,
			&table.CreatorID,
			&table.CreatorUsername,
			&stakeStr,
			&table.TimeControlSec,
			&table.WhiteTimeMs,
			&table.BlackTimeMs,
			&table.Status,
			&table.IsPrivate,
			&table.IsFreeGame,
			&table.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan open table: %w", err)
		}
		stake, err := decimal.NewFromString(stakeStr)
		if err != nil {
			return nil, fmt.Errorf("parse table stake: %w", err)
		}
		commPct, err := decimal.NewFromString(commStr)
		if err != nil {
			return nil, fmt.Errorf("parse table commission: %w", err)
		}
		if table.IsFreeGame {
			commPct = decimal.Zero
		}
		table.StakeAmount = stake.StringFixed(moneyScale)
		table.PotAmount, table.NetPayout = calculatePotAndNetPayout(stake, commPct)
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate open tables: %w", err)
	}

	return tables, nil
}

func (m *MatchManager) JoinTable(ctx context.Context, matchID int64, joinerID int64, clientIP string) (MatchInfo, error) {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return MatchInfo{}, fmt.Errorf("begin join table tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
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
		SELECT g.code, g.commission_pct::text, m.stake_amount::text, m.time_control_sec,
		       m.status, m.is_private, m.is_free_game, COALESCE(m.invite_code, ''), m.created_at
		FROM matches m
		JOIN games g ON g.id = m.game_id
		WHERE m.id = $1
		FOR UPDATE
	`, matchID).Scan(&gameCode, &commissionStr, &stakeStr, &timeControlSec, &status, &isPrivate, &isFreeGame, &inviteCode, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MatchInfo{}, ErrMatchNotFound
	}
	if err != nil {
		return MatchInfo{}, fmt.Errorf("lock match for join: %w", err)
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
		return MatchInfo{}, fmt.Errorf("commit join table tx: %w", err)
	}

	if am.botUserID > 0 && am.humanUserID > 0 && !am.isTestMatch && !am.isFreeGame {
		m.mu.Lock()
		cb := m.onHumanJoinedHouseTable
		m.mu.Unlock()
		if cb != nil {
			cb(matchID, gameCode, am.humanUserID, am.botUserID, stake)
		}
	}

	m.activateStartedMatch(am, turnUserID, turnSnap)

	tc, whiteMs, blackMs, turnStartMs := readClockState(am.game)
	potAmount, netPayout := calculatePotAndNetPayout(stake, commissionPct)

	return MatchInfo{
		ID:                  matchID,
		GameCode:            gameCode,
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

func (m *MatchManager) StartTournamentMatch(ctx context.Context, tournamentID int64, rawGameCode string, player1 int64, player2 int64) (MatchInfo, error) {
	gameCode := strings.ToLower(strings.TrimSpace(rawGameCode))
	factory, ok := m.getFactory(gameCode)
	if !ok {
		return MatchInfo{}, ErrGameUnavailable
	}

	playerIDs := []int64{player1, player2}
	game := factory()
	if err := game.Init(playerIDs); err != nil {
		return MatchInfo{}, fmt.Errorf("init tournament game %s: %w", gameCode, err)
	}
	tcSec, err := normalizeTimeControl(gameCode, 0)
	if err != nil {
		return MatchInfo{}, err
	}
	if tcSec > 0 {
		if cg, ok := game.(ClockedGame); ok {
			if err := cg.SetTimeControl(tcSec); err != nil {
				return MatchInfo{}, err
			}
		}
	}
	_, whiteMs, blackMs, turnStartMs := readClockState(game)

	stateJSON, err := game.Serialize()
	if err != nil {
		return MatchInfo{}, fmt.Errorf("serialize tournament match state: %w", err)
	}

	rngSeed, rngSeedHash, err := generateRNGCommitment(stateJSON)
	if err != nil {
		return MatchInfo{}, fmt.Errorf("generate tournament rng commitment: %w", err)
	}

	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return MatchInfo{}, fmt.Errorf("begin tournament match tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var gameID int16
	if err := tx.QueryRow(ctx, "SELECT id FROM games WHERE code = $1 AND is_active = TRUE", gameCode).Scan(&gameID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MatchInfo{}, ErrGameUnavailable
		}
		return MatchInfo{}, fmt.Errorf("query tournament game: %w", err)
	}

	var isTestMatch bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = ANY($1) AND is_test = TRUE)`, playerIDs).Scan(&isTestMatch); err != nil {
		return MatchInfo{}, fmt.Errorf("check tournament players test flag: %w", err)
	}

	var (
		matchID   int64
		createdAt time.Time
	)
	if err := tx.QueryRow(ctx, `
		INSERT INTO matches (game_id, tournament_id, stake_amount, time_control_sec, white_time_ms, black_time_ms, status, is_test_match, game_state, rng_seed_hash)
		VALUES ($1, $2, 0, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at
	`, gameID, tournamentID, tcSec, whiteMs, blackMs, statusActive, isTestMatch, stateJSON, rngSeedHash).Scan(&matchID, &createdAt); err != nil {
		return MatchInfo{}, fmt.Errorf("insert tournament match: %w", err)
	}

	for seat, uid := range playerIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO match_players (match_id, user_id, bet_amount, seat)
			VALUES ($1, $2, 0, $3)
		`, matchID, uid, seat); err != nil {
			return MatchInfo{}, fmt.Errorf("insert tournament match player: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return MatchInfo{}, fmt.Errorf("commit tournament match tx: %w", err)
	}

	am := &activeMatch{
		id:               matchID,
		tournamentID:     tournamentID,
		gameCode:         gameCode,
		timeControlSec:   tcSec,
		stake:            decimal.Zero,
		commissionPct:    decimal.Zero,
		playerIDs:        playerIDs,
		isTestMatch:      isTestMatch,
		game:             game,
		rngSeed:          rngSeed,
		rngSeedHash:      rngSeedHash,
		spectators:       make(map[int64]struct{}),
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}

	turnUserID := game.CurrentTurn()
	turnSnap := newTurnSnapshot(game, turnUserID, stateJSON)
	m.activateStartedMatch(am, turnUserID, turnSnap)

	return MatchInfo{
		ID:                  matchID,
		GameCode:            gameCode,
		StakeAmount:         "0.000000000",
		PotAmount:           "0.000000000",
		NetPayout:           "0.000000000",
		TimeControlSec:      tcSec,
		WhiteTimeMs:         whiteMs,
		BlackTimeMs:         blackMs,
		TurnStartedAtUnixMs: turnStartMs,
		Status:              statusActive,
		PlayerIDs:           playerIDs,
		CurrentTurn:         turnUserID,
		RNGSeedHash:         rngSeedHash,
		CreatedAt:           createdAt,
	}, nil
}

func (m *MatchManager) CancelTable(ctx context.Context, matchID int64, userID int64) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin cancel table tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		stakeStr   string
		status     string
		isFreeGame bool
	)
	err = tx.QueryRow(ctx, `
		SELECT stake_amount::text, status, is_free_game
		FROM matches
		WHERE id = $1
		FOR UPDATE
	`, matchID).Scan(&stakeStr, &status, &isFreeGame)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMatchNotFound
	}
	if err != nil {
		return fmt.Errorf("lock match for cancel: %w", err)
	}
	if status != statusWaiting {
		return ErrMatchNotWaiting
	}

	var isCreator bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM match_players WHERE match_id = $1 AND user_id = $2)
	`, matchID, userID).Scan(&isCreator); err != nil {
		return fmt.Errorf("verify table creator: %w", err)
	}
	if !isCreator {
		return ErrForbidden
	}

	stake, err := decimal.NewFromString(stakeStr)
	if err != nil {
		return fmt.Errorf("parse match stake: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $1, finished_at = NOW()
		WHERE id = $2
	`, statusCanceled, matchID); err != nil {
		return fmt.Errorf("cancel match: %w", err)
	}

	if isFreeGame {
		if err := refundFreeGameSlotTx(ctx, tx, userID); err != nil {
			return err
		}
	} else {
		if err := m.walletService.RefundStakeTx(ctx, tx, userID, stake, matchID); err != nil {
			return err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit cancel table tx: %w", err)
	}

	m.mu.Lock()
	delete(m.waitingIPs, matchID)
	m.mu.Unlock()
	m.notifyLobbyChanged("", "table_canceled")

	return nil
}

func (m *MatchManager) SubmitMove(ctx context.Context, matchID int64, playerID int64, rawPayload json.RawMessage) error {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return ErrMatchNotActive
	}

	am.mu.Lock()
	if am.finished {
		am.mu.Unlock()
		return ErrMatchNotActive
	}
	if !containsPlayer(am.playerIDs, playerID) {
		am.mu.Unlock()
		return ErrForbidden
	}

	res, err := am.game.ApplyMove(playerID, rawPayload)
	if err != nil {
		am.mu.Unlock()
		return err
	}
	am.lastActivityAt = time.Now().UTC()
	am.nudgeSentAt = time.Time{}

	stateJSON, err := am.game.Serialize()
	if err != nil {
		am.mu.Unlock()
		return fmt.Errorf("serialize game state: %w", err)
	}

	if res.Finished {
		reason := reasonCompleted
		if res.IsDraw {
			reason = reasonDraw
		} else if tc, wm, bm, _ := readClockState(am.game); tc > 0 && (wm == 0 || bm == 0) {
			reason = reasonTurnTimeout
		}
		err = m.finishMatchLocked(ctx, am, res, stateJSON, reason)
		am.mu.Unlock()
		return err
	}

	_, whiteMs, blackMs, _ := readClockState(am.game)
	if m.pool != nil {
		if _, err := m.pool.Exec(ctx, "UPDATE matches SET game_state = $1, white_time_ms = $2, black_time_ms = $3 WHERE id = $4", stateJSON, whiteMs, blackMs, am.id); err != nil {
			m.logger.Error("persist_match_state_failed", "match_id", am.id, "error", err)
		}
	}

	m.resetTurnTimerLocked(am)
	m.broadcastStateLocked(am)
	nextTurn := am.game.CurrentTurn()
	turnSnap := newTurnSnapshot(am.game, nextTurn, stateJSON)
	gameCode := am.gameCode
	am.mu.Unlock()

	m.notifyMatchTurn(am.id, gameCode, nextTurn, turnSnap)
	return nil
}

func (m *MatchManager) SubmitBotMove(ctx context.Context, matchID int64, botUserID int64, rawPayload json.RawMessage) error {
	if m.cfg.AppEnv != config.EnvDev {
		return ErrBotSimulationDisabled
	}
	if m.pool != nil {
		var isBot bool
		err := m.pool.QueryRow(ctx, "SELECT is_bot FROM users WHERE id = $1", botUserID).Scan(&isBot)
		if errors.Is(err, pgx.ErrNoRows) || !isBot {
			return ErrForbidden
		}
		if err != nil {
			return fmt.Errorf("verify bot user: %w", err)
		}
	}
	return m.SubmitMove(ctx, matchID, botUserID, rawPayload)
}

func (m *MatchManager) ForfeitMatch(ctx context.Context, matchID int64, playerID int64) error {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return ErrMatchNotActive
	}

	am.mu.Lock()
	defer am.mu.Unlock()

	if am.finished {
		return ErrMatchNotActive
	}
	if !containsPlayer(am.playerIDs, playerID) {
		return ErrForbidden
	}

	winnerID := opponentOf(am.playerIDs, playerID)
	if winnerID == 0 {
		return ErrMatchNotActive
	}

	stateJSON, err := am.game.Serialize()
	if err != nil {
		stateJSON = json.RawMessage(`{}`)
	}

	res := Result{
		Finished:      true,
		WinnerID:      winnerID,
		IsDraw:        false,
		WagerEligible: false,
	}
	return m.finishMatchLocked(ctx, am, res, stateJSON, reasonForfeit)
}

func (m *MatchManager) JoinMatch(matchID int64, userID int64) error {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return ErrMatchNotFound
	}
	am.mu.Lock()
	defer am.mu.Unlock()
	if !slices.Contains(am.playerIDs, userID) {
		return ErrForbidden
	}
	if am.finished {
		return ErrMatchNotActive
	}
	m.cancelDisconnectTimerLocked(am, userID)
	m.sendStateToUserLocked(am, userID)
	return nil
}

func (m *MatchManager) HandleConnect(userID int64) {
	m.mu.Lock()
	m.connectedUsers[userID]++
	activeMatches := m.listUserMatchesLocked(userID)
	m.mu.Unlock()

	for _, am := range activeMatches {
		am.mu.Lock()
		if !am.finished {
			m.cancelDisconnectTimerLocked(am, userID)
			m.sendStateToUserLocked(am, userID)
		}
		am.mu.Unlock()
	}
}

func (m *MatchManager) HandleDisconnect(userID int64) {
	m.mu.Lock()
	count := m.connectedUsers[userID]
	if count <= 1 {
		delete(m.connectedUsers, userID)
	} else {
		m.connectedUsers[userID] = count - 1
		m.mu.Unlock()
		return
	}
	activeMatches := m.listUserMatchesLocked(userID)
	m.mu.Unlock()

	for _, am := range activeMatches {
		am.mu.Lock()
		if !am.finished {
			m.startDisconnectTimerLocked(am, userID)
		}
		am.mu.Unlock()
	}
}

func (m *MatchManager) Stop() {
	m.mu.Lock()
	list := make([]*activeMatch, 0, len(m.matches))
	for _, am := range m.matches {
		list = append(list, am)
	}
	for id, offer := range m.rematchOffers {
		if offer.timer != nil {
			offer.timer.Stop()
		}
		delete(m.rematchOffers, id)
	}
	m.mu.Unlock()

	for _, am := range list {
		am.mu.Lock()
		m.stopTimersLocked(am)
		am.mu.Unlock()
	}
}

func (m *MatchManager) finishMatchLocked(ctx context.Context, am *activeMatch, res Result, stateJSON json.RawMessage, reason string) error {
	if am.finished {
		return nil
	}
	am.finished = true
	m.stopTimersLocked(am)

	payoutByPlayer := make(map[int64]string, len(am.playerIDs))
	for _, uid := range am.playerIDs {
		payoutByPlayer[uid] = "0.000000000"
	}

	_, whiteMs, blackMs, _ := readClockState(am.game)
	if am.isBotOnly {
		if m.pool != nil {
			var winnerID any
			if !res.IsDraw && res.WinnerID > 0 {
				winnerID = res.WinnerID
			}
			if _, err := m.pool.Exec(ctx, `
				UPDATE matches
				SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = 0, winner_id = $5, is_draw = $6, finished_at = NOW()
				WHERE id = $7
			`, statusFinished, stateJSON, whiteMs, blackMs, winnerID, res.IsDraw, am.id); err != nil {
				m.logger.Error("persist_bot_only_match_failed", "match_id", am.id, "error", err)
			}
		}
	} else if am.isFreeGame {
		if m.pool != nil {
			if err := m.settleFreeMatch(ctx, am, res, stateJSON, whiteMs, blackMs); err != nil {
				am.finished = false
				m.resetTurnTimerLocked(am)
				return err
			}
		}
	} else if am.botUserID > 0 && am.humanUserID > 0 {
		humanPayout, isTestNow, err := m.settleBotVsHumanMatch(ctx, am, res, stateJSON, whiteMs, blackMs)
		if err != nil {
			am.finished = false
			m.resetTurnTimerLocked(am)
			return err
		}
		if res.IsDraw {
			payoutByPlayer[am.humanUserID] = am.stake.StringFixed(moneyScale)
		} else if res.WinnerID == am.humanUserID {
			payoutByPlayer[am.humanUserID] = humanPayout.StringFixed(moneyScale)
		}
		if !am.isTestMatch && !isTestNow {
			m.mu.Lock()
			settler := m.houseMatchSettler
			m.mu.Unlock()
			if settler != nil {
				if settleErr := settler(ctx, am.id, am.gameCode, am.humanUserID, am.botUserID, am.stake, humanPayout); settleErr != nil {
					m.logger.Error("house_match_settler_failed", "match_id", am.id, "error", settleErr)
				}
			}
		}
	} else if am.tournamentID > 0 {
		var winnerID any
		if !res.IsDraw && res.WinnerID > 0 {
			winnerID = res.WinnerID
		}
		if _, err := m.pool.Exec(ctx, `
			UPDATE matches
			SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = 0, winner_id = $5, is_draw = $6, finished_at = NOW()
			WHERE id = $7
		`, statusFinished, stateJSON, whiteMs, blackMs, winnerID, res.IsDraw, am.id); err != nil {
			m.logger.Error("persist_tournament_match_failed", "match_id", am.id, "error", err)
		}
	} else if res.IsDraw {
		if err := m.settleDraw(ctx, am, stateJSON, whiteMs, blackMs); err != nil {
			am.finished = false
			m.resetTurnTimerLocked(am)
			return err
		}
		for _, uid := range am.playerIDs {
			payoutByPlayer[uid] = am.stake.StringFixed(moneyScale)
		}
	} else {
		loserID := opponentOf(am.playerIDs, res.WinnerID)
		settlement, err := m.walletService.SettleMatch(ctx, am.id, res.WinnerID, loserID, am.stake, am.commissionPct, res.WagerEligible)
		if err != nil {
			am.finished = false
			m.resetTurnTimerLocked(am)
			return err
		}
		payoutByPlayer[res.WinnerID] = settlement.WinnerPayout.StringFixed(moneyScale)
		if err := m.persistWinnerOutcome(ctx, am.id, res.WinnerID, loserID, stateJSON, whiteMs, blackMs, settlement.Commission, settlement.WinnerPayout); err != nil {
			m.logger.Error("persist_match_outcome_failed", "match_id", am.id, "error", err)
		}
	}

	if !am.isBotOnly && m.pool != nil {
		m.processReferralTicketsAfterMatch(ctx, am.playerIDs)
	}

	var shareCardURL, shareBotLink string
	if !am.isBotOnly && !am.isTestMatch && !res.IsDraw && res.WinnerID > 0 && res.WinnerID != am.botUserID {
		m.mu.Lock()
		creator := m.shareCardCreator
		m.mu.Unlock()
		if creator != nil {
			winDec, _ := decimal.NewFromString(payoutByPlayer[res.WinnerID])
			cardIsFree := am.isFreeGame || winDec.IsZero()
			if cardIsFree {
				winDec = decimal.Zero
			}
			if u, b, shareErr := creator(ctx, res.WinnerID, "", am.gameCode, winDec, cardIsFree); shareErr != nil {
				m.logger.Error("create_victory_share_card_failed", "match_id", am.id, "winner_id", res.WinnerID, "error", shareErr)
			} else {
				shareCardURL = u
				shareBotLink = b
			}
		}
	}

	spectators := make([]int64, 0, len(am.spectators))
	for specID := range am.spectators {
		spectators = append(spectators, specID)
	}
	clear(am.spectators)

	m.removeActiveMatch(am)

	broadcaster, callback := m.getHooks()
	if broadcaster != nil {
		for _, uid := range am.playerIDs {
			msg := FinishedMessage{
				Type:        "match_finished",
				MatchID:     am.id,
				GameCode:    am.gameCode,
				Result:      res,
				Reason:      reason,
				Payout:      payoutByPlayer[uid],
				IsFreeGame:  am.isFreeGame,
				RNGSeedHash: am.rngSeedHash,
				RNGSeed:     am.rngSeed,
				State:       am.game.StateForPlayer(uid),
			}
			if !res.IsDraw && uid == res.WinnerID {
				msg.ShareCardURL = shareCardURL
				msg.ShareBotLink = shareBotLink
			}
			broadcaster.SendToUser(uid, msg)
		}
		if len(spectators) > 0 {
			specState := am.game.StateForPlayer(0)
			for _, specID := range spectators {
				broadcaster.SendToUser(specID, FinishedMessage{
					Type:        "match_finished",
					MatchID:     am.id,
					GameCode:    am.gameCode,
					Result:      res,
					Reason:      reason,
					Payout:      "0.000000000",
					IsFreeGame:  am.isFreeGame,
					RNGSeedHash: am.rngSeedHash,
					RNGSeed:     am.rngSeed,
					State:       specState,
				})
			}
		}
	}

	if callback != nil {
		callback(ctx, am.id, res)
	}
	m.notifyLobbyChanged(am.gameCode, "match_finished")

	m.logger.Info("match_finished", "match_id", am.id, "game", am.gameCode, "winner_id", res.WinnerID, "is_draw", res.IsDraw, "reason", reason)
	return nil
}

func (m *MatchManager) settleDraw(ctx context.Context, am *activeMatch, stateJSON json.RawMessage, whiteMs int64, blackMs int64) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin draw settlement tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := m.walletService.SettleDrawTx(ctx, tx, am.id, am.playerIDs, am.stake); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = 0, winner_id = NULL, is_draw = TRUE, finished_at = NOW()
		WHERE id = $5
	`, statusFinished, stateJSON, whiteMs, blackMs, am.id); err != nil {
		return fmt.Errorf("finalize draw match: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE match_players
		SET payout_amount = $1
		WHERE match_id = $2
	`, am.stake.StringFixed(moneyScale), am.id); err != nil {
		return fmt.Errorf("update draw payouts: %w", err)
	}

	return tx.Commit(ctx)
}

func (m *MatchManager) settleBotVsHumanMatch(ctx context.Context, am *activeMatch, res Result, stateJSON json.RawMessage, whiteMs int64, blackMs int64) (decimal.Decimal, bool, error) {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return decimal.Zero, false, fmt.Errorf("begin bot-vs-human settle tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var isTestNow bool
	if err := tx.QueryRow(ctx, `SELECT is_test FROM users WHERE id = $1`, am.humanUserID).Scan(&isTestNow); err != nil {
		return decimal.Zero, false, fmt.Errorf("check human test flag: %w", err)
	}
	markTest := am.isTestMatch || isTestNow

	humanPayout := decimal.Zero
	commission := decimal.Zero
	if res.IsDraw {
		if err := m.walletService.RefundStakeTx(ctx, tx, am.humanUserID, am.stake, am.id); err != nil {
			return decimal.Zero, false, err
		}
		humanPayout = am.stake
		if _, err := tx.Exec(ctx, `
			UPDATE matches
			SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = 0, winner_id = NULL, is_draw = TRUE, is_test_match = (is_test_match OR $6), finished_at = NOW()
			WHERE id = $5
		`, statusFinished, stateJSON, whiteMs, blackMs, am.id, markTest); err != nil {
			return decimal.Zero, false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE match_players SET payout_amount = $1 WHERE match_id = $2 AND user_id = $3`, am.stake.StringFixed(moneyScale), am.id, am.humanUserID); err != nil {
			return decimal.Zero, false, err
		}
	} else if res.WinnerID == am.humanUserID {
		pot := am.stake.Mul(decimalTwo)
		commission = pot.Mul(am.commissionPct).Div(decimal.NewFromInt(100)).Round(moneyScale)
		humanPayout = pot.Sub(commission)

		if err := m.walletService.ConsumeLockedTx(ctx, tx, am.humanUserID, am.stake, "bet", am.id); err != nil {
			return decimal.Zero, false, err
		}
		if err := m.walletService.CreditBonusTxWithKey(ctx, tx, am.humanUserID, humanPayout, "win", am.id, fmt.Sprintf("match:%d:win:%d", am.id, am.humanUserID)); err != nil {
			return decimal.Zero, false, err
		}
		if res.WagerEligible {
			if err := m.walletService.ReduceWagerTx(ctx, tx, am.humanUserID, am.stake); err != nil {
				return decimal.Zero, false, err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE matches
			SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = $5, winner_id = $6, is_test_match = (is_test_match OR $8), finished_at = NOW()
			WHERE id = $7
		`, statusFinished, stateJSON, whiteMs, blackMs, commission.StringFixed(moneyScale), am.humanUserID, am.id, markTest); err != nil {
			return decimal.Zero, false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE match_players SET payout_amount = $1 WHERE match_id = $2 AND user_id = $3`, humanPayout.StringFixed(moneyScale), am.id, am.humanUserID); err != nil {
			return decimal.Zero, false, err
		}
	} else {
		if err := m.walletService.ConsumeLockedTx(ctx, tx, am.humanUserID, am.stake, "bet", am.id); err != nil {
			return decimal.Zero, false, err
		}
		if res.WagerEligible {
			if err := m.walletService.ReduceWagerTx(ctx, tx, am.humanUserID, am.stake); err != nil {
				return decimal.Zero, false, err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE matches
			SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = 0, winner_id = $5, is_test_match = (is_test_match OR $7), finished_at = NOW()
			WHERE id = $6
		`, statusFinished, stateJSON, whiteMs, blackMs, am.botUserID, am.id, markTest); err != nil {
			return decimal.Zero, false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE match_players SET payout_amount = 0 WHERE match_id = $1 AND user_id = $2`, am.id, am.humanUserID); err != nil {
			return decimal.Zero, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return decimal.Zero, false, fmt.Errorf("commit bot-vs-human settle: %w", err)
	}
	return humanPayout, markTest, nil
}

func (m *MatchManager) persistWinnerOutcome(ctx context.Context, matchID int64, winnerID int64, loserID int64, stateJSON json.RawMessage, whiteMs int64, blackMs int64, commission decimal.Decimal, payout decimal.Decimal) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin persist outcome tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $1, game_state = $2, white_time_ms = $3, black_time_ms = $4, commission_amount = $5, winner_id = $6, finished_at = NOW()
		WHERE id = $7
	`, statusFinished, stateJSON, whiteMs, blackMs, commission.StringFixed(moneyScale), winnerID, matchID); err != nil {
		return fmt.Errorf("finalize match: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE match_players
		SET payout_amount = $1
		WHERE match_id = $2 AND user_id = $3
	`, payout.StringFixed(moneyScale), matchID, winnerID); err != nil {
		return fmt.Errorf("update winner payout: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE match_players
		SET payout_amount = 0
		WHERE match_id = $1 AND user_id = $2
	`, matchID, loserID); err != nil {
		return fmt.Errorf("update loser payout: %w", err)
	}

	return tx.Commit(ctx)
}

func (m *MatchManager) resetTurnTimerLocked(am *activeMatch) {
	if am.turnTimer != nil {
		am.turnTimer.Stop()
		am.turnTimer = nil
	}

	turnUserID := am.game.CurrentTurn()
	if turnUserID <= 0 {
		am.turnDeadline = time.Time{}
		return
	}

	timeout := m.cfg.TurnTimeout
	if tc, whiteMs, blackMs, turnStartMs := readClockState(am.game); tc > 0 {
		remainingMs := blackMs
		if len(am.playerIDs) > 0 && turnUserID == am.playerIDs[0] {
			remainingMs = whiteMs
		}
		if turnStartMs > 0 {
			elapsed := time.Now().UnixMilli() - turnStartMs
			if elapsed > 0 {
				remainingMs -= elapsed
			}
		}
		if remainingMs < 0 {
			remainingMs = 0
		}
		timeout = time.Duration(remainingMs) * time.Millisecond
	}

	am.turnTimerGen++
	expectedGen := am.turnTimerGen
	am.turnDeadline = time.Now().Add(timeout)
	am.turnTimer = time.AfterFunc(timeout, func() {
		m.onTurnTimeout(am.id, expectedGen, turnUserID)
	})
}

func (m *MatchManager) onTurnTimeout(matchID int64, expectedGen uint64, timedOutUserID int64) {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return
	}

	am.mu.Lock()
	defer am.mu.Unlock()

	if am.finished || am.turnTimerGen != expectedGen {
		return
	}

	var res Result
	if cg, ok := am.game.(ClockedGame); ok {
		if tc, _, _, _ := cg.ClockState(); tc > 0 {
			timeoutRes, timedOut := cg.CheckTimeout()
			if !timedOut {
				m.resetTurnTimerLocked(am)
				return
			}
			res = timeoutRes
		}
	}

	if !res.Finished {
		winnerID := opponentOf(am.playerIDs, timedOutUserID)
		if winnerID == 0 {
			return
		}
		res = Result{
			Finished:      true,
			WinnerID:      winnerID,
			IsDraw:        false,
			WagerEligible: false,
		}
	}

	stateJSON, err := am.game.Serialize()
	if err != nil {
		stateJSON = json.RawMessage(`{}`)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := m.finishMatchLocked(ctx, am, res, stateJSON, reasonTurnTimeout); err != nil {
		m.logger.Error("turn_timeout_finish_failed", "match_id", matchID, "error", err)
	}
}

func (m *MatchManager) startDisconnectTimerLocked(am *activeMatch, userID int64) {
	if prev, ok := am.disconnectTimers[userID]; ok {
		prev.Stop()
	}

	am.disconnectGen[userID]++
	expectedGen := am.disconnectGen[userID]
	am.disconnectTimers[userID] = time.AfterFunc(m.cfg.DisconnectGrace, func() {
		m.onDisconnectTimeout(am.id, userID, expectedGen)
	})
}

func (m *MatchManager) cancelDisconnectTimerLocked(am *activeMatch, userID int64) {
	if timer, ok := am.disconnectTimers[userID]; ok {
		timer.Stop()
		delete(am.disconnectTimers, userID)
	}
	am.disconnectGen[userID]++
}

func (m *MatchManager) onDisconnectTimeout(matchID int64, userID int64, expectedGen uint64) {
	if m.isUserConnected(userID) {
		return
	}

	am := m.getActiveMatch(matchID)
	if am == nil {
		return
	}

	am.mu.Lock()
	defer am.mu.Unlock()

	if am.finished || am.disconnectGen[userID] != expectedGen {
		return
	}

	winnerID := opponentOf(am.playerIDs, userID)
	if winnerID == 0 {
		return
	}

	stateJSON, err := am.game.Serialize()
	if err != nil {
		stateJSON = json.RawMessage(`{}`)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res := Result{
		Finished:      true,
		WinnerID:      winnerID,
		IsDraw:        false,
		WagerEligible: false,
	}
	if err := m.finishMatchLocked(ctx, am, res, stateJSON, reasonDisconnectForfeit); err != nil {
		m.logger.Error("disconnect_forfeit_finish_failed", "match_id", matchID, "user_id", userID, "error", err)
	}
}

func (m *MatchManager) stopTimersLocked(am *activeMatch) {
	if am.turnTimer != nil {
		am.turnTimer.Stop()
		am.turnTimer = nil
	}
	am.turnTimerGen++
	for uid, timer := range am.disconnectTimers {
		timer.Stop()
		delete(am.disconnectTimers, uid)
		am.disconnectGen[uid]++
	}
}

func (m *MatchManager) broadcastStateLocked(am *activeMatch) {
	for _, uid := range am.playerIDs {
		m.sendStateToUserLocked(am, uid)
	}
	for specID := range am.spectators {
		m.sendSpectatorStateLocked(am, specID)
	}
}

func (m *MatchManager) sendSpectatorStateLocked(am *activeMatch, userID int64) {
	m.sendStatePayloadLocked(am, userID, am.game.StateForPlayer(0))
}

func (m *MatchManager) sendStateToUserLocked(am *activeMatch, userID int64) {
	m.sendStatePayloadLocked(am, userID, am.game.StateForPlayer(userID))
}

func (m *MatchManager) sendStatePayloadLocked(am *activeMatch, userID int64, state any) {
	broadcaster, _ := m.getHooks()
	if broadcaster == nil {
		return
	}

	var deadline *time.Time
	if !am.turnDeadline.IsZero() {
		d := am.turnDeadline
		deadline = &d
	}

	broadcaster.SendToUser(userID, StateMessage{
		Type:         "match_state",
		MatchID:      am.id,
		GameCode:     am.gameCode,
		TurnUserID:   am.game.CurrentTurn(),
		TurnDeadline: deadline,
		RNGSeedHash:  am.rngSeedHash,
		State:        state,
	})
}

func (m *MatchManager) registerActiveMatch(am *activeMatch) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.waitingIPs, am.id)
	m.matches[am.id] = am
	for _, uid := range am.playerIDs {
		if m.userMatches[uid] == nil {
			m.userMatches[uid] = make(map[int64]struct{})
		}
		m.userMatches[uid][am.id] = struct{}{}
	}
}

func (m *MatchManager) removeActiveMatch(am *activeMatch) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.matches, am.id)
	for _, uid := range am.playerIDs {
		set := m.userMatches[uid]
		if set == nil {
			continue
		}
		delete(set, am.id)
		if len(set) == 0 {
			delete(m.userMatches, uid)
		}
	}
}

func (m *MatchManager) listUserMatchesLocked(userID int64) []*activeMatch {
	set := m.userMatches[userID]
	list := make([]*activeMatch, 0, len(set))
	for matchID := range set {
		if am, ok := m.matches[matchID]; ok {
			list = append(list, am)
		}
	}
	return list
}

func (m *MatchManager) getActiveMatch(matchID int64) *activeMatch {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.matches[matchID]
}

func (m *MatchManager) getFactory(gameCode string) (Factory, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	factory, ok := m.factories[gameCode]
	return factory, ok
}

func (m *MatchManager) getWaitingIP(matchID int64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.waitingIPs[matchID]
}

func (m *MatchManager) getHooks() (Broadcaster, OnMatchFinished) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.broadcaster, m.onMatchFinished
}

func (m *MatchManager) notifyMatchTurn(matchID int64, gameCode string, turnUserID int64, game GameEngine) {
	if turnUserID <= 0 {
		return
	}
	m.mu.Lock()
	devCB := m.onMatchTurn
	houseCB := m.onHouseMatchTurn
	m.mu.Unlock()
	if houseCB != nil {
		houseCB(matchID, gameCode, turnUserID, game)
	}
	if m.cfg.AppEnv == config.EnvDev && devCB != nil {
		devCB(matchID, gameCode, turnUserID, game)
	}
}

func (m *MatchManager) notifyTableCreated(matchID int64, gameCode string, creatorID int64, stake decimal.Decimal) {
	m.mu.Lock()
	devCB := m.onTableCreated
	houseCB := m.onHouseTableCreate
	m.mu.Unlock()
	if houseCB != nil {
		houseCB(matchID, gameCode, creatorID, stake)
	}
	if m.cfg.AppEnv == config.EnvDev && devCB != nil {
		devCB(matchID, gameCode, creatorID, stake)
	}
}

func (m *MatchManager) isUserConnected(userID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connectedUsers[userID] > 0
}

func checkJoinAllowed(appEnv string, creatorID int64, joinerID int64, creatorIP string, joinerIP string) error {
	if creatorID == joinerID {
		return ErrSelfJoin
	}
	if appEnv == config.EnvProd {
		normCreator := normalizeIP(creatorIP)
		normJoiner := normalizeIP(joinerIP)
		if normCreator != "" && normJoiner != "" && normCreator == normJoiner {
			return ErrSameIP
		}
	}
	return nil
}

func (m *MatchManager) ResolveClientIP(r *http.Request) string {
	if m.cfg.ClientIPResolver != nil {
		return normalizeIP(m.cfg.ClientIPResolver(r))
	}
	return ClientIP(r)
}

func ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	return normalizeIP(r.RemoteAddr)
}

func normalizeIP(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	parsed := net.ParseIP(trimmed)
	if parsed == nil {
		return ""
	}
	return parsed.String()
}

func containsPlayer(playerIDs []int64, userID int64) bool {
	for _, id := range playerIDs {
		if id == userID {
			return true
		}
	}
	return false
}

func opponentOf(playerIDs []int64, userID int64) int64 {
	for _, id := range playerIDs {
		if id != userID {
			return id
		}
	}
	return 0
}
