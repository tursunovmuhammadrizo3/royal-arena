package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/tournament"
	"pvp-platform/backend/internal/wallet"
)

const (
	moneyScale int32 = 9
	pctScale   int32 = 2

	defaultTurnSeconds = 20
	defaultTimeBankSec = 30
	minTurnSeconds     = 5
	maxTurnSeconds     = 120
	maxTimeBankSeconds = 300
	maxPokerNameRunes  = 64
	maxTournamentRunes   = 128
	minRejectReasonRunes = 3
	maxRejectReasonLen   = 500
	resetConfirmPhrase   = "RESET_CLUB"
	telemetryTimeout     = 5 * time.Second
	payoutTimeout        = 30 * time.Second
)

var (
	ErrInvalidSetting           = errors.New("invalid setting key or value")
	ErrInvalidGameUpdate        = errors.New("invalid game configuration")
	ErrMinStake                 = errors.New("Minimal stavka 0.1 TON")
	ErrGameNotFound             = errors.New("game not found")
	ErrGameInactive             = errors.New("game is inactive or not found")
	ErrInvalidTournament        = errors.New("invalid tournament parameters")
	ErrInvalidPokerTable        = errors.New("invalid poker table parameters")
	ErrPokerTableNotFound       = errors.New("poker table not found")
	ErrPokerTableNameExists     = errors.New("poker table name already exists")
	ErrPokerTableResizeConflict = errors.New("cannot reduce max_seats while players occupy higher seats")
	ErrUserNotFound             = errors.New("user not found")
	ErrCannotBlockSelf          = errors.New("cannot block your own admin account")
	ErrInvalidStatusFilter      = errors.New("invalid withdrawal status filter")
	ErrInvalidRejectReason      = errors.New("Rad etish sababi kamida 3 ta belgidan iborat bo'lishi kerak")
	ErrInvalidUserType          = errors.New("invalid user_type filter")
	ErrInvalidResetConfirmation = errors.New("tasdiqlash matni RESET_CLUB bo'lishi kerak")
	ErrInsufficientHotWallet    = errors.New("Hot hamyonda mablag' yetarli emas")
	ErrHotWalletUnavailable     = errors.New("Hot hamyon sozlanmagan")
	ErrWithdrawalBroadcast      = errors.New("TON tranzaksiyasini yuborishda xatolik yuz berdi")

	decimalHundred = decimal.NewFromInt(100)
	gasReserve     = decimal.RequireFromString("0.050000000")
	maxMoneyAmount = decimal.RequireFromString("99999999999.999999999")
	defaultRakePct = decimal.RequireFromString("5.00")
	defaultRakeCap = decimal.RequireFromString("0.50")

	allowedSettingKeys = []string{
		"min_deposit",
		"min_withdraw",
		"min_stake_ton",
		"human_matchmaking_wait_min_sec",
		"human_matchmaking_wait_max_sec",
		"referral_pct",
		"cashback_pct",
		"auto_withdraw_limit",
		"hot_wallet_max_balance",
		"bots_enabled",
		"bots_target_online",
		"bots_min_online_night",
		"bots_max_online_peak",
		"bots_giveback_share_pct",
		"bots_max_single_giveback_share_pct",
		"bots_max_giveback_per_user_24h",
		"bots_bootstrap_max_stake",
		"bots_max_1v1_stake",
		"bots_max_poker_bb",
		"bots_ambient_live_matches",
		"bots_shark_max_apex_wins",
		"bots_shark_max_net_profit",
		"free_daily_games_limit",
		"story_share_min_poker_win_ton",
	}

	pctSettingKeys = []string{
		"referral_pct",
		"cashback_pct",
		"bots_giveback_share_pct",
		"bots_max_single_giveback_share_pct",
	}

	intSettingKeys = []string{
		"human_matchmaking_wait_min_sec",
		"human_matchmaking_wait_max_sec",
		"bots_target_online",
		"bots_min_online_night",
		"bots_max_online_peak",
		"bots_max_giveback_per_user_24h",
		"bots_ambient_live_matches",
		"bots_shark_max_apex_wins",
		"free_daily_games_limit",
	}

	allowedWithdrawStatuses = []string{
		"pending",
		"queued",
		"sending",
		"manual_review",
		"completed",
		"rejected",
	}

	likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
)

type PokerTableReloader interface {
	ReloadTable(ctx context.Context, tableID int64) error
}

type WalletTelemetry interface {
	HotWalletBalance(ctx context.Context) (decimal.Decimal, error)
	HotWalletAddress() string
	ColdWalletAddress() string
}

type WithdrawalPayoutSender interface {
	GetWalletBalance(ctx context.Context) (decimal.Decimal, error)
	SendTON(ctx context.Context, destination string, amount decimal.Decimal, comment string) (string, error)
}

type BotSyncer interface {
	SyncBots(ctx context.Context) (int, error)
}

type BotHealthSnapshot struct {
	SchedulerAlive          bool
	LastSchedulerTickAt     *time.Time
	LastBotMoveAt           *time.Time
	MovesLast5m             int
	WatchdogRecoveriesToday int
}

type BotRecoveryResult struct {
	CleanedMatches       int `json:"cleaned_matches"`
	RecoveredPokerTables int `json:"recovered_poker_tables"`
	ActiveTablesAfter    int `json:"active_tables_after"`
}

type BotRuntimeController interface {
	HealthSnapshot() BotHealthSnapshot
	RecoverNow(ctx context.Context) (BotRecoveryResult, error)
}

type SystemResetController interface {
	PauseAndClearRuntime()
	ResumeAfterReset()
}

type ResetSystemDataInput struct {
	Confirm           string `json:"confirm"`
	ResetRealBalances bool   `json:"reset_real_balances"`
}

type ResetSystemDataResult struct {
	Reset             bool `json:"reset"`
	ResetRealBalances bool `json:"reset_real_balances"`
}

type Service struct {
	pool              *pgxpool.Pool
	walletService     *wallet.Service
	tournamentService *tournament.Service
	pokerReloader     PokerTableReloader
	walletTelemetry   WalletTelemetry
	withdrawalSender  WithdrawalPayoutSender
	botSyncer         BotSyncer
	botRuntime        BotRuntimeController
	resetController   SystemResetController
	appEnv            string
	logger            *slog.Logger
}

type DashboardStats struct {
	TotalUsers               int64  `json:"total_users"`
	TotalDeposits            string `json:"total_deposits"`
	TotalWithdrawals         string `json:"total_withdrawals"`
	TotalCommissionRevenue   string `json:"total_commission_revenue"`
	PlatformCommission       string `json:"platform_commission"`
	LockedHouseProfit        string `json:"locked_house_profit"`
	AvailableGivebackPool    string `json:"available_giveback_pool"`
	ReservedGivebackPool     string `json:"reserved_giveback_pool"`
	RecoveryDebt             string `json:"recovery_debt"`
	ActiveMatches            int64  `json:"active_matches"`
	ActivePokerPlayers       int64  `json:"active_poker_players"`
	PendingManualWithdrawals int64  `json:"pending_manual_withdrawals"`
	HotWalletBalance         string `json:"hot_wallet_balance"`
	HotWalletAddress         string `json:"hot_wallet_address"`
	ColdWalletAddress        string `json:"cold_wallet_address"`
}

