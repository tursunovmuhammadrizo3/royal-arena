package poker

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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/wallet"
)

const (
	defaultNextHandDelay = 2500 * time.Millisecond
	standStatusStood     = "stood"
	standStatusPending   = "pending_stand"
)

type Broadcaster interface {
	SendToUser(userID int64, payload any)
}

type OnPokerTurn func(tableID int64, seatUserID int64, state TableView)

type OnPokerHandFinished func(tableID int64, state TableView)

type ManagerConfig struct {
	AppEnv           string
	NextHandDelay    time.Duration
	TimeBankAdd      time.Duration
	ClientIPResolver func(*http.Request) string
}

type StateMessage struct {
	Type    string    `json:"type"`
	TableID int64     `json:"table_id"`
	State   TableView `json:"state"`
}

type HandFinishedMessage struct {
	Type         string         `json:"type"`
	TableID      int64          `json:"table_id"`
	HandNumber   int64          `json:"hand_number"`
	PotTotal     string         `json:"pot_total"`
	RakeAmount   string         `json:"rake_amount"`
	IsFreeGame   bool           `json:"is_free_game,omitempty"`
	ShareCardURL string         `json:"share_card_url,omitempty"`
	ShareBotLink string         `json:"share_bot_link,omitempty"`
	RNGSeedHash  string         `json:"rng_seed_hash"`
	RNGSeed      string         `json:"rng_seed"`
	Showdown     *TableShowdown `json:"showdown,omitempty"`
	State        TableView      `json:"state"`
}

type StandResult struct {
	TableID   int64  `json:"table_id"`
	Status    string `json:"status"`
	CashedOut string `json:"cashed_out"`
}

type HandPlayerSettlement struct {
	UserID       int64
	IsBot        bool
	BetAmount    decimal.Decimal
	PayoutAmount decimal.Decimal
}

type HouseHandSettler func(ctx context.Context, tableID int64, handID int64, players []HandPlayerSettlement) error

type ShareCardCreator func(ctx context.Context, userID int64, username string, gameCode string, winAmount decimal.Decimal, isFreeGame bool) (shareCardURL string, shareBotLink string, err error)

type Manager struct {
	pool          *pgxpool.Pool
	walletService *wallet.Service
	cfg           ManagerConfig
	logger        *slog.Logger

	mu                       sync.RWMutex
	tables                   map[int64]*table
	broadcaster              Broadcaster
	onPokerTurn              OnPokerTurn
	onPokerHandFinished      OnPokerHandFinished
	onHousePokerTurn         OnPokerTurn
	onHousePokerHandFinished OnPokerHandFinished
	houseHandSettler         HouseHandSettler
	shareCardCreator         ShareCardCreator
	onLobbyChanged           func(gameCode string, reason string)
}

type SeatSnapshot struct {
	SeatIndex    int
	Occupied     bool
	UserID       int64
	Username     string
	IsBot        bool
	LockedBuyIn  decimal.Decimal
	Stack        decimal.Decimal
	InHand       bool
	IsSittingOut bool
	PendingStand bool
}

type TableSnapshot struct {
	TableID        int64
	Name           string
	MaxSeats       int
	BigBlind       decimal.Decimal
	MinBuyIn       decimal.Decimal
	MaxBuyIn       decimal.Decimal
	IsActive       bool
	IsFreeGame     bool
	HandActive     bool
	Settling       bool
	Street         string
	ActionSeat     int
	CurrentTurn    int64
	LastActivityAt time.Time
	IdleSince      time.Time
	EligibleCount  int
	OccupiedCount  int
	HumanCount     int
	BotCount       int
	Seats          []SeatSnapshot
}

func NewManager(pool *pgxpool.Pool, walletService *wallet.Service, cfg ManagerConfig, logger *slog.Logger) *Manager {
	if cfg.NextHandDelay <= 0 {
		cfg.NextHandDelay = defaultNextHandDelay
	}
	if cfg.TimeBankAdd <= 0 {
		cfg.TimeBankAdd = defaultTimeBankAdd
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		pool:          pool,
		walletService: walletService,
		cfg:           cfg,
		logger:        logger,
		tables:        make(map[int64]*table),
	}
}

func (m *Manager) SetBroadcaster(b Broadcaster) {
	m.mu.Lock()
	m.broadcaster = b
	m.mu.Unlock()
}

func (m *Manager) SetOnPokerTurn(cb OnPokerTurn) {
	m.mu.Lock()
	m.onPokerTurn = cb
	m.mu.Unlock()
}

func (m *Manager) SetOnPokerHandFinished(cb OnPokerHandFinished) {
	m.mu.Lock()
	m.onPokerHandFinished = cb
	m.mu.Unlock()
}

func (m *Manager) SetOnHousePokerTurn(cb OnPokerTurn) {
	m.mu.Lock()
	m.onHousePokerTurn = cb
	m.mu.Unlock()
}

func (m *Manager) SetOnHousePokerHandFinished(cb OnPokerHandFinished) {
	m.mu.Lock()
	m.onHousePokerHandFinished = cb
	m.mu.Unlock()
}

func (m *Manager) SetHouseHandSettler(cb HouseHandSettler) {
	m.mu.Lock()
	m.houseHandSettler = cb
	m.mu.Unlock()
}

func (m *Manager) SetShareCardCreator(fn ShareCardCreator) {
	m.mu.Lock()
	m.shareCardCreator = fn
	m.mu.Unlock()
}

func (m *Manager) SetOnLobbyChanged(cb func(gameCode string, reason string)) {
	m.mu.Lock()
	m.onLobbyChanged = cb
	m.mu.Unlock()
}

func (m *Manager) notifyLobbyChanged(reason string) {
	m.mu.RLock()
	cb := m.onLobbyChanged
	m.mu.RUnlock()
	if cb != nil {
		cb("poker", reason)
	}
}

func (m *Manager) SnapshotTables() []TableSnapshot {
	m.mu.RLock()
	list := make([]*table, 0, len(m.tables))
	for _, t := range m.tables {
		list = append(list, t)
	}
	m.mu.RUnlock()

	out := make([]TableSnapshot, 0, len(list))
	for _, t := range list {
		t.mu.Lock()
		seats := make([]SeatSnapshot, len(t.seats))
		occupied := 0
		humans := 0
		bots := 0
		eligible := 0
		for i, s := range t.seats {
			if s == nil {
				seats[i] = SeatSnapshot{SeatIndex: i}
				continue
			}
			occupied++
			if s.isBot {
				bots++
			} else {
				humans++
			}
			if !s.isSittingOut && !s.pendingStand && s.stack.GreaterThan(decimal.Zero) {
				eligible++
			}
			seats[i] = SeatSnapshot{
				SeatIndex:    i,
				Occupied:     true,
				UserID:       s.userID,
				Username:     s.username,
				IsBot:        s.isBot,
				LockedBuyIn:  s.lockedBuyIn,
				Stack:        s.stack,
				InHand:       s.inHand,
				IsSittingOut: s.isSittingOut,
				PendingStand: s.pendingStand,
			}
		}
		currentTurn := int64(0)
		if t.handActive && t.actionSeat >= 0 && t.seats[t.actionSeat] != nil {
			currentTurn = t.seats[t.actionSeat].userID
		}
		out = append(out, TableSnapshot{
			TableID:        t.cfg.ID,
			Name:           t.cfg.Name,
			MaxSeats:       t.cfg.MaxSeats,
			BigBlind:       t.cfg.BigBlind,
			MinBuyIn:       t.cfg.MinBuyIn,
			MaxBuyIn:       t.cfg.MaxBuyIn,
			IsActive:       t.cfg.IsActive,
			IsFreeGame:     t.cfg.IsFreeGame,
			HandActive:     t.handActive,
			Settling:       t.settling,
			Street:         t.street,
			ActionSeat:     t.actionSeat,
			CurrentTurn:    currentTurn,
			LastActivityAt: t.lastActivityAt,
			IdleSince:      t.idleSince,
			EligibleCount:  eligible,
			OccupiedCount:  occupied,
			HumanCount:     humans,
			BotCount:       bots,
			Seats:          seats,
		})
		t.mu.Unlock()
	}
	return out
}