type AdminPokerTable struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	MaxSeats        int       `json:"max_seats"`
	SmallBlind      string    `json:"small_blind"`
	BigBlind        string    `json:"big_blind"`
	MinBuyIn        string    `json:"min_buy_in"`
	MaxBuyIn        string    `json:"max_buy_in"`
	RakePct         string    `json:"rake_pct"`
	RakeCap         string    `json:"rake_cap"`
	TurnSeconds     int       `json:"turn_seconds"`
	TimeBankSeconds int       `json:"time_bank_seconds"`
	IsActive        bool      `json:"is_active"`
	OccupiedSeats   int       `json:"occupied_seats"`
	ActivePlayers   int       `json:"active_players"`
	HandCount       int64     `json:"hand_count"`
	RakeEarned      string    `json:"rake_earned"`
	CreatedAt       time.Time `json:"created_at"`
}

type CreatePokerTableInput struct {
	Name            string           `json:"name"`
	MaxSeats        int              `json:"max_seats"`
	SmallBlind      *decimal.Decimal `json:"small_blind"`
	BigBlind        *decimal.Decimal `json:"big_blind"`
	MinBuyIn        *decimal.Decimal `json:"min_buy_in"`
	MaxBuyIn        *decimal.Decimal `json:"max_buy_in"`
	RakePct         *decimal.Decimal `json:"rake_pct"`
	RakeCap         *decimal.Decimal `json:"rake_cap"`
	TurnSeconds     *int             `json:"turn_seconds"`
	TimeBankSeconds *int             `json:"time_bank_seconds"`
	IsActive        *bool            `json:"is_active"`
}

type UpdatePokerTableInput struct {
	Name            *string          `json:"name"`
	MaxSeats        *int             `json:"max_seats"`
	SmallBlind      *decimal.Decimal `json:"small_blind"`
	BigBlind        *decimal.Decimal `json:"big_blind"`
	MinBuyIn        *decimal.Decimal `json:"min_buy_in"`
	MaxBuyIn        *decimal.Decimal `json:"max_buy_in"`
	RakePct         *decimal.Decimal `json:"rake_pct"`
	RakeCap         *decimal.Decimal `json:"rake_cap"`
	TurnSeconds     *int             `json:"turn_seconds"`
	TimeBankSeconds *int             `json:"time_bank_seconds"`
	IsActive        *bool            `json:"is_active"`
}

type pokerTableParams struct {
	name            string
	maxSeats        int
	smallBlind      decimal.Decimal
	bigBlind        decimal.Decimal
	minBuyIn        decimal.Decimal
	maxBuyIn        decimal.Decimal
	rakePct         decimal.Decimal
	rakeCap         decimal.Decimal
	turnSeconds     int
	timeBankSeconds int
	isActive        bool
}

type GameConfig struct {
	ID            int16  `json:"id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	CommissionPct string `json:"commission_pct"`
	MinStake      string `json:"min_stake"`
	MaxStake      string `json:"max_stake"`
	IsActive      bool   `json:"is_active"`
}

type UpdateGameInput struct {
	IsActive      *bool   `json:"is_active"`
	CommissionPct *string `json:"commission_pct"`
	MinStake      *string `json:"min_stake"`
	MaxStake      *string `json:"max_stake"`
}

type CreateTournamentInput struct {
	GameCode   string    `json:"game_code"`
	Title      string    `json:"title"`
	EntryFee   string    `json:"entry_fee"`
	MaxPlayers int       `json:"max_players"`
	StartsAt   time.Time `json:"starts_at"`
}

type AdminUserRow struct {
	ID             int64     `json:"id"`
	Username       string    `json:"username"`
	Role           string    `json:"role"`
	IsBlocked      bool      `json:"is_blocked"`
	IsTest         bool      `json:"is_test"`
	ReferrerID     *int64    `json:"referrer_id,omitempty"`
	TelegramID     string    `json:"telegram_id,omitempty"`
	Email          string    `json:"email,omitempty"`
	Balance        string    `json:"balance"`
	LockedBalance  string    `json:"locked_balance"`
	WagerRemaining string    `json:"wager_remaining"`
	CreatedAt      time.Time `json:"created_at"`
}

type UsersPage struct {
	Items  []AdminUserRow `json:"items"`
	Total  int64          `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

type AdjustUserBalanceInput struct {
	Amount   decimal.Decimal `json:"amount"`
	Type     string          `json:"type"`
	AddWager bool            `json:"add_wager"`
	Note     string          `json:"note"`
}

type WithdrawalRow struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"user_id"`
	Username        string    `json:"username"`
	IsTest          bool      `json:"is_test"`
	Direction       string    `json:"direction"`
	TxHash          string    `json:"tx_hash,omitempty"`
	WalletAddress   string    `json:"wallet_address"`
	Memo            string    `json:"memo,omitempty"`
	Amount          string    `json:"amount"`
	Status          string    `json:"status"`
	ErrorMessage    string    `json:"error_message,omitempty"`
	RejectionReason string    `json:"rejection_reason,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type ApproveWithdrawalResult struct {
	TransferID int64  `json:"transfer_id"`
	Status     string `json:"status"`
	TxHash     string `json:"tx_hash"`
}

func NewService(pool *pgxpool.Pool, walletService *wallet.Service, tournamentService *tournament.Service) *Service {
	return &Service{
		pool:              pool,
		walletService:     walletService,
		tournamentService: tournamentService,
		logger:            slog.Default(),
	}
}

func (s *Service) SetAppEnv(appEnv string) {
	s.appEnv = strings.ToLower(strings.TrimSpace(appEnv))
}

func (s *Service) SetPokerReloader(reloader PokerTableReloader) {
	s.pokerReloader = reloader
}

func (s *Service) SetWalletTelemetry(telemetry WalletTelemetry) {
	s.walletTelemetry = telemetry
}

func (s *Service) SetWithdrawalSender(sender WithdrawalPayoutSender) {
	s.withdrawalSender = sender
}

func (s *Service) SetBotSyncer(syncer BotSyncer) {
	s.botSyncer = syncer
}

func (s *Service) SetBotRuntime(runtime BotRuntimeController) {
	s.botRuntime = runtime
}

func (s *Service) SetResetController(controller SystemResetController) {
	s.resetController = controller
}

func (s *Service) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