func (m *Manager) TopUpHouseBot(ctx context.Context, tableID int64, botUserID int64, targetStack decimal.Decimal) error {
	t := m.getTable(tableID)
	if t == nil {
		return ErrTableNotFound
	}
	if !isValidPositiveMoney(targetStack) {
		return ErrInvalidRebuy
	}

	t.mu.Lock()
	seat := t.seatByUserIDLocked(botUserID)
	if seat == nil {
		t.mu.Unlock()
		return ErrNotSeated
	}
	if !seat.isBot || !seat.lockedBuyIn.IsZero() {
		t.mu.Unlock()
		return ErrForbidden
	}
	desired := targetStack
	if desired.LessThan(t.cfg.MinBuyIn) {
		desired = t.cfg.MinBuyIn
	}
	if desired.GreaterThan(t.cfg.MaxBuyIn) {
		desired = t.cfg.MaxBuyIn
	}
	curTotal := seat.stack.Add(seat.pendingRebuy)
	needAdd := desired.Sub(curTotal)
	inHandNow := t.handActive && seat.inHand
	newDBStack := desired
	if !needAdd.GreaterThan(decimal.Zero) {
		newDBStack = curTotal
		needAdd = decimal.Zero
	}
	t.mu.Unlock()

	if m.pool != nil && needAdd.GreaterThan(decimal.Zero) {
		if _, err := m.pool.Exec(ctx, `
			UPDATE poker_table_seats
			SET stack = $1, is_sitting_out = FALSE
			WHERE table_id = $2 AND user_id = $3 AND locked_buy_in = 0
		`, formatMoney(newDBStack), tableID, botUserID); err != nil {
			return fmt.Errorf("top up house bot seat: %w", err)
		}
	} else if m.pool != nil {
		if _, err := m.pool.Exec(ctx, `
			UPDATE poker_table_seats
			SET is_sitting_out = FALSE
			WHERE table_id = $1 AND user_id = $2 AND locked_buy_in = 0
		`, tableID, botUserID); err != nil {
			return fmt.Errorf("clear house bot sit_out: %w", err)
		}
	}

	t.mu.Lock()
	seat = t.seatByUserIDLocked(botUserID)
	if seat == nil || !seat.isBot || !seat.lockedBuyIn.IsZero() {
		t.mu.Unlock()
		return ErrNotSeated
	}
	seat.isSittingOut = false
	seat.consecutiveTimeouts = 0
	if needAdd.GreaterThan(decimal.Zero) {
		if inHandNow && t.handActive && seat.inHand {
			seat.pendingRebuy = seat.pendingRebuy.Add(needAdd)
		} else {
			seat.stack = seat.stack.Add(needAdd)
		}
	}
	var out actionOutcome
	if !t.handActive && !t.settling && len(t.eligibleSeatsLocked()) >= 2 {
		m.scheduleNextHandLocked(t)
	}
	out.changed = true
	recipients, views := m.snapshotViewsLocked(t)
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, TableView{})
	return nil
}

func (m *Manager) ForceAdvanceOrDeal(tableID int64, now time.Time) (bool, error) {
	t := m.getTable(tableID)
	if t == nil {
		return false, ErrTableNotFound
	}

	t.mu.Lock()
	if t.closed || !t.cfg.IsActive {
		t.mu.Unlock()
		return false, nil
	}

	var out actionOutcome
	acted := false
	if t.handActive && t.actionSeat >= 0 {
		seat := t.seats[t.actionSeat]
		if seat != nil && seat.isBot && seat.inHand && !seat.folded && !seat.allIn {
			if seat.streetBet.Equal(t.currentBet) {
				seat.acted = true
				seat.canReRaise = false
				seat.lastAction = actionCheck
				seat.lastActionAmount = decimal.Zero
			} else {
				seat.folded = true
				seat.acted = true
				seat.canReRaise = false
				seat.lastAction = actionFold
				seat.lastActionAmount = decimal.Zero
			}
			seat.consecutiveTimeouts++
			t.lastActivityAt = now.UTC()
			out = t.progressAfterActionLocked(seat.index, now)
			if out.resetTurnTimer {
				m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
			}
			acted = true
		}
	} else {
		if t.settling {
			t.settling = false
			t.idleSince = now.UTC()
			acted = true
		}
		if len(t.eligibleSeatsLocked()) >= 2 {
			var err error
			out, err = t.startHandLocked(now)
			if err != nil {
				t.mu.Unlock()
				return false, err
			}
			if out.resetTurnTimer {
				m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
			}
			acted = true
		}
	}

	if !acted {
		t.mu.Unlock()
		return false, nil
	}
	recipients, views := m.snapshotViewsLocked(t)
	var turnView TableView
	if out.nextTurnUserID > 0 {
		turnView = t.stateForPlayerLocked(out.nextTurnUserID)
	}
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, turnView)
	return true, nil
}

func (m *Manager) ReattachOrCleanBotSeats(ctx context.Context) int {
	snapshots := m.SnapshotTables()
	recovered := 0
	now := time.Now().UTC()

	for _, snap := range snapshots {
		if !snap.IsActive {
			continue
		}
		tableTouched := false
		minStack := snap.BigBlind.Mul(decimal.NewFromInt(30))
		targetStack := snap.MinBuyIn.Add(snap.MaxBuyIn).Div(decimal.NewFromInt(2)).Round(moneyScale)
		if targetStack.LessThan(snap.MinBuyIn) {
			targetStack = snap.MinBuyIn
		}
		if targetStack.GreaterThan(snap.MaxBuyIn) {
			targetStack = snap.MaxBuyIn
		}

		for _, seat := range snap.Seats {
			if !seat.Occupied || !seat.IsBot {
				continue
			}
			if seat.IsSittingOut || seat.Stack.LessThan(minStack) {
				if seat.LockedBuyIn.IsZero() {
					if err := m.TopUpHouseBot(ctx, snap.TableID, seat.UserID, targetStack); err == nil {
						tableTouched = true
					}
				} else if !seat.InHand {
					if _, err := m.Stand(ctx, snap.TableID, seat.UserID); err == nil {
						tableTouched = true
					}
				}
			}
		}

		t := m.getTable(snap.TableID)
		if t == nil {
			continue
		}
		t.mu.Lock()
		var notifyUserID int64
		var notifyView TableView
		if t.handActive && t.actionSeat >= 0 && t.seats[t.actionSeat] != nil && t.seats[t.actionSeat].isBot {
			seat := t.seats[t.actionSeat]
			notifyUserID = seat.userID
			notifyView = t.stateForPlayerLocked(seat.userID)
			t.lastActivityAt = now
			tableTouched = true
		} else if !t.handActive {
			if t.settling {
				t.settling = false
				t.idleSince = now
				tableTouched = true
			}
			if len(t.eligibleSeatsLocked()) >= 2 {
				m.scheduleNextHandLocked(t)
				tableTouched = true
			}
		}
		t.mu.Unlock()

		if notifyUserID > 0 {
			m.notifyPokerTurn(snap.TableID, notifyUserID, notifyView)
		}
		if tableTouched {
			recovered++
		}
	}
	if recovered > 0 {
		m.notifyLobbyChanged("poker_recovered")
	}
	return recovered
}

func (m *Manager) Start(ctx context.Context) error {
	if m.pool == nil {
		return nil
	}

	rows, err := m.pool.Query(ctx, `
		SELECT id, name, max_seats, small_blind::text, big_blind::text,
		       min_buy_in::text, max_buy_in::text, rake_pct::text, rake_cap::text,
		       turn_seconds, time_bank_seconds, is_active, is_free_game
		FROM poker_tables
		WHERE is_active = TRUE
		ORDER BY id ASC
	`)
	if err != nil {
		return fmt.Errorf("load poker tables: %w", err)
	}
	defer rows.Close()

	configs := make([]TableConfig, 0)
	for rows.Next() {
		cfg, err := scanTableConfig(rows)
		if err != nil {
			return fmt.Errorf("scan poker table: %w", err)
		}
		configs = append(configs, cfg)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate poker tables: %w", err)
	}

	for _, cfg := range configs {
		t := newTable(cfg)
		if err := m.restoreTableState(ctx, t); err != nil {
			return err
		}

		m.mu.Lock()
		m.tables[cfg.ID] = t
		m.mu.Unlock()

		t.mu.Lock()
		eligible := len(t.eligibleSeatsLocked())
		if eligible >= 2 {
			m.scheduleNextHandLocked(t)
		}
		t.mu.Unlock()
	}

	m.logger.Info("poker_tables_loaded", "count", len(configs))
	return nil
}

func (m *Manager) Stop() {
	m.mu.RLock()
	list := make([]*table, 0, len(m.tables))
	for _, t := range m.tables {
		list = append(list, t)
	}
	m.mu.RUnlock()

	for _, t := range list {
		t.mu.Lock()
		t.closed = true
		t.stopAllTimersLocked()
		t.mu.Unlock()
	}
}

func (m *Manager) ClearAllTables() {
	m.mu.RLock()
	list := make([]*table, 0, len(m.tables))
	for _, t := range m.tables {
		list = append(list, t)
	}
	m.mu.RUnlock()

	now := time.Now().UTC()
	for _, t := range list {
		t.mu.Lock()
		t.stopAllTimersLocked()
		t.seats = make([]*seatState, t.cfg.MaxSeats)
		t.dealerSeat = -1
		t.sbSeat = -1
		t.bbSeat = -1
		t.actionSeat = -1
		t.handNumber = 0
		t.handActive = false
		t.settling = false
		t.street = streetWaiting
		t.deck = nil
		t.rngSeed = ""
		t.rngSeedHash = ""
		t.lastCompletedSeed = ""
		t.community = make([]card, 0, 5)
		t.flopDealt = false
		t.currentBet = decimal.Zero
		t.minRaise = decimal.Zero
		t.turnDeadline = time.Time{}
		t.lastShowdown = nil
		t.lastActivityAt = now
		t.idleSince = now
		recipients, views := m.snapshotViewsLocked(t)
		tableID := t.cfg.ID
		t.mu.Unlock()
		m.broadcastViews(tableID, recipients, views)
	}
	m.notifyLobbyChanged("system_reset")
}

func (m *Manager) ReloadTable(ctx context.Context, tableID int64) error {
	if m.pool == nil {
		return ErrTableNotFound
	}

	row := m.pool.QueryRow(ctx, `
		SELECT id, name, max_seats, small_blind::text, big_blind::text,
		       min_buy_in::text, max_buy_in::text, rake_pct::text, rake_cap::text,
		       turn_seconds, time_bank_seconds, is_active, is_free_game
		FROM poker_tables
		WHERE id = $1
	`, tableID)
	cfg, err := scanTableConfig(row)
	if errors.Is(err, pgx.ErrNoRows) {
		if existing := m.getTable(tableID); existing != nil {
			existing.mu.Lock()
			existing.cfg.IsActive = false
			existing.stopNextHandTimerLocked()
			recipients, views := m.snapshotViewsLocked(existing)
			existing.mu.Unlock()
			m.broadcastViews(tableID, recipients, views)
		}
		return ErrTableNotFound
	}
	if err != nil {
		return fmt.Errorf("reload poker table %d: %w", tableID, err)
	}
	cfg = normalizeTableConfig(cfg)

	m.mu.Lock()
	existing := m.tables[tableID]
	if existing == nil {
		t := newTable(cfg)
		m.tables[tableID] = t
		m.mu.Unlock()
		if err := m.restoreTableState(ctx, t); err != nil {
			return err
		}
		return nil
	}
	m.mu.Unlock()

	existing.mu.Lock()
	if cfg.MaxSeats != existing.cfg.MaxSeats && canResizeSeatsLocked(existing, cfg.MaxSeats) {
		resized := make([]*seatState, cfg.MaxSeats)
		copy(resized, existing.seats)
		existing.seats = resized
		if existing.dealerSeat >= cfg.MaxSeats {
			existing.dealerSeat = -1
			existing.sbSeat = -1
			existing.bbSeat = -1
			existing.actionSeat = -1
		}
	} else if cfg.MaxSeats != existing.cfg.MaxSeats {
		cfg.MaxSeats = existing.cfg.MaxSeats
	}
	existing.cfg = cfg
	if !cfg.IsActive {
		existing.stopNextHandTimerLocked()
	} else if !existing.handActive && !existing.settling && len(existing.eligibleSeatsLocked()) >= 2 {
		m.scheduleNextHandLocked(existing)
	}
	recipients, views := m.snapshotViewsLocked(existing)
	existing.mu.Unlock()

	m.broadcastViews(tableID, recipients, views)
	return nil
}