func (s *Service) GetDashboard(ctx context.Context) (DashboardStats, error) {
	var (
		stats          DashboardStats
		depositsStr    string
		withdrawalsStr string
		commissionStr  string
		rakeStr        string
		houseProfitStr string
		givebackStr    string
		reservedStr    string
		debtStr        string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM users WHERE is_bot = FALSE AND is_test = FALSE),
			(SELECT COALESCE(SUM(ct.amount), 0)::text FROM crypto_transfers ct JOIN users u ON u.id = ct.user_id WHERE ct.direction = 'in' AND ct.status = 'confirmed' AND u.is_bot = FALSE AND u.is_test = FALSE),
			(SELECT COALESCE(SUM(ct.amount), 0)::text FROM crypto_transfers ct JOIN users u ON u.id = ct.user_id WHERE ct.direction = 'withdraw' AND ct.status = 'completed' AND u.is_bot = FALSE AND u.is_test = FALSE),
			(SELECT COALESCE(SUM(t.amount), 0)::text FROM transactions t JOIN users u ON u.id = t.user_id LEFT JOIN matches m ON m.id = t.reference_id WHERE t.type = 'commission' AND t.status = 'completed' AND u.is_bot = FALSE AND u.is_test = FALSE AND COALESCE(m.is_test_match, FALSE) = FALSE),
			(SELECT COALESCE(SUM(rake_amount), 0)::text FROM poker_hands WHERE is_bot_only = FALSE AND is_free_hand = FALSE AND is_test_hand = FALSE),
			(SELECT COUNT(*) FROM matches WHERE status = 'active' AND is_bot_only = FALSE AND is_free_game = FALSE AND is_test_match = FALSE),
			(SELECT COUNT(*) FROM poker_table_seats pts JOIN poker_tables pt ON pt.id = pts.table_id JOIN users u ON u.id = pts.user_id WHERE pt.is_free_game = FALSE AND u.is_bot = FALSE AND u.is_test = FALSE),
			(SELECT COUNT(*) FROM crypto_transfers ct JOIN users u ON u.id = ct.user_id WHERE ct.direction = 'withdraw' AND ct.status = 'manual_review' AND u.is_bot = FALSE AND u.is_test = FALSE),
			COALESCE((SELECT locked_house_profit::text FROM bot_pool_state WHERE id = 1), '0'),
			COALESCE((SELECT available_giveback_pool::text FROM bot_pool_state WHERE id = 1), '0'),
			COALESCE((SELECT reserved_giveback_pool::text FROM bot_pool_state WHERE id = 1), '0'),
			COALESCE((SELECT recovery_debt::text FROM bot_pool_state WHERE id = 1), '0')
	`).Scan(
		&stats.TotalUsers,
		&depositsStr,
		&withdrawalsStr,
		&commissionStr,
		&rakeStr,
		&stats.ActiveMatches,
		&stats.ActivePokerPlayers,
		&stats.PendingManualWithdrawals,
		&houseProfitStr,
		&givebackStr,
		&reservedStr,
		&debtStr,
	)
	if err != nil {
		return DashboardStats{}, fmt.Errorf("query dashboard stats: %w", err)
	}

	deposits, err := parseDecimalValue(depositsStr)
	if err != nil {
		return DashboardStats{}, err
	}
	withdrawals, err := parseDecimalValue(withdrawalsStr)
	if err != nil {
		return DashboardStats{}, err
	}
	matchCommission, err := parseDecimalValue(commissionStr)
	if err != nil {
		return DashboardStats{}, err
	}
	pokerRake, err := parseDecimalValue(rakeStr)
	if err != nil {
		return DashboardStats{}, err
	}
	houseProfit, err := parseDecimalValue(houseProfitStr)
	if err != nil {
		return DashboardStats{}, err
	}
	givebackPool, err := parseDecimalValue(givebackStr)
	if err != nil {
		return DashboardStats{}, err
	}
	reservedPool, err := parseDecimalValue(reservedStr)
	if err != nil {
		return DashboardStats{}, err
	}
	recoveryDebt, err := parseDecimalValue(debtStr)
	if err != nil {
		return DashboardStats{}, err
	}

	totalRevenue := matchCommission.Add(pokerRake)
	stats.TotalDeposits = deposits.StringFixed(moneyScale)
	stats.TotalWithdrawals = withdrawals.StringFixed(moneyScale)
	stats.TotalCommissionRevenue = totalRevenue.StringFixed(moneyScale)
	stats.PlatformCommission = stats.TotalCommissionRevenue
	stats.LockedHouseProfit = houseProfit.StringFixed(moneyScale)
	stats.AvailableGivebackPool = givebackPool.StringFixed(moneyScale)
	stats.ReservedGivebackPool = reservedPool.StringFixed(moneyScale)
	stats.RecoveryDebt = recoveryDebt.StringFixed(moneyScale)

	hotBalance := decimal.Zero
	if s.walletTelemetry != nil {
		stats.HotWalletAddress = s.walletTelemetry.HotWalletAddress()
		stats.ColdWalletAddress = s.walletTelemetry.ColdWalletAddress()

		balCtx, cancel := context.WithTimeout(ctx, telemetryTimeout)
		bal, balErr := s.walletTelemetry.HotWalletBalance(balCtx)
		cancel()
		if balErr != nil {
			s.logger.Warn("admin_hot_wallet_balance_failed", "error", balErr)
		} else {
			hotBalance = bal
		}
	}
	stats.HotWalletBalance = hotBalance.StringFixed(moneyScale)
	return stats, nil
}

const pokerTableSelectQuery = `
	SELECT pt.id, pt.name, pt.max_seats,
	       pt.small_blind::text, pt.big_blind::text,
	       pt.min_buy_in::text, pt.max_buy_in::text,
	       pt.rake_pct::text, pt.rake_cap::text,
	       pt.turn_seconds, pt.time_bank_seconds, pt.is_active,
	       COALESCE(s.occupied_seats, 0),
	       COALESCE(s.active_players, 0),
	       COALESCE(h.hand_count, 0),
	       COALESCE(h.rake_earned, 0)::text,
	       pt.created_at
	FROM poker_tables pt
	LEFT JOIN (
		SELECT table_id,
		       COUNT(*) AS occupied_seats,
		       COUNT(*) FILTER (WHERE is_sitting_out = FALSE AND stack > 0) AS active_players
		FROM poker_table_seats
		GROUP BY table_id
	) s ON s.table_id = pt.id
	LEFT JOIN (
		SELECT table_id,
		       COUNT(*) AS hand_count,
		       COALESCE(SUM(rake_amount), 0) AS rake_earned
		FROM poker_hands
		WHERE is_bot_only = FALSE AND is_free_hand = FALSE AND is_test_hand = FALSE
		GROUP BY table_id
	) h ON h.table_id = pt.id
`

func (s *Service) ListPokerTables(ctx context.Context) ([]AdminPokerTable, error) {
	rows, err := s.pool.Query(ctx, pokerTableSelectQuery+" ORDER BY pt.id ASC")
	if err != nil {
		return nil, fmt.Errorf("list poker tables: %w", err)
	}
	defer rows.Close()

	items := make([]AdminPokerTable, 0)
	for rows.Next() {
		item, err := scanAdminPokerTable(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate poker tables: %w", err)
	}
	return items, nil
}

func (s *Service) GetPokerTable(ctx context.Context, tableID int64) (AdminPokerTable, error) {
	row := s.pool.QueryRow(ctx, pokerTableSelectQuery+" WHERE pt.id = $1", tableID)
	item, err := scanAdminPokerTable(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminPokerTable{}, ErrPokerTableNotFound
	}
	if err != nil {
		return AdminPokerTable{}, fmt.Errorf("get poker table %d: %w", tableID, err)
	}
	return item, nil
}

func (s *Service) CreatePokerTable(ctx context.Context, input CreatePokerTableInput) (AdminPokerTable, error) {
	params, err := buildCreatePokerTableParams(input)
	if err != nil {
		return AdminPokerTable{}, err
	}

	var tableID int64
	err = s.pool.QueryRow(ctx, `
		INSERT INTO poker_tables (
			name, max_seats, small_blind, big_blind,
			min_buy_in, max_buy_in, rake_pct, rake_cap,
			turn_seconds, time_bank_seconds, is_active
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id
	`,
		params.name,
		params.maxSeats,
		params.smallBlind.StringFixed(moneyScale),
		params.bigBlind.StringFixed(moneyScale),
		params.minBuyIn.StringFixed(moneyScale),
		params.maxBuyIn.StringFixed(moneyScale),
		params.rakePct.StringFixed(pctScale),
		params.rakeCap.StringFixed(moneyScale),
		params.turnSeconds,
		params.timeBankSeconds,
		params.isActive,
	).Scan(&tableID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return AdminPokerTable{}, ErrPokerTableNameExists
		}
		return AdminPokerTable{}, fmt.Errorf("insert poker table: %w", err)
	}

	if s.pokerReloader != nil {
		if err := s.pokerReloader.ReloadTable(ctx, tableID); err != nil {
			return AdminPokerTable{}, fmt.Errorf("reload created poker table %d: %w", tableID, err)
		}
	}

	return s.GetPokerTable(ctx, tableID)
}

func (s *Service) UpdatePokerTable(ctx context.Context, tableID int64, input UpdatePokerTableInput) (AdminPokerTable, error) {
	if isEmptyPokerTableUpdate(input) {
		return AdminPokerTable{}, ErrInvalidPokerTable
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminPokerTable{}, fmt.Errorf("begin update poker table tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		params pokerTableParams
		sbStr  string
		bbStr  string
		minStr string
		maxStr string
		pctStr string
		capStr string
	)
	err = tx.QueryRow(ctx, `
		SELECT name, max_seats, small_blind::text, big_blind::text,
		       min_buy_in::text, max_buy_in::text, rake_pct::text, rake_cap::text,
		       turn_seconds, time_bank_seconds, is_active
		FROM poker_tables
		WHERE id = $1
		FOR UPDATE
	`, tableID).Scan(
		&params.name,
		&params.maxSeats,
		&sbStr,
		&bbStr,
		&minStr,
		&maxStr,
		&pctStr,
		&capStr,
		&params.turnSeconds,
		&params.timeBankSeconds,
		&params.isActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminPokerTable{}, ErrPokerTableNotFound
	}
	if err != nil {
		return AdminPokerTable{}, fmt.Errorf("lock poker table: %w", err)
	}

	currentMaxSeats := params.maxSeats
	if params.smallBlind, err = parseDecimalValue(sbStr); err != nil {
		return AdminPokerTable{}, err
	}
	if params.bigBlind, err = parseDecimalValue(bbStr); err != nil {
		return AdminPokerTable{}, err
	}
	if params.minBuyIn, err = parseDecimalValue(minStr); err != nil {
		return AdminPokerTable{}, err
	}
	if params.maxBuyIn, err = parseDecimalValue(maxStr); err != nil {
		return AdminPokerTable{}, err
	}
	if params.rakePct, err = parseDecimalValue(pctStr); err != nil {
		return AdminPokerTable{}, err
	}
	if params.rakeCap, err = parseDecimalValue(capStr); err != nil {
		return AdminPokerTable{}, err
	}

	applyPokerTableUpdate(&params, input)
	if err := validatePokerTableParams(params); err != nil {
		return AdminPokerTable{}, err
	}

	if params.maxSeats < currentMaxSeats {
		var hasHigherSeat bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM poker_table_seats
				WHERE table_id = $1 AND seat_index >= $2
			)
		`, tableID, params.maxSeats).Scan(&hasHigherSeat); err != nil {
			return AdminPokerTable{}, fmt.Errorf("check poker seats for resize: %w", err)
		}
		if hasHigherSeat {
			return AdminPokerTable{}, ErrPokerTableResizeConflict
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE poker_tables
		SET name = $1,
		    max_seats = $2,
		    small_blind = $3,
		    big_blind = $4,
		    min_buy_in = $5,
		    max_buy_in = $6,
		    rake_pct = $7,
		    rake_cap = $8,
		    turn_seconds = $9,
		    time_bank_seconds = $10,
		    is_active = $11
		WHERE id = $12
	`,
		params.name,
		params.maxSeats,
		params.smallBlind.StringFixed(moneyScale),
		params.bigBlind.StringFixed(moneyScale),
		params.minBuyIn.StringFixed(moneyScale),
		params.maxBuyIn.StringFixed(moneyScale),
		params.rakePct.StringFixed(pctScale),
		params.rakeCap.StringFixed(moneyScale),
		params.turnSeconds,
		params.timeBankSeconds,
		params.isActive,
		tableID,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return AdminPokerTable{}, ErrPokerTableNameExists
		}
		return AdminPokerTable{}, fmt.Errorf("update poker table: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AdminPokerTable{}, fmt.Errorf("commit update poker table tx: %w", err)
	}

	if s.pokerReloader != nil {
		if err := s.pokerReloader.ReloadTable(ctx, tableID); err != nil {
			return AdminPokerTable{}, fmt.Errorf("reload updated poker table %d: %w", tableID, err)
		}
	}

	return s.GetPokerTable(ctx, tableID)
}

func (s *Service) GetSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, "SELECT key, value FROM system_settings WHERE key = ANY($1) ORDER BY key ASC", allowedSettingKeys)
	if err != nil {
		return nil, fmt.Errorf("query settings: %w", err)
	}
	defer rows.Close()

	settings := make(map[string]string, len(allowedSettingKeys))
	for rows.Next() {
		var key string
		var value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("scan setting: %w", err)
		}
		settings[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate settings: %w", err)
	}
	return settings, nil
}

func (s *Service) UpdateSettings(ctx context.Context, updates map[string]string) (map[string]string, error) {
	if len(updates) == 0 {
		return nil, ErrInvalidSetting
	}

	validated := make(map[string]string, len(updates))
	sortedKeys := make([]string, 0, len(updates))
	for key, rawVal := range updates {
		trimmedKey := strings.TrimSpace(key)
		normalizedVal, err := validateSettingValue(trimmedKey, rawVal)
		if err != nil {
			return nil, err
		}
		if _, exists := validated[trimmedKey]; !exists {
			sortedKeys = append(sortedKeys, trimmedKey)
		}
		validated[trimmedKey] = normalizedVal
	}
	slices.Sort(sortedKeys)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin update settings tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	for _, key := range sortedKeys {
		val := validated[key]
		if _, err := tx.Exec(ctx, `
			INSERT INTO system_settings (key, value, updated_at)
			VALUES ($1, $2, NOW())
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
		`, key, val); err != nil {
			return nil, fmt.Errorf("upsert setting %s: %w", key, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit update settings tx: %w", err)
	}

	return s.GetSettings(ctx)
}

func (s *Service) ListGames(ctx context.Context) ([]GameConfig, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, commission_pct::text, min_stake::text, max_stake::text, is_active
		FROM games
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list games: %w", err)
	}
	defer rows.Close()

	games := make([]GameConfig, 0)
	for rows.Next() {
		item, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		games = append(games, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate games: %w", err)
	}
	return games, nil
}

func (s *Service) UpdateGame(ctx context.Context, gameID int16, input UpdateGameInput) (GameConfig, error) {
	if input.IsActive == nil && input.CommissionPct == nil && input.MinStake == nil && input.MaxStake == nil {
		return GameConfig{}, ErrInvalidGameUpdate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GameConfig{}, fmt.Errorf("begin update game tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		game          GameConfig
		commissionStr string
		minStr        string
		maxStr        string
	)
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, commission_pct::text, min_stake::text, max_stake::text, is_active
		FROM games
		WHERE id = $1
		FOR UPDATE
	`, gameID).Scan(&game.ID, &game.Code, &game.Name, &commissionStr, &minStr, &maxStr, &game.IsActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return GameConfig{}, ErrGameNotFound
	}
	if err != nil {
		return GameConfig{}, fmt.Errorf("lock game: %w", err)
	}

	commissionPct, err := parseDecimalValue(commissionStr)
	if err != nil {
		return GameConfig{}, err
	}
	minStake, err := parseDecimalValue(minStr)
	if err != nil {
		return GameConfig{}, err
	}
	maxStake, err := parseDecimalValue(maxStr)
	if err != nil {
		return GameConfig{}, err
	}

	if input.IsActive != nil {
		game.IsActive = *input.IsActive
	}
	if input.CommissionPct != nil {
		parsed, ok := parsePctString(*input.CommissionPct)
		if !ok {
			return GameConfig{}, ErrInvalidGameUpdate
		}
		commissionPct = parsed
	}
	if input.MinStake != nil {
		parsed, ok := parsePositiveMoneyString(*input.MinStake)
		if !ok {
			return GameConfig{}, ErrInvalidGameUpdate
		}
		if parsed.LessThan(db.HardMinStakeTON) {
			return GameConfig{}, ErrMinStake
		}
		minStake = parsed
	}
	if input.MaxStake != nil {
		parsed, ok := parsePositiveMoneyString(*input.MaxStake)
		if !ok {
			return GameConfig{}, ErrInvalidGameUpdate
		}
		maxStake = parsed
	}
	if maxStake.LessThan(minStake) {
		return GameConfig{}, ErrInvalidGameUpdate
	}

	if _, err := tx.Exec(ctx, `
		UPDATE games
		SET is_active = $1, commission_pct = $2, min_stake = $3, max_stake = $4
		WHERE id = $5
	`, game.IsActive, commissionPct.StringFixed(pctScale), minStake.StringFixed(moneyScale), maxStake.StringFixed(moneyScale), game.ID); err != nil {
		return GameConfig{}, fmt.Errorf("update game: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return GameConfig{}, fmt.Errorf("commit update game tx: %w", err)
	}

	game.CommissionPct = commissionPct.StringFixed(pctScale)
	game.MinStake = minStake.StringFixed(moneyScale)
	game.MaxStake = maxStake.StringFixed(moneyScale)
	return game, nil
}

func (s *Service) CreateTournament(ctx context.Context, input CreateTournamentInput) (tournament.Tournament, error) {
	gameCode := strings.ToLower(strings.TrimSpace(input.GameCode))
	title := strings.TrimSpace(input.Title)
	if gameCode == "" || title == "" || utf8.RuneCountInString(title) > maxTournamentRunes {
		return tournament.Tournament{}, ErrInvalidTournament
	}
	if input.MaxPlayers < 2 || input.MaxPlayers > 256 {
		return tournament.Tournament{}, ErrInvalidTournament
	}
	if !input.StartsAt.After(time.Now()) {
		return tournament.Tournament{}, ErrInvalidTournament
	}

	entryFee, ok := parseNonNegativeMoneyString(input.EntryFee)
	if !ok {
		return tournament.Tournament{}, ErrInvalidTournament
	}

	var gameID int16
	err := s.pool.QueryRow(ctx, "SELECT id FROM games WHERE code = $1 AND is_active = TRUE", gameCode).Scan(&gameID)
	if errors.Is(err, pgx.ErrNoRows) {
		return tournament.Tournament{}, ErrGameInactive
	}
	if err != nil {
		return tournament.Tournament{}, fmt.Errorf("query game for tournament: %w", err)
	}

	var tournamentID int64
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO tournaments (game_id, title, entry_fee, prize_pool, max_players, status, starts_at, bracket_data)
		VALUES ($1, $2, $3, 0, $4, 'scheduled', $5, '{"players":[]}'::jsonb)
		RETURNING id
	`, gameID, title, entryFee.StringFixed(moneyScale), input.MaxPlayers, input.StartsAt.UTC()).Scan(&tournamentID); err != nil {
		return tournament.Tournament{}, fmt.Errorf("insert tournament: %w", err)
	}

	return s.tournamentService.GetTournament(ctx, tournamentID)
}

func (s *Service) ListTournaments(ctx context.Context, status string) ([]tournament.Tournament, error) {
	return s.tournamentService.ListAllTournaments(ctx, status)
}

func (s *Service) CancelTournament(ctx context.Context, tournamentID int64) (tournament.Tournament, error) {
	return s.tournamentService.CancelTournament(ctx, tournamentID)
}

func normalizeUserTypeFilter(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "humans", nil
	}
	switch trimmed {
	case "humans", "bots", "all":
		return trimmed, nil
	default:
		return "", ErrInvalidUserType
	}
}

func (s *Service) ListUsers(ctx context.Context, rawQuery string, userType string, limit int, offset int) (UsersPage, error) {
	normalizedType, err := normalizeUserTypeFilter(userType)
	if err != nil {
		return UsersPage{}, err
	}
	query := strings.TrimSpace(rawQuery)
	likePattern := "%" + escapeLikePattern(query) + "%"

	var total int64
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT u.id)
		FROM users u
		LEFT JOIN user_identities ui ON ui.user_id = u.id
		WHERE (
			$3 = 'all'
			OR ($3 = 'humans' AND u.is_bot = FALSE)
			OR ($3 = 'bots' AND u.is_bot = TRUE)
		)
		AND (
			$1 = ''
			OR COALESCE(u.username, '') ILIKE $2 ESCAPE '\'
			OR COALESCE(u.display_name, '') ILIKE $2 ESCAPE '\'
			OR u.id::text = $1
			OR COALESCE(ui.provider_uid, '') ILIKE $2 ESCAPE '\'
		)
	`, query, likePattern, normalizedType).Scan(&total); err != nil {
		return UsersPage{}, fmt.Errorf("count admin users: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT u.id, COALESCE(u.username, ''), u.role, u.is_blocked, u.is_test, u.referrer_id,
		       COALESCE(uit.provider_uid, ''), COALESCE(uie.provider_uid, ''),
		       COALESCE(w.balance, 0)::text, COALESCE(w.locked_balance, 0)::text,
		       COALESCE(w.wager_remaining, 0)::text, u.created_at
		FROM users u
		LEFT JOIN wallets w ON w.user_id = u.id
		LEFT JOIN user_identities uit ON uit.user_id = u.id AND uit.provider = 'telegram'
		LEFT JOIN user_identities uie ON uie.user_id = u.id AND uie.provider = 'email'
		WHERE (
			$5 = 'all'
			OR ($5 = 'humans' AND u.is_bot = FALSE)
			OR ($5 = 'bots' AND u.is_bot = TRUE)
		)
		AND (
			$1 = ''
			OR COALESCE(u.username, '') ILIKE $2 ESCAPE '\'
			OR COALESCE(u.display_name, '') ILIKE $2 ESCAPE '\'
			OR u.id::text = $1
			OR COALESCE(uit.provider_uid, '') ILIKE $2 ESCAPE '\'
			OR COALESCE(uie.provider_uid, '') ILIKE $2 ESCAPE '\'
		)
		ORDER BY u.id DESC
		LIMIT $3 OFFSET $4
	`, query, likePattern, limit, offset, normalizedType)
	if err != nil {
		return UsersPage{}, fmt.Errorf("list admin users: %w", err)
	}
	defer rows.Close()

	items := make([]AdminUserRow, 0)
	for rows.Next() {
		var (
			row       AdminUserRow
			balStr    string
			lockedStr string
			wagerStr  string
		)
		if err := rows.Scan(
			&row.ID,
			&row.Username,
			&row.Role,
			&row.IsBlocked,
			&row.IsTest,
			&row.ReferrerID,
			&row.TelegramID,
			&row.Email,
			&balStr,
			&lockedStr,
			&wagerStr,
			&row.CreatedAt,
		); err != nil {
			return UsersPage{}, fmt.Errorf("scan admin user: %w", err)
		}
		var err error
		if row.Balance, err = parseAndFormatMoney(balStr); err != nil {
			return UsersPage{}, err
		}
		if row.LockedBalance, err = parseAndFormatMoney(lockedStr); err != nil {
			return UsersPage{}, err
		}
		if row.WagerRemaining, err = parseAndFormatMoney(wagerStr); err != nil {
			return UsersPage{}, err
		}
		items = append(items, row)
	}
	if err := rows.Err(); err != nil {
		return UsersPage{}, fmt.Errorf("iterate admin users: %w", err)
	}

	return UsersPage{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}, nil
}

func (s *Service) SetUserBlocked(ctx context.Context, adminUserID int64, targetUserID int64, isBlocked bool) error {
	if targetUserID == adminUserID && isBlocked {
		return ErrCannotBlockSelf
	}

	tag, err := s.pool.Exec(ctx, "UPDATE users SET is_blocked = $1 WHERE id = $2", isBlocked, targetUserID)
	if err != nil {
		return fmt.Errorf("update user blocked state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (s *Service) SetUserTestFlag(ctx context.Context, targetUserID int64, isTest bool) error {
	tag, err := s.pool.Exec(ctx, "UPDATE users SET is_test = $1 WHERE id = $2", isTest, targetUserID)
	if err != nil {
		return fmt.Errorf("update user test flag: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (s *Service) ResetSystemData(ctx context.Context, input ResetSystemDataInput) (ResetSystemDataResult, error) {
	if input.Confirm != resetConfirmPhrase {
		return ResetSystemDataResult{}, ErrInvalidResetConfirmation
	}
	if s.resetController != nil {
		s.resetController.PauseAndClearRuntime()
		defer s.resetController.ResumeAfterReset()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ResetSystemDataResult{}, fmt.Errorf("begin reset data tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	deleteStatements := []string{
		`DELETE FROM bot_house_ledger`,
		`DELETE FROM bot_pair_cooldowns`,
		`DELETE FROM human_bot_profile`,
		`DELETE FROM poker_hand_players`,
		`DELETE FROM poker_hands`,
		`DELETE FROM poker_table_seats`,
		`DELETE FROM match_players`,
		`DELETE FROM matches`,
		`DELETE FROM tournament_participants`,
		`DELETE FROM tournaments WHERE status IN ('finished', 'canceled')`,
		`UPDATE tournaments SET status = 'scheduled', prize_pool = 0, bracket_data = '{"players":[]}'::jsonb WHERE status IN ('scheduled', 'active')`,
		`DELETE FROM transactions`,
		`DELETE FROM crypto_transfers`,
		`DELETE FROM cashback_logs`,
		`DELETE FROM daily_quests`,
		`DELETE FROM victory_share_cards`,
	}
	for _, stmt := range deleteStatements {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return ResetSystemDataResult{}, fmt.Errorf("reset data step failed: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO bot_pool_state (
			id, total_bot_wins, total_bot_losses, locked_house_profit,
			available_giveback_pool, reserved_giveback_pool, recovery_debt, updated_at
		)
		VALUES (1, 0, 0, 0, 0, 0, 0, NOW())
		ON CONFLICT (id) DO UPDATE SET
			total_bot_wins = 0,
			total_bot_losses = 0,
			locked_house_profit = 0,
			available_giveback_pool = 0,
			reserved_giveback_pool = 0,
			recovery_debt = 0,
			updated_at = NOW()
	`); err != nil {
		return ResetSystemDataResult{}, fmt.Errorf("reset bot_pool_state: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE wallets w
		SET balance = 0, locked_balance = 0, wager_remaining = 0, updated_at = NOW()
		FROM users u
		WHERE u.id = w.user_id AND u.is_test = TRUE
	`); err != nil {
		return ResetSystemDataResult{}, fmt.Errorf("reset test wallets: %w", err)
	}

	if input.ResetRealBalances {
		if _, err := tx.Exec(ctx, `
			UPDATE wallets w
			SET balance = 0, locked_balance = 0, wager_remaining = 0, updated_at = NOW()
			FROM users u
			WHERE u.id = w.user_id AND u.is_bot = FALSE AND u.role <> 'admin'
		`); err != nil {
			return ResetSystemDataResult{}, fmt.Errorf("reset real wallets: %w", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE wallets w
			SET balance = w.balance + w.locked_balance, locked_balance = 0, updated_at = NOW()
			FROM users u
			WHERE u.id = w.user_id AND u.is_bot = FALSE AND u.is_test = FALSE AND w.locked_balance > 0
		`); err != nil {
			return ResetSystemDataResult{}, fmt.Errorf("release real locked wallets: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ResetSystemDataResult{}, fmt.Errorf("commit reset data tx: %w", err)
	}

	s.logger.Warn("admin_system_data_reset", "reset_real_balances", input.ResetRealBalances)
	return ResetSystemDataResult{
		Reset:             true,
		ResetRealBalances: input.ResetRealBalances,
	}, nil
}

func (s *Service) AdjustUserBalance(ctx context.Context, targetUserID int64, input AdjustUserBalanceInput) (wallet.AdminBalanceResult, error) {
	if targetUserID <= 0 {
		return wallet.AdminBalanceResult{}, ErrUserNotFound
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", targetUserID).Scan(&exists); err != nil {
		return wallet.AdminBalanceResult{}, fmt.Errorf("check user exists: %w", err)
	}
	if !exists {
		return wallet.AdminBalanceResult{}, ErrUserNotFound
	}
	return s.walletService.AdminAdjustBalance(ctx, targetUserID, input.Amount, input.Type, input.AddWager, input.Note)
}

func (s *Service) ListWithdrawals(ctx context.Context, rawStatus string) ([]WithdrawalRow, error) {
	status := strings.ToLower(strings.TrimSpace(rawStatus))
	if status != "" && !slices.Contains(allowedWithdrawStatuses, status) {
		return nil, ErrInvalidStatusFilter
	}

	rows, err := s.pool.Query(ctx, `
		SELECT ct.id, ct.user_id, COALESCE(u.username, ''), u.is_test, ct.direction,
		       COALESCE(ct.tx_hash, ''), ct.wallet_address, COALESCE(ct.memo, ''),
		       ct.amount::text, ct.status, COALESCE(ct.error_message, ''),
		       COALESCE(ct.rejection_reason, ''), ct.created_at, ct.updated_at
		FROM crypto_transfers ct
		JOIN users u ON u.id = ct.user_id
		WHERE ct.direction = 'withdraw' AND u.is_bot = FALSE AND ($1 = '' OR ct.status = $1)
		ORDER BY ct.created_at DESC, ct.id DESC
	`, status)
	if err != nil {
		return nil, fmt.Errorf("list withdrawals: %w", err)
	}
	defer rows.Close()

	items := make([]WithdrawalRow, 0)
	for rows.Next() {
		var (
			row       WithdrawalRow
			amountStr string
		)
		if err := rows.Scan(
			&row.ID,
			&row.UserID,
			&row.Username,
			&row.IsTest,
			&row.Direction,
			&row.TxHash,
			&row.WalletAddress,
			&row.Memo,
			&amountStr,
			&row.Status,
			&row.ErrorMessage,
			&row.RejectionReason,
			&row.CreatedAt,
			&row.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan withdrawal: %w", err)
		}
		var err error
		if row.Amount, err = parseAndFormatMoney(amountStr); err != nil {
			return nil, err
		}
		items = append(items, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate withdrawals: %w", err)
	}

	return items, nil
}

func (s *Service) ApproveWithdrawal(ctx context.Context, transferID int64) (ApproveWithdrawalResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ApproveWithdrawalResult{}, fmt.Errorf("begin approve withdrawal tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		direction     string
		walletAddress string
		amountStr     string
		status        string
	)
	err = tx.QueryRow(ctx, `
		SELECT direction, wallet_address, amount::text, status
		FROM crypto_transfers
		WHERE id = $1
		FOR UPDATE
	`, transferID).Scan(&direction, &walletAddress, &amountStr, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ApproveWithdrawalResult{}, wallet.ErrTransferNotFound
	}
	if err != nil {
		return ApproveWithdrawalResult{}, fmt.Errorf("lock withdrawal %d: %w", transferID, err)
	}
	if direction != "withdraw" || (status != "manual_review" && status != "queued") {
		return ApproveWithdrawalResult{}, wallet.ErrTransferNotPending
	}

	if s.withdrawalSender == nil {
		return ApproveWithdrawalResult{}, ErrHotWalletUnavailable
	}

	amount, err := parseDecimalValue(amountStr)
	if err != nil {
		return ApproveWithdrawalResult{}, err
	}

	balCtx, cancelBal := context.WithTimeout(ctx, telemetryTimeout)
	hotBalance, balErr := s.withdrawalSender.GetWalletBalance(balCtx)
	cancelBal()
	if balErr != nil {
		return ApproveWithdrawalResult{}, fmt.Errorf("%w: %v", ErrWithdrawalBroadcast, balErr)
	}
	if hotBalance.LessThan(amount.Add(gasReserve)) {
		return ApproveWithdrawalResult{}, ErrInsufficientHotWallet
	}

	if _, err := tx.Exec(ctx, `
		UPDATE crypto_transfers
		SET status = 'sending', updated_at = NOW()
		WHERE id = $1
	`, transferID); err != nil {
		return ApproveWithdrawalResult{}, fmt.Errorf("mark withdrawal sending: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ApproveWithdrawalResult{}, fmt.Errorf("commit claim withdrawal tx: %w", err)
	}

	sendCtx, cancelSend := context.WithTimeout(ctx, payoutTimeout)
	txHash, sendErr := s.withdrawalSender.SendTON(sendCtx, walletAddress, amount, "withdraw_"+strconv.FormatInt(transferID, 10))
	cancelSend()
	if sendErr != nil {
		s.recordWithdrawalFailure(ctx, transferID, "", "broadcast failed: "+sendErr.Error())
		return ApproveWithdrawalResult{}, fmt.Errorf("%w: %v", ErrWithdrawalBroadcast, sendErr)
	}

	if err := s.walletService.FinalizeWithdraw(ctx, transferID, txHash); err != nil {
		s.recordWithdrawalFailure(ctx, transferID, txHash, "finalize failed after broadcast: "+err.Error())
		return ApproveWithdrawalResult{}, err
	}

	return ApproveWithdrawalResult{
		TransferID: transferID,
		Status:     "sent",
		TxHash:     strings.TrimSpace(txHash),
	}, nil
}

func (s *Service) recordWithdrawalFailure(ctx context.Context, transferID int64, txHash string, errMsg string) {
	safeMsg := strings.TrimSpace(errMsg)
	runes := []rune(safeMsg)
	if len(runes) > maxRejectReasonLen {
		safeMsg = string(runes[:maxRejectReasonLen])
	}
	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), telemetryTimeout)
	defer cancel()
	if _, err := s.pool.Exec(updateCtx, `
		UPDATE crypto_transfers
		SET status = 'manual_review',
		    tx_hash = COALESCE(NULLIF($1, ''), tx_hash),
		    error_message = $2,
		    updated_at = NOW()
		WHERE id = $3 AND status = 'sending'
	`, strings.TrimSpace(txHash), safeMsg, transferID); err != nil {
		s.logger.Error("admin_record_withdrawal_failure_failed", "transfer_id", transferID, "error", err)
	}
}

func (s *Service) RejectWithdrawal(ctx context.Context, transferID int64, reason string) error {
	trimmed := strings.TrimSpace(reason)
	runeCount := utf8.RuneCountInString(trimmed)
	if runeCount < minRejectReasonRunes || runeCount > maxRejectReasonLen {
		return ErrInvalidRejectReason
	}
	return s.walletService.RejectWithdrawWithReason(ctx, transferID, trimmed)
}

func buildCreatePokerTableParams(input CreatePokerTableInput) (pokerTableParams, error) {
	if input.SmallBlind == nil || input.BigBlind == nil || input.MinBuyIn == nil || input.MaxBuyIn == nil {
		return pokerTableParams{}, ErrInvalidPokerTable
	}

	params := pokerTableParams{
		name:            strings.TrimSpace(input.Name),
		maxSeats:        input.MaxSeats,
		smallBlind:      *input.SmallBlind,
		bigBlind:        *input.BigBlind,
		minBuyIn:        *input.MinBuyIn,
		maxBuyIn:        *input.MaxBuyIn,
		rakePct:         defaultRakePct,
		rakeCap:         defaultRakeCap,
		turnSeconds:     defaultTurnSeconds,
		timeBankSeconds: defaultTimeBankSec,
		isActive:        true,
	}
	if input.RakePct != nil {
		params.rakePct = *input.RakePct
	}
	if input.RakeCap != nil {
		params.rakeCap = *input.RakeCap
	}
	if input.TurnSeconds != nil {
		params.turnSeconds = *input.TurnSeconds
	}
	if input.TimeBankSeconds != nil {
		params.timeBankSeconds = *input.TimeBankSeconds
	}
	if input.IsActive != nil {
		params.isActive = *input.IsActive
	}

	if err := validatePokerTableParams(params); err != nil {
		return pokerTableParams{}, err
	}
	return params, nil
}

func isEmptyPokerTableUpdate(input UpdatePokerTableInput) bool {
	return input.Name == nil &&
		input.MaxSeats == nil &&
		input.SmallBlind == nil &&
		input.BigBlind == nil &&
		input.MinBuyIn == nil &&
		input.MaxBuyIn == nil &&
		input.RakePct == nil &&
		input.RakeCap == nil &&
		input.TurnSeconds == nil &&
		input.TimeBankSeconds == nil &&
		input.IsActive == nil
}

func applyPokerTableUpdate(params *pokerTableParams, input UpdatePokerTableInput) {
	if input.Name != nil {
		params.name = strings.TrimSpace(*input.Name)
	}
	if input.MaxSeats != nil {
		params.maxSeats = *input.MaxSeats
	}
	if input.SmallBlind != nil {
		params.smallBlind = *input.SmallBlind
	}
	if input.BigBlind != nil {
		params.bigBlind = *input.BigBlind
	}
	if input.MinBuyIn != nil {
		params.minBuyIn = *input.MinBuyIn
	}
	if input.MaxBuyIn != nil {
		params.maxBuyIn = *input.MaxBuyIn
	}
	if input.RakePct != nil {
		params.rakePct = *input.RakePct
	}
	if input.RakeCap != nil {
		params.rakeCap = *input.RakeCap
	}
	if input.TurnSeconds != nil {
		params.turnSeconds = *input.TurnSeconds
	}
	if input.TimeBankSeconds != nil {
		params.timeBankSeconds = *input.TimeBankSeconds
	}
	if input.IsActive != nil {
		params.isActive = *input.IsActive
	}
}

func validatePokerTableParams(params pokerTableParams) error {
	if params.name == "" || utf8.RuneCountInString(params.name) > maxPokerNameRunes {
		return ErrInvalidPokerTable
	}
	if params.maxSeats != 5 && params.maxSeats != 9 {
		return ErrInvalidPokerTable
	}
	if !isPositiveMoney(params.smallBlind) || !isPositiveMoney(params.bigBlind) {
		return ErrInvalidPokerTable
	}
	if params.bigBlind.LessThan(params.smallBlind) {
		return ErrInvalidPokerTable
	}
	if !isPositiveMoney(params.minBuyIn) || !isPositiveMoney(params.maxBuyIn) {
		return ErrInvalidPokerTable
	}
	if params.minBuyIn.LessThan(db.HardMinStakeTON) {
		return ErrMinStake
	}
	if params.minBuyIn.LessThan(params.bigBlind) || params.maxBuyIn.LessThan(params.minBuyIn) {
		return ErrInvalidPokerTable
	}
	if !isValidPct(params.rakePct) || !isNonNegativeMoney(params.rakeCap) {
		return ErrInvalidPokerTable
	}
	if params.turnSeconds < minTurnSeconds || params.turnSeconds > maxTurnSeconds {
		return ErrInvalidPokerTable
	}
	if params.timeBankSeconds < 0 || params.timeBankSeconds > maxTimeBankSeconds {
		return ErrInvalidPokerTable
	}
	return nil
}

func validateSettingValue(key string, rawValue string) (string, error) {
	if !slices.Contains(allowedSettingKeys, key) {
		return "", ErrInvalidSetting
	}

	trimmed := strings.TrimSpace(rawValue)
	if key == "bots_enabled" {
		lower := strings.ToLower(trimmed)
		if lower != "true" && lower != "false" {
			return "", ErrInvalidSetting
		}
		return lower, nil
	}

	if slices.Contains(intSettingKeys, key) {
		v, err := strconv.Atoi(trimmed)
		if err != nil || v < 0 || v > 10000 {
			return "", ErrInvalidSetting
		}
		return strconv.Itoa(v), nil
	}

	parsed, err := decimal.NewFromString(trimmed)
	if err != nil {
		return "", ErrInvalidSetting
	}

	if slices.Contains(pctSettingKeys, key) {
		if !isValidPct(parsed) {
			return "", ErrInvalidSetting
		}
		return parsed.StringFixed(pctScale), nil
	}

	if !isNonNegativeMoney(parsed) {
		return "", ErrInvalidSetting
	}
	if key == "min_stake_ton" && parsed.LessThan(db.HardMinStakeTON) {
		return "", ErrMinStake
	}
	return parsed.StringFixed(moneyScale), nil
}

func parsePositiveMoneyString(raw string) (decimal.Decimal, bool) {
	parsed, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || !isPositiveMoney(parsed) {
		return decimal.Zero, false
	}
	return parsed, true
}

func parseNonNegativeMoneyString(raw string) (decimal.Decimal, bool) {
	parsed, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || !isNonNegativeMoney(parsed) {
		return decimal.Zero, false
	}
	return parsed, true
}

func parsePctString(raw string) (decimal.Decimal, bool) {
	parsed, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || !isValidPct(parsed) {
		return decimal.Zero, false
	}
	return parsed, true
}

func isPositiveMoney(value decimal.Decimal) bool {
	return value.GreaterThan(decimal.Zero) && value.LessThanOrEqual(maxMoneyAmount) && value.Equal(value.Round(moneyScale))
}

func isNonNegativeMoney(value decimal.Decimal) bool {
	return !value.IsNegative() && value.LessThanOrEqual(maxMoneyAmount) && value.Equal(value.Round(moneyScale))
}

func isValidPct(value decimal.Decimal) bool {
	return !value.IsNegative() && value.LessThanOrEqual(decimalHundred) && value.Equal(value.Round(pctScale))
}

func parseDecimalValue(raw string) (decimal.Decimal, error) {
	val, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil {
		return decimal.Zero, fmt.Errorf("parse decimal %q: %w", raw, err)
	}
	return val, nil
}

func parseAndFormatMoney(raw string) (string, error) {
	val, err := parseDecimalValue(raw)
	if err != nil {
		return "", err
	}
	return val.StringFixed(moneyScale), nil
}

func escapeLikePattern(raw string) string {
	return likeEscaper.Replace(raw)
}

func scanGame(scanner interface{ Scan(dest ...any) error }) (GameConfig, error) {
	var (
		item          GameConfig
		commissionStr string
		minStr        string
		maxStr        string
	)
	if err := scanner.Scan(&item.ID, &item.Code, &item.Name, &commissionStr, &minStr, &maxStr, &item.IsActive); err != nil {
		return GameConfig{}, err
	}

	commission, err := parseDecimalValue(commissionStr)
	if err != nil {
		return GameConfig{}, err
	}
	minStake, err := parseAndFormatMoney(minStr)
	if err != nil {
		return GameConfig{}, err
	}
	maxStake, err := parseAndFormatMoney(maxStr)
	if err != nil {
		return GameConfig{}, err
	}

	item.CommissionPct = commission.StringFixed(pctScale)
	item.MinStake = minStake
	item.MaxStake = maxStake
	return item, nil
}

func scanAdminPokerTable(scanner interface{ Scan(dest ...any) error }) (AdminPokerTable, error) {
	var (
		item    AdminPokerTable
		sbStr   string
		bbStr   string
		minStr  string
		maxStr  string
		pctStr  string
		capStr  string
		rakeStr string
	)
	if err := scanner.Scan(
		&item.ID,
		&item.Name,
		&item.MaxSeats,
		&sbStr,
		&bbStr,
		&minStr,
		&maxStr,
		&pctStr,
		&capStr,
		&item.TurnSeconds,
		&item.TimeBankSeconds,
		&item.IsActive,
		&item.OccupiedSeats,
		&item.ActivePlayers,
		&item.HandCount,
		&rakeStr,
		&item.CreatedAt,
	); err != nil {
		return AdminPokerTable{}, err
	}

	var err error
	if item.SmallBlind, err = parseAndFormatMoney(sbStr); err != nil {
		return AdminPokerTable{}, err
	}
	if item.BigBlind, err = parseAndFormatMoney(bbStr); err != nil {
		return AdminPokerTable{}, err
	}
	if item.MinBuyIn, err = parseAndFormatMoney(minStr); err != nil {
		return AdminPokerTable{}, err
	}
	if item.MaxBuyIn, err = parseAndFormatMoney(maxStr); err != nil {
		return AdminPokerTable{}, err
	}
	pctVal, err := parseDecimalValue(pctStr)
	if err != nil {
		return AdminPokerTable{}, err
	}
	item.RakePct = pctVal.StringFixed(pctScale)
	if item.RakeCap, err = parseAndFormatMoney(capStr); err != nil {
		return AdminPokerTable{}, err
	}
	if item.RakeEarned, err = parseAndFormatMoney(rakeStr); err != nil {
		return AdminPokerTable{}, err
	}
	return item, nil
}