func (m *Manager) ListTables(_ context.Context, maxSeatsFilter int) ([]TableSummary, error) {
	if maxSeatsFilter != 0 && maxSeatsFilter != 5 && maxSeatsFilter != 9 {
		return nil, ErrInvalidMaxSeats
	}

	m.mu.RLock()
	list := make([]*table, 0, len(m.tables))
	for _, t := range m.tables {
		list = append(list, t)
	}
	m.mu.RUnlock()

	items := make([]TableSummary, 0, len(list))
	for _, t := range list {
		t.mu.Lock()
		if t.cfg.IsActive && (maxSeatsFilter == 0 || t.cfg.MaxSeats == maxSeatsFilter) {
			items = append(items, t.summaryLocked())
		}
		t.mu.Unlock()
	}
	slices.SortFunc(items, func(a TableSummary, b TableSummary) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return items, nil
}

func (m *Manager) GetTableState(tableID int64, userID int64) (TableView, error) {
	t := m.getTable(tableID)
	if t == nil {
		return TableView{}, ErrTableNotFound
	}
	t.mu.Lock()
	view := t.stateForPlayerLocked(userID)
	t.mu.Unlock()
	return view, nil
}

func (m *Manager) LiveTableSnapshot(tableID int64) (string, int64, int, bool) {
	t := m.getTable(tableID)
	if t == nil {
		return "0.000000000", 0, 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	pot := decimal.Zero
	for _, s := range t.seats {
		if s != nil && s.inHand {
			pot = pot.Add(s.handBet)
		}
	}
	seatedUsers := make(map[int64]struct{}, len(t.seats))
	for _, s := range t.seats {
		if s != nil {
			seatedUsers[s.userID] = struct{}{}
		}
	}
	spectatorCount := 0
	for uid := range t.spectators {
		if _, seated := seatedUsers[uid]; !seated {
			spectatorCount++
		}
	}
	return formatMoney(pot), t.handNumber, spectatorCount, true
}

func (m *Manager) JoinTable(_ context.Context, tableID int64, userID int64) error {
	t := m.getTable(tableID)
	if t == nil {
		return ErrTableNotFound
	}

	t.mu.Lock()
	t.spectators[userID] = struct{}{}
	view := t.stateForPlayerLocked(userID)
	t.mu.Unlock()

	m.sendState(userID, tableID, view)
	return nil
}

func (m *Manager) LeaveTable(_ context.Context, tableID int64, userID int64) error {
	t := m.getTable(tableID)
	if t == nil {
		return ErrTableNotFound
	}

	t.mu.Lock()
	delete(t.spectators, userID)
	t.mu.Unlock()
	return nil
}

func (m *Manager) ResolveClientIP(r *http.Request) string {
	if m.cfg.ClientIPResolver != nil {
		return normalizePokerIP(m.cfg.ClientIPResolver(r))
	}
	if r == nil {
		return ""
	}
	return normalizePokerIP(r.RemoteAddr)
}

func (m *Manager) Sit(ctx context.Context, tableID int64, userID int64, seatIndex int, buyIn decimal.Decimal, autoTopUp bool) (TableView, error) {
	return m.sitInternal(ctx, tableID, userID, seatIndex, buyIn, autoTopUp, false, false, "", "")
}

func (m *Manager) SitWithIP(ctx context.Context, tableID int64, userID int64, seatIndex int, buyIn decimal.Decimal, autoTopUp bool, clientIP string) (TableView, error) {
	return m.sitInternal(ctx, tableID, userID, seatIndex, buyIn, autoTopUp, false, false, "", clientIP)
}

func (m *Manager) SeatBot(ctx context.Context, tableID int64, seatIndex int, botUserID int64, username string, stack decimal.Decimal) error {
	if m.cfg.AppEnv != config.EnvDev {
		return ErrBotSimulationDisabled
	}
	if m.pool != nil {
		if err := m.verifyBotUser(ctx, botUserID); err != nil {
			return err
		}
	}
	_, err := m.sitInternal(ctx, tableID, botUserID, seatIndex, stack, false, true, false, username, "")
	return err
}

func (m *Manager) SeatHouseBot(ctx context.Context, tableID int64, seatIndex int, botUserID int64, username string, stack decimal.Decimal) error {
	if m.pool != nil {
		if err := m.verifyBotUser(ctx, botUserID); err != nil {
			return err
		}
	}
	_, err := m.sitInternal(ctx, tableID, botUserID, seatIndex, stack, false, true, true, username, "")
	return err
}

func (m *Manager) ApplyHouseBotAction(ctx context.Context, tableID int64, botUserID int64, action string, amount decimal.Decimal) error {
	if m.pool != nil {
		if err := m.verifyBotUser(ctx, botUserID); err != nil {
			return err
		}
	}
	req := ActionPayload{Action: action}
	if amount.GreaterThan(decimal.Zero) {
		val := amount
		req.Amount = &val
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return ErrInvalidAction
	}
	return m.ApplyAction(ctx, tableID, botUserID, raw)
}

func (m *Manager) LeaveHouseBot(ctx context.Context, tableID int64, botUserID int64) error {
	_, err := m.Stand(ctx, tableID, botUserID)
	return err
}

func (m *Manager) ApplyBotAction(ctx context.Context, tableID int64, botUserID int64, action string, amount decimal.Decimal) error {
	if m.cfg.AppEnv != config.EnvDev {
		return ErrBotSimulationDisabled
	}
	if m.pool != nil {
		if err := m.verifyBotUser(ctx, botUserID); err != nil {
			return err
		}
	}
	req := ActionPayload{Action: action}
	if amount.GreaterThan(decimal.Zero) {
		val := amount
		req.Amount = &val
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return ErrInvalidAction
	}
	return m.ApplyAction(ctx, tableID, botUserID, raw)
}

func (m *Manager) RebuyBot(ctx context.Context, tableID int64, botUserID int64, amount decimal.Decimal) error {
	if m.cfg.AppEnv != config.EnvDev {
		return ErrBotSimulationDisabled
	}
	if m.pool != nil {
		if err := m.verifyBotUser(ctx, botUserID); err != nil {
			return err
		}
	}
	_, err := m.Rebuy(ctx, tableID, botUserID, amount)
	return err
}

func (m *Manager) sitInternal(ctx context.Context, tableID int64, userID int64, seatIndex int, buyIn decimal.Decimal, autoTopUp bool, forceBot bool, houseVirtual bool, fallbackUsername string, rawClientIP string) (TableView, error) {
	t := m.getTable(tableID)
	if t == nil {
		return TableView{}, ErrTableNotFound
	}
	if !isValidPositiveMoney(buyIn) {
		return TableView{}, ErrInvalidBuyIn
	}
	normIP := normalizePokerIP(rawClientIP)

	t.mu.Lock()
	if !t.cfg.IsActive {
		t.mu.Unlock()
		return TableView{}, ErrTableInactive
	}
	isFreeGame := t.cfg.IsFreeGame
	if !isFreeGame && buyIn.LessThan(db.HardMinStakeTON) {
		t.mu.Unlock()
		return TableView{}, ErrMinStake
	}
	if isFreeGame {
		houseVirtual = true
	}
	if seatIndex < 0 || seatIndex >= t.cfg.MaxSeats {
		t.mu.Unlock()
		return TableView{}, ErrInvalidSeat
	}
	if t.seats[seatIndex] != nil {
		t.mu.Unlock()
		return TableView{}, ErrSeatOccupied
	}
	if t.seatByUserIDLocked(userID) != nil {
		t.mu.Unlock()
		return TableView{}, ErrAlreadySeated
	}
	if buyIn.LessThan(t.cfg.MinBuyIn) || buyIn.GreaterThan(t.cfg.MaxBuyIn) {
		t.mu.Unlock()
		return TableView{}, ErrInvalidBuyIn
	}
	if m.cfg.AppEnv == config.EnvProd && !forceBot && hasSameSeatIPLocked(t, normIP) {
		t.mu.Unlock()
		return TableView{}, ErrSameIP
	}
	timeBankSec := t.cfg.TimeBankSeconds
	t.mu.Unlock()

	username := fallbackUsername
	displayName := fallbackUsername
	isBot := forceBot
	isTest := false

	if m.pool != nil {
		var err error
		username, displayName, isBot, isTest, err = m.persistSit(ctx, tableID, userID, seatIndex, buyIn, autoTopUp, houseVirtual)
		if err != nil {
			return TableView{}, err
		}
		if username == "" {
			username = fallbackUsername
		}
		if displayName == "" {
			displayName = fallbackUsername
		}
		if forceBot {
			isBot = true
		}
	}

	t.mu.Lock()
	if t.seats[seatIndex] != nil || t.seatByUserIDLocked(userID) != nil {
		t.mu.Unlock()
		if m.pool != nil {
			m.rollbackOrphanedSeat(ctx, tableID, userID, buyIn)
		}
		return TableView{}, ErrSeatOccupied
	}
	if m.cfg.AppEnv == config.EnvProd && !isBot && hasSameSeatIPLocked(t, normIP) {
		t.mu.Unlock()
		if m.pool != nil {
			m.rollbackOrphanedSeat(ctx, tableID, userID, buyIn)
		}
		return TableView{}, ErrSameIP
	}

	storedIP := ""
	if !isBot {
		storedIP = normIP
	}
	memLockedBuyIn := buyIn
	if houseVirtual {
		memLockedBuyIn = decimal.Zero
	}

	t.seats[seatIndex] = &seatState{
		index:             seatIndex,
		userID:            userID,
		username:          username,
		displayName:       displayName,
		isBot:             isBot,
		isTest:            isTest,
		clientIP:          storedIP,
		lockedBuyIn:       memLockedBuyIn,
		stack:             buyIn,
		autoTopUp:         autoTopUp,
		timeBankRemaining: time.Duration(timeBankSec) * time.Second,
	}
	t.spectators[userID] = struct{}{}

	var out actionOutcome
	if !t.handActive && !t.settling {
		var startErr error
		out, startErr = t.startHandLocked(time.Now())
		if startErr != nil {
			m.logger.Error("poker_start_hand_failed", "table_id", tableID, "error", startErr)
		}
		if out.resetTurnTimer {
			m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
		}
	}
	out.changed = true
	heroView := t.stateForPlayerLocked(userID)
	recipients, views := m.snapshotViewsLocked(t)
	var turnView TableView
	if out.nextTurnUserID > 0 {
		turnView = t.stateForPlayerLocked(out.nextTurnUserID)
	}
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, turnView)
	m.notifyLobbyChanged("poker_sit")
	return heroView, nil
}

func (m *Manager) Stand(ctx context.Context, tableID int64, userID int64) (StandResult, error) {
	t := m.getTable(tableID)
	if t == nil {
		return StandResult{}, ErrTableNotFound
	}

	t.mu.Lock()
	seat := t.seatByUserIDLocked(userID)
	if seat == nil {
		t.mu.Unlock()
		return StandResult{}, ErrNotSeated
	}

	if t.settling || (t.handActive && seat.inHand && !seat.folded) {
		seat.pendingStand = true
		seat.isSittingOut = true
		var out actionOutcome
		if t.handActive && seat.inHand && !seat.folded && !seat.allIn && t.actionSeat == seat.index {
			seat.folded = true
			seat.acted = true
			seat.canReRaise = false
			seat.lastAction = actionFold
			seat.lastActionAmount = decimal.Zero
			out = t.progressAfterActionLocked(seat.index, time.Now())
			if out.resetTurnTimer {
				m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
			}
		}
		out.changed = true
		recipients, views := m.snapshotViewsLocked(t)
		var turnView TableView
		if out.nextTurnUserID > 0 {
			turnView = t.stateForPlayerLocked(out.nextTurnUserID)
		}
		t.mu.Unlock()

		m.handleOutcome(t, out, recipients, views, turnView)
		return StandResult{
			TableID:   tableID,
			Status:    standStatusPending,
			CashedOut: formatMoney(decimal.Zero),
		}, nil
	}

	seat.pendingStand = true
	finalStack := seat.stack.Add(seat.pendingRebuy)
	lockedBuyIn := seat.lockedBuyIn
	t.mu.Unlock()

	if err := m.cashOutSeat(ctx, tableID, userID, finalStack, lockedBuyIn); err != nil {
		t.mu.Lock()
		if cur := t.seatByUserIDLocked(userID); cur != nil {
			cur.pendingStand = false
		}
		t.mu.Unlock()
		return StandResult{}, err
	}

	t.mu.Lock()
	if cur := t.seatByUserIDLocked(userID); cur != nil {
		t.seats[cur.index] = nil
	}
	recipients, views := m.snapshotViewsLocked(t)
	t.mu.Unlock()

	m.broadcastViews(tableID, recipients, views)
	m.notifyLobbyChanged("poker_stand")
	return StandResult{
		TableID:   tableID,
		Status:    standStatusStood,
		CashedOut: formatMoney(finalStack),
	}, nil
}

func (m *Manager) Rebuy(ctx context.Context, tableID int64, userID int64, amount decimal.Decimal) (TableView, error) {
	t := m.getTable(tableID)
	if t == nil {
		return TableView{}, ErrTableNotFound
	}
	if !isValidPositiveMoney(amount) {
		return TableView{}, ErrInvalidRebuy
	}

	t.mu.Lock()
	seat := t.seatByUserIDLocked(userID)
	if seat == nil {
		t.mu.Unlock()
		return TableView{}, ErrNotSeated
	}
	if seat.pendingStand {
		t.mu.Unlock()
		return TableView{}, ErrNotSeated
	}
	if t.settling {
		t.mu.Unlock()
		return TableView{}, ErrTableBusy
	}
	isFreeGame := t.cfg.IsFreeGame
	projected := seat.stack.Add(seat.pendingRebuy).Add(amount)
	if projected.LessThan(t.cfg.MinBuyIn) || projected.GreaterThan(t.cfg.MaxBuyIn) {
		t.mu.Unlock()
		return TableView{}, ErrInvalidRebuy
	}
	t.mu.Unlock()

	if m.pool != nil {
		if err := m.persistRebuy(ctx, tableID, userID, amount, isFreeGame); err != nil {
			return TableView{}, err
		}
	}

	t.mu.Lock()
	seat = t.seatByUserIDLocked(userID)
	if seat == nil {
		t.mu.Unlock()
		return TableView{}, ErrNotSeated
	}
	if !isFreeGame {
		seat.lockedBuyIn = seat.lockedBuyIn.Add(amount)
	}
	if t.handActive && seat.inHand {
		seat.pendingRebuy = seat.pendingRebuy.Add(amount)
	} else {
		seat.stack = seat.stack.Add(amount)
	}

	var out actionOutcome
	if !t.handActive && !t.settling {
		var startErr error
		out, startErr = t.startHandLocked(time.Now())
		if startErr != nil {
			m.logger.Error("poker_start_hand_after_rebuy_failed", "table_id", tableID, "error", startErr)
		}
		if out.resetTurnTimer {
			m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
		}
	}
	out.changed = true
	heroView := t.stateForPlayerLocked(userID)
	recipients, views := m.snapshotViewsLocked(t)
	var turnView TableView
	if out.nextTurnUserID > 0 {
		turnView = t.stateForPlayerLocked(out.nextTurnUserID)
	}
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, turnView)
	m.notifyLobbyChanged("poker_rebuy")
	return heroView, nil
}

func (m *Manager) ApplyAction(_ context.Context, tableID int64, userID int64, rawPayload json.RawMessage) error {
	t := m.getTable(tableID)
	if t == nil {
		return ErrTableNotFound
	}

	t.mu.Lock()
	out, err := t.applyActionLocked(userID, rawPayload, time.Now(), m.cfg.TimeBankAdd)
	if err != nil {
		t.mu.Unlock()
		return err
	}
	if out.resetTurnTimer {
		m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
	}
	recipients, views := m.snapshotViewsLocked(t)
	var turnView TableView
	if out.nextTurnUserID > 0 {
		turnView = t.stateForPlayerLocked(out.nextTurnUserID)
	}
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, turnView)
	return nil
}

func (m *Manager) handleOutcome(t *table, out actionOutcome, recipients []int64, views map[int64]TableView, turnView TableView) {
	if out.completed != nil {
		m.processCompletedHand(t, out.completed)
		return
	}
	if out.changed {
		m.broadcastViews(t.cfg.ID, recipients, views)
	}
	if out.nextTurnUserID > 0 {
		m.notifyPokerTurn(t.cfg.ID, out.nextTurnUserID, turnView)
	}
}

func (m *Manager) processCompletedHand(t *table, ch *completedHand) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	defer func() {
		if r := recover(); r != nil {
			m.logger.Error("poker_process_completed_hand_panic", "table_id", ch.tableID, "panic", fmt.Sprint(r))
			t.mu.Lock()
			t.settling = false
			t.idleSince = time.Now().UTC()
			if !t.closed && t.cfg.IsActive && len(t.eligibleSeatsLocked()) >= 2 {
				m.scheduleNextHandLocked(t)
			}
			t.mu.Unlock()
		}
	}()

	if m.pool != nil {
		if err := m.persistCompletedHand(ctx, ch); err != nil {
			m.logger.Error("poker_persist_hand_failed", "table_id", ch.tableID, "hand_number", ch.handNumber, "error", err)
		}
	}

	t.mu.Lock()
	toStand := make([]standTask, 0)
	toTopUp := make([]topUpTask, 0)
	for _, s := range t.seats {
		if s == nil {
			continue
		}
		if s.pendingStand {
			toStand = append(toStand, standTask{
				userID:      s.userID,
				finalStack:  s.stack.Add(s.pendingRebuy),
				lockedBuyIn: s.lockedBuyIn,
			})
		} else if s.autoTopUp && s.stack.LessThan(t.cfg.MaxBuyIn) {
			toTopUp = append(toTopUp, topUpTask{
				userID: s.userID,
				amount: t.cfg.MaxBuyIn.Sub(s.stack),
			})
		}
	}
	t.mu.Unlock()

	for _, task := range toStand {
		if err := m.cashOutSeat(ctx, ch.tableID, task.userID, task.finalStack, task.lockedBuyIn); err != nil {
			m.logger.Error("poker_pending_stand_failed", "table_id", ch.tableID, "user_id", task.userID, "error", err)
			continue
		}
		t.mu.Lock()
		if cur := t.seatByUserIDLocked(task.userID); cur != nil && cur.pendingStand {
			t.seats[cur.index] = nil
		}
		t.mu.Unlock()
	}

	for _, task := range toTopUp {
		if !isValidPositiveMoney(task.amount) {
			continue
		}
		if m.pool != nil {
			if err := m.persistRebuy(ctx, ch.tableID, task.userID, task.amount, ch.isFreeGame); err != nil {
				if !errors.Is(err, wallet.ErrInsufficientBalance) {
					m.logger.Warn("poker_auto_top_up_failed", "table_id", ch.tableID, "user_id", task.userID, "error", err)
				}
				continue
			}
		}
		t.mu.Lock()
		if cur := t.seatByUserIDLocked(task.userID); cur != nil && !cur.pendingStand {
			if !ch.isFreeGame {
				cur.lockedBuyIn = cur.lockedBuyIn.Add(task.amount)
			}
			cur.stack = cur.stack.Add(task.amount)
		}
		t.mu.Unlock()
	}

	t.mu.Lock()
	t.settling = false
	recipients, views := m.snapshotViewsLocked(t)
	finishView := t.stateForPlayerLocked(0)
	if !t.closed && t.cfg.IsActive && len(t.eligibleSeatsLocked()) >= 2 {
		m.scheduleNextHandLocked(t)
	}
	t.mu.Unlock()

	shareCardsByUser := make(map[int64][2]string)
	if !ch.isFreeGame && m.pool != nil {
		m.mu.RLock()
		creator := m.shareCardCreator
		m.mu.RUnlock()
		if creator != nil {
			minWin := db.GetStoryShareMinPokerWinTON(ctx, m.pool)
			for _, p := range ch.players {
				if p.isBot || p.isTest || p.payoutAmount.LessThan(minWin) || !p.payoutAmount.GreaterThan(p.betAmount) {
					continue
				}
				if u, b, shareErr := creator(ctx, p.userID, "", "poker", p.payoutAmount, false); shareErr != nil {
					m.logger.Error("poker_create_share_card_failed", "table_id", ch.tableID, "user_id", p.userID, "error", shareErr)
				} else {
					shareCardsByUser[p.userID] = [2]string{u, b}
				}
			}
		}
	}

	broadcaster := m.getBroadcaster()
	if broadcaster != nil {
		for _, uid := range recipients {
			msg := HandFinishedMessage{
				Type:        "poker_hand_finished",
				TableID:     ch.tableID,
				HandNumber:  ch.handNumber,
				PotTotal:    formatMoney(ch.potTotal),
				RakeAmount:  formatMoney(ch.rakeAmount),
				IsFreeGame:  ch.isFreeGame,
				RNGSeedHash: ch.rngSeedHash,
				RNGSeed:     ch.rngSeed,
				Showdown:    cloneShowdown(ch.showdown),
				State:       views[uid],
			}
			if card, ok := shareCardsByUser[uid]; ok {
				msg.ShareCardURL = card[0]
				msg.ShareBotLink = card[1]
			}
			broadcaster.SendToUser(uid, msg)
		}
	}
	m.broadcastViews(ch.tableID, recipients, views)
	m.notifyPokerHandFinished(ch.tableID, finishView)
	m.notifyLobbyChanged("poker_hand_finished")
}

type standTask struct {
	userID      int64
	finalStack  decimal.Decimal
	lockedBuyIn decimal.Decimal
}

type topUpTask struct {
	userID int64
	amount decimal.Decimal
}

func (m *Manager) scheduleTurnTimerLocked(t *table, duration time.Duration, turnUserID int64) {
	t.stopTurnTimerLocked()
	if duration <= 0 || turnUserID <= 0 || t.closed {
		return
	}
	expectedGen := t.turnTimerGen
	tableID := t.cfg.ID
	t.turnTimer = time.AfterFunc(duration, func() {
		m.onTurnTimeout(tableID, expectedGen, turnUserID)
	})
}

func (m *Manager) onTurnTimeout(tableID int64, expectedGen uint64, timedOutUserID int64) {
	t := m.getTable(tableID)
	if t == nil {
		return
	}

	t.mu.Lock()
	out, ok := t.handleTurnTimeoutLocked(expectedGen, timedOutUserID, time.Now())
	if !ok {
		t.mu.Unlock()
		return
	}
	if out.resetTurnTimer {
		m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
	}
	recipients, views := m.snapshotViewsLocked(t)
	var turnView TableView
	if out.nextTurnUserID > 0 {
		turnView = t.stateForPlayerLocked(out.nextTurnUserID)
	}
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, turnView)
}

func (m *Manager) scheduleNextHandLocked(t *table) {
	t.stopNextHandTimerLocked()
	if t.closed || !t.cfg.IsActive {
		return
	}
	expectedGen := t.nextHandGen
	tableID := t.cfg.ID
	t.nextHandTimer = time.AfterFunc(m.cfg.NextHandDelay, func() {
		m.onNextHandTimer(tableID, expectedGen)
	})
}

func (m *Manager) onNextHandTimer(tableID int64, expectedGen uint64) {
	t := m.getTable(tableID)
	if t == nil {
		return
	}

	t.mu.Lock()
	if t.closed || t.nextHandGen != expectedGen || t.handActive || t.settling || !t.cfg.IsActive {
		t.mu.Unlock()
		return
	}
	out, err := t.startHandLocked(time.Now())
	if err != nil {
		m.logger.Error("poker_next_hand_failed", "table_id", tableID, "error", err)
		if !t.closed && t.cfg.IsActive && len(t.eligibleSeatsLocked()) >= 2 {
			m.scheduleNextHandLocked(t)
		}
		t.mu.Unlock()
		return
	}
	if out.resetTurnTimer {
		m.scheduleTurnTimerLocked(t, out.turnDuration, out.nextTurnUserID)
	}
	recipients, views := m.snapshotViewsLocked(t)
	var turnView TableView
	if out.nextTurnUserID > 0 {
		turnView = t.stateForPlayerLocked(out.nextTurnUserID)
	}
	t.mu.Unlock()

	m.handleOutcome(t, out, recipients, views, turnView)
}

func (m *Manager) persistSit(ctx context.Context, tableID int64, userID int64, seatIndex int, buyIn decimal.Decimal, autoTopUp bool, houseVirtual bool) (string, string, bool, bool, error) {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return "", "", false, false, fmt.Errorf("begin poker sit tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		isActive   bool
		isFreeGame bool
		maxSeats   int
		minStr     string
		maxStr     string
	)
	err = tx.QueryRow(ctx, `
		SELECT is_active, is_free_game, max_seats, min_buy_in::text, max_buy_in::text
		FROM poker_tables
		WHERE id = $1
		FOR SHARE
	`, tableID).Scan(&isActive, &isFreeGame, &maxSeats, &minStr, &maxStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, false, ErrTableNotFound
	}
	if err != nil {
		return "", "", false, false, fmt.Errorf("lock poker table for sit: %w", err)
	}
	if !isActive {
		return "", "", false, false, ErrTableInactive
	}
	if seatIndex < 0 || seatIndex >= maxSeats {
		return "", "", false, false, ErrInvalidSeat
	}

	systemMin := db.GetMinStakeTON(ctx, tx)
	if !isFreeGame && buyIn.LessThan(systemMin) {
		return "", "", false, false, ErrMinStake
	}

	minBuyIn, err := decimal.NewFromString(minStr)
	if err != nil {
		return "", "", false, false, fmt.Errorf("parse min_buy_in: %w", err)
	}
	if !isFreeGame && minBuyIn.LessThan(systemMin) {
		minBuyIn = systemMin
	}
	maxBuyIn, err := decimal.NewFromString(maxStr)
	if err != nil {
		return "", "", false, false, fmt.Errorf("parse max_buy_in: %w", err)
	}
	if buyIn.LessThan(minBuyIn) || buyIn.GreaterThan(maxBuyIn) {
		return "", "", false, false, ErrInvalidBuyIn
	}

	var (
		username    string
		displayName string
		isBot       bool
		isTest      bool
	)
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(username, ''), COALESCE(display_name, ''), is_bot, is_test
		FROM users
		WHERE id = $1
	`, userID).Scan(&username, &displayName, &isBot, &isTest); err != nil {
		return "", "", false, false, fmt.Errorf("query poker seat user: %w", err)
	}

	lockedBuyIn := buyIn
	if houseVirtual || isFreeGame {
		lockedBuyIn = decimal.Zero
	} else {
		if err := m.walletService.LockStakeTx(ctx, tx, userID, buyIn, tableID); err != nil {
			return "", "", false, false, err
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO poker_table_seats (table_id, seat_index, user_id, locked_buy_in, stack, is_sitting_out, auto_top_up)
		VALUES ($1, $2, $3, $4, $5, FALSE, $6)
	`, tableID, seatIndex, userID, formatMoney(lockedBuyIn), formatMoney(buyIn), autoTopUp); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "poker_table_seats_table_id_user_id_key" {
				return "", "", false, false, ErrAlreadySeated
			}
			return "", "", false, false, ErrSeatOccupied
		}
		return "", "", false, false, fmt.Errorf("insert poker seat: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", false, false, fmt.Errorf("commit poker sit tx: %w", err)
	}
	return username, displayName, isBot, isTest, nil
}

func (m *Manager) rollbackOrphanedSeat(ctx context.Context, tableID int64, userID int64, locked decimal.Decimal) {
	if err := m.cashOutSeat(ctx, tableID, userID, locked, locked); err != nil {
		m.logger.Error("poker_rollback_orphaned_seat_failed", "table_id", tableID, "user_id", userID, "error", err)
	}
}

func (m *Manager) cashOutSeat(ctx context.Context, tableID int64, userID int64, finalStack decimal.Decimal, fallbackLocked decimal.Decimal) error {
	if m.pool == nil {
		return nil
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin poker stand tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var lockedStr string
	err = tx.QueryRow(ctx, `
		SELECT locked_buy_in::text
		FROM poker_table_seats
		WHERE table_id = $1 AND user_id = $2
		FOR UPDATE
	`, tableID, userID).Scan(&lockedStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotSeated
	}
	if err != nil {
		return fmt.Errorf("lock poker seat for stand: %w", err)
	}

	lockedBuyIn, err := decimal.NewFromString(lockedStr)
	if err != nil {
		lockedBuyIn = fallbackLocked
	}

	if _, err := tx.Exec(ctx, "DELETE FROM poker_table_seats WHERE table_id = $1 AND user_id = $2", tableID, userID); err != nil {
		return fmt.Errorf("delete poker seat: %w", err)
	}

	if lockedBuyIn.GreaterThan(decimal.Zero) {
		if err := m.walletService.ReleasePokerStackTx(ctx, tx, userID, lockedBuyIn, finalStack, tableID); err != nil {
			return err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit poker stand tx: %w", err)
	}
	return nil
}

func (m *Manager) persistRebuy(ctx context.Context, tableID int64, userID int64, amount decimal.Decimal, isFreeGame bool) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin poker rebuy tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		stackStr  string
		maxBuyStr string
	)
	err = tx.QueryRow(ctx, `
		SELECT pts.stack::text, pt.max_buy_in::text
		FROM poker_table_seats pts
		JOIN poker_tables pt ON pt.id = pts.table_id
		WHERE pts.table_id = $1 AND pts.user_id = $2
		FOR UPDATE OF pts
	`, tableID, userID).Scan(&stackStr, &maxBuyStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotSeated
	}
	if err != nil {
		return fmt.Errorf("lock poker seat for rebuy: %w", err)
	}

	curStack, err := decimal.NewFromString(stackStr)
	if err != nil {
		return fmt.Errorf("parse seat stack: %w", err)
	}
	maxBuyIn, err := decimal.NewFromString(maxBuyStr)
	if err != nil {
		return fmt.Errorf("parse max buy-in: %w", err)
	}
	if curStack.Add(amount).GreaterThan(maxBuyIn) {
		return ErrInvalidRebuy
	}

	if isFreeGame {
		if _, err := tx.Exec(ctx, `
			UPDATE poker_table_seats
			SET stack = stack + $1
			WHERE table_id = $2 AND user_id = $3
		`, formatMoney(amount), tableID, userID); err != nil {
			return fmt.Errorf("update free poker seat rebuy: %w", err)
		}
	} else {
		if err := m.walletService.LockStakeTx(ctx, tx, userID, amount, tableID); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE poker_table_seats
			SET locked_buy_in = locked_buy_in + $1,
			    stack = stack + $1
			WHERE table_id = $2 AND user_id = $3
		`, formatMoney(amount), tableID, userID); err != nil {
			return fmt.Errorf("update poker seat rebuy: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit poker rebuy tx: %w", err)
	}
	return nil
}

func (m *Manager) persistCompletedHand(ctx context.Context, ch *completedHand) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin poker hand tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	hasHuman := false
	hasBot := false
	hasTest := false
	playerIDs := make([]int64, 0, len(ch.players))
	for _, p := range ch.players {
		playerIDs = append(playerIDs, p.userID)
		if p.isBot {
			hasBot = true
		} else {
			hasHuman = true
		}
		if p.isTest {
			hasTest = true
		}
	}
	if !hasTest && len(playerIDs) > 0 {
		var dbHasTest bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = ANY($1) AND is_test = TRUE)`, playerIDs).Scan(&dbHasTest); err != nil {
			return fmt.Errorf("check poker hand test users: %w", err)
		}
		hasTest = dbHasTest
	}
	isBotOnly := !hasHuman

	rakeToStore := ch.rakeAmount
	if isBotOnly || ch.isFreeGame {
		rakeToStore = decimal.Zero
	}

	var handID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO poker_hands (table_id, hand_number, pot_total, rake_amount, is_bot_only, is_free_hand, is_test_hand, rng_seed_hash, summary_json)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id
	`, ch.tableID, ch.handNumber, formatMoney(ch.potTotal), formatMoney(rakeToStore), isBotOnly, ch.isFreeGame, hasTest, ch.rngSeedHash, ch.summaryJSON).Scan(&handID); err != nil {
		return fmt.Errorf("insert poker hand: %w", err)
	}

	settlementPlayers := make([]HandPlayerSettlement, 0, len(ch.players))
	for _, p := range ch.players {
		if _, err := tx.Exec(ctx, `
			INSERT INTO poker_hand_players (hand_id, user_id, bet_amount, payout_amount)
			VALUES ($1, $2, $3, $4)
		`, handID, p.userID, formatMoney(p.betAmount), formatMoney(p.payoutAmount)); err != nil {
			return fmt.Errorf("insert poker hand player: %w", err)
		}

		if _, err := tx.Exec(ctx, `
			UPDATE poker_table_seats
			SET stack = $1
			WHERE table_id = $2 AND user_id = $3
		`, formatMoney(p.stackAfter), ch.tableID, p.userID); err != nil {
			return fmt.Errorf("update poker seat stack: %w", err)
		}

		settlementPlayers = append(settlementPlayers, HandPlayerSettlement{
			UserID:       p.userID,
			IsBot:        p.isBot,
			BetAmount:    p.betAmount,
			PayoutAmount: p.payoutAmount,
		})
	}

	if !isBotOnly && !ch.isFreeGame && ch.rakeAmount.GreaterThan(decimal.Zero) {
		for _, p := range ch.players {
			if p.isBot || !p.betAmount.GreaterThan(decimal.Zero) {
				continue
			}
			if err := m.walletService.ReduceWagerTx(ctx, tx, p.userID, p.betAmount); err != nil {
				return fmt.Errorf("reduce wager for user %d: %w", p.userID, err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit poker hand tx: %w", err)
	}

	if hasHuman && hasBot && !hasTest && !ch.isFreeGame {
		m.mu.RLock()
		settler := m.houseHandSettler
		m.mu.RUnlock()
		if settler != nil {
			if settleErr := settler(ctx, ch.tableID, handID, settlementPlayers); settleErr != nil {
				m.logger.Error("poker_house_hand_settler_failed", "table_id", ch.tableID, "hand_id", handID, "error", settleErr)
			}
		}
	}
	return nil
}

func (m *Manager) restoreTableState(ctx context.Context, t *table) error {
	var lastHand int64
	if err := m.pool.QueryRow(ctx, "SELECT COALESCE(MAX(hand_number), 0) FROM poker_hands WHERE table_id = $1", t.cfg.ID).Scan(&lastHand); err != nil {
		return fmt.Errorf("query max hand_number for table %d: %w", t.cfg.ID, err)
	}

	rows, err := m.pool.Query(ctx, `
		SELECT pts.seat_index, pts.user_id, COALESCE(u.username, ''), COALESCE(u.display_name, ''),
		       u.is_bot, u.is_test, pts.locked_buy_in::text, pts.stack::text, pts.is_sitting_out, pts.auto_top_up
		FROM poker_table_seats pts
		JOIN users u ON u.id = pts.user_id
		WHERE pts.table_id = $1
		ORDER BY pts.seat_index ASC
	`, t.cfg.ID)
	if err != nil {
		return fmt.Errorf("restore poker seats for table %d: %w", t.cfg.ID, err)
	}
	defer rows.Close()

	t.mu.Lock()
	defer t.mu.Unlock()
	t.handNumber = lastHand
	for rows.Next() {
		var (
			seatIdx     int
			userID      int64
			username    string
			displayName string
			isBot       bool
			isTest      bool
			lockedStr   string
			stackStr    string
			sittingOut  bool
			autoTopUp   bool
		)
		if err := rows.Scan(&seatIdx, &userID, &username, &displayName, &isBot, &isTest, &lockedStr, &stackStr, &sittingOut, &autoTopUp); err != nil {
			return fmt.Errorf("scan restored poker seat: %w", err)
		}
		if seatIdx < 0 || seatIdx >= t.cfg.MaxSeats {
			continue
		}
		locked, err := decimal.NewFromString(lockedStr)
		if err != nil {
			return fmt.Errorf("parse restored locked_buy_in: %w", err)
		}
		stack, err := decimal.NewFromString(stackStr)
		if err != nil {
			return fmt.Errorf("parse restored stack: %w", err)
		}
		t.seats[seatIdx] = &seatState{
			index:             seatIdx,
			userID:            userID,
			username:          username,
			displayName:       displayName,
			isBot:             isBot,
			isTest:            isTest,
			lockedBuyIn:       locked,
			stack:             stack,
			isSittingOut:      sittingOut,
			autoTopUp:         autoTopUp,
			timeBankRemaining: time.Duration(t.cfg.TimeBankSeconds) * time.Second,
		}
	}
	return rows.Err()
}

func (m *Manager) verifyBotUser(ctx context.Context, userID int64) error {
	var isBot bool
	err := m.pool.QueryRow(ctx, "SELECT is_bot FROM users WHERE id = $1", userID).Scan(&isBot)
	if errors.Is(err, pgx.ErrNoRows) || !isBot {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("verify poker bot user: %w", err)
	}
	return nil
}

func (m *Manager) snapshotViewsLocked(t *table) ([]int64, map[int64]TableView) {
	recipients := t.recipientIDsLocked()
	views := make(map[int64]TableView, len(recipients))
	for _, uid := range recipients {
		views[uid] = t.stateForPlayerLocked(uid)
	}
	return recipients, views
}

func (m *Manager) broadcastViews(tableID int64, recipients []int64, views map[int64]TableView) {
	broadcaster := m.getBroadcaster()
	if broadcaster == nil {
		return
	}
	for _, uid := range recipients {
		broadcaster.SendToUser(uid, StateMessage{
			Type:    "poker_state",
			TableID: tableID,
			State:   views[uid],
		})
	}
}

func (m *Manager) sendState(userID int64, tableID int64, view TableView) {
	broadcaster := m.getBroadcaster()
	if broadcaster == nil {
		return
	}
	broadcaster.SendToUser(userID, StateMessage{
		Type:    "poker_state",
		TableID: tableID,
		State:   view,
	})
}

func (m *Manager) notifyPokerTurn(tableID int64, seatUserID int64, state TableView) {
	if seatUserID <= 0 {
		return
	}
	m.mu.RLock()
	devCB := m.onPokerTurn
	houseCB := m.onHousePokerTurn
	m.mu.RUnlock()
	if houseCB != nil {
		houseCB(tableID, seatUserID, state)
	}
	if m.cfg.AppEnv == config.EnvDev && devCB != nil {
		devCB(tableID, seatUserID, state)
	}
}

func (m *Manager) notifyPokerHandFinished(tableID int64, state TableView) {
	m.mu.RLock()
	devCB := m.onPokerHandFinished
	houseCB := m.onHousePokerHandFinished
	m.mu.RUnlock()
	if houseCB != nil {
		houseCB(tableID, state)
	}
	if m.cfg.AppEnv == config.EnvDev && devCB != nil {
		devCB(tableID, state)
	}
}

func (m *Manager) getBroadcaster() Broadcaster {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.broadcaster
}

func (m *Manager) getTable(tableID int64) *table {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tables[tableID]
}

func canResizeSeatsLocked(t *table, newMax int) bool {
	if newMax >= len(t.seats) {
		return true
	}
	for i := newMax; i < len(t.seats); i++ {
		if t.seats[i] != nil {
			return false
		}
	}
	return true
}

func scanTableConfig(scanner interface{ Scan(dest ...any) error }) (TableConfig, error) {
	var (
		cfg     TableConfig
		sbStr   string
		bbStr   string
		minStr  string
		maxStr  string
		rakeStr string
		capStr  string
	)
	if err := scanner.Scan(
		&cfg.ID,
		&cfg.Name,
		&cfg.MaxSeats,
		&sbStr,
		&bbStr,
		&minStr,
		&maxStr,
		&rakeStr,
		&capStr,
		&cfg.TurnSeconds,
		&cfg.TimeBankSeconds,
		&cfg.IsActive,
		&cfg.IsFreeGame,
	); err != nil {
		return TableConfig{}, err
	}

	var err error
	if cfg.SmallBlind, err = decimal.NewFromString(sbStr); err != nil {
		return TableConfig{}, err
	}
	if cfg.BigBlind, err = decimal.NewFromString(bbStr); err != nil {
		return TableConfig{}, err
	}
	if cfg.MinBuyIn, err = decimal.NewFromString(minStr); err != nil {
		return TableConfig{}, err
	}
	if cfg.MaxBuyIn, err = decimal.NewFromString(maxStr); err != nil {
		return TableConfig{}, err
	}
	if cfg.RakePct, err = decimal.NewFromString(rakeStr); err != nil {
		return TableConfig{}, err
	}
	if cfg.RakeCap, err = decimal.NewFromString(capStr); err != nil {
		return TableConfig{}, err
	}
	return cfg, nil
}

func hasSameSeatIPLocked(t *table, normIP string) bool {
	if normIP == "" {
		return false
	}
	for _, s := range t.seats {
		if s != nil && !s.isBot && s.clientIP != "" && s.clientIP == normIP {
			return true
		}
	}
	return false
}

func normalizePokerIP(raw string) string {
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
