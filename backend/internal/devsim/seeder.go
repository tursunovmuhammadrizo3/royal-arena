package devsim

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/wallet"
)

const (
	moneyScale int32 = 9

	identityProviderBot = "dev_bot"
	txTypeDeposit       = "deposit"
	txTypeWithdrawLock  = "withdraw_lock"
)

var decimalHundred = decimal.NewFromInt(100)

type SeedData struct {
	Bots               []BotSeed              `json:"bots"`
	OpenTables         []OpenTableSeed        `json:"open_tables"`
	PokerSeats         []PokerSeatSeed        `json:"poker_seats"`
	Tournaments        []TournamentSeed       `json:"tournaments"`
	FinishedMatches    []FinishedMatchSeed    `json:"finished_matches"`
	FinishedPokerHands []FinishedPokerSeed    `json:"finished_poker_hands"`
	ManualWithdrawals  []ManualWithdrawalSeed `json:"manual_withdrawals"`
}

type BotSeed struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	ELORating   int    `json:"elo_rating"`
	Balance     string `json:"balance"`
}

type OpenTableSeed struct {
	Key         string `json:"key"`
	GameCode    string `json:"game_code"`
	Creator     string `json:"creator"`
	StakeAmount string `json:"stake_amount"`
}

type PokerSeatSeed struct {
	TableName string `json:"table_name"`
	SeatIndex int    `json:"seat_index"`
	Username  string `json:"username"`
	BuyIn     string `json:"buy_in"`
}

type TournamentSeed struct {
	GameCode      string   `json:"game_code"`
	Title         string   `json:"title"`
	EntryFee      string   `json:"entry_fee"`
	MaxPlayers    int      `json:"max_players"`
	StartsInHours int      `json:"starts_in_hours"`
	Bots          []string `json:"bots"`
}

type FinishedMatchSeed struct {
	Key         string `json:"key"`
	GameCode    string `json:"game_code"`
	Player1     string `json:"player1"`
	Player2     string `json:"player2"`
	Winner      string `json:"winner"`
	StakeAmount string `json:"stake_amount"`
	MinutesAgo  int    `json:"minutes_ago"`
}

type FinishedPokerPlayerSeed struct {
	Username     string `json:"username"`
	BetAmount    string `json:"bet_amount"`
	PayoutAmount string `json:"payout_amount"`
}

type FinishedPokerSeed struct {
	Key        string                    `json:"key"`
	TableName  string                    `json:"table_name"`
	PotTotal   string                    `json:"pot_total"`
	RakeAmount string                    `json:"rake_amount"`
	MinutesAgo int                       `json:"minutes_ago"`
	Players    []FinishedPokerPlayerSeed `json:"players"`
}

type ManualWithdrawalSeed struct {
	Key           string `json:"key"`
	Username      string `json:"username"`
	WalletAddress string `json:"wallet_address"`
	Amount        string `json:"amount"`
}

type ResetResult struct {
	Status        string `json:"status"`
	TablesCreated int    `json:"tables_created"`
	BotsRebought  int    `json:"bots_rebought"`
}

type PokerRebuyer interface {
	RebuyBot(ctx context.Context, tableID int64, botUserID int64, amount decimal.Decimal) error
}

type Seeder struct {
	pool          *pgxpool.Pool
	walletService *wallet.Service
	dataPath      string
	appEnv        string
	enabled       bool
	logger        *slog.Logger
}

func NewSeeder(
	pool *pgxpool.Pool,
	walletService *wallet.Service,
	dataPath string,
	appEnv string,
	enabled bool,
	logger *slog.Logger,
) *Seeder {
	if logger == nil {
		logger = slog.Default()
	}
	return &Seeder{
		pool:          pool,
		walletService: walletService,
		dataPath:      dataPath,
		appEnv:        appEnv,
		enabled:       enabled,
		logger:        logger,
	}
}

func (s *Seeder) isActive() bool {
	return s.appEnv == config.EnvDev && s.enabled && s.pool != nil && s.walletService != nil
}

func (s *Seeder) Seed(ctx context.Context) error {
	if !s.isActive() {
		return nil
	}

	data, ok, err := s.loadSeedData()
	if err != nil || !ok {
		return err
	}

	botIDs, err := s.seedBots(ctx, data.Bots)
	if err != nil {
		return err
	}

	createdTables, err := s.seedOpenTables(ctx, data.OpenTables, botIDs)
	if err != nil {
		return err
	}

	seatedBots, err := s.seedPokerSeats(ctx, data.PokerSeats, botIDs)
	if err != nil {
		return err
	}

	createdTournaments, err := s.seedTournaments(ctx, data.Tournaments, botIDs)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	createdMatches, err := s.seedFinishedMatches(ctx, data.FinishedMatches, botIDs, now)
	if err != nil {
		return err
	}

	createdHands, err := s.seedFinishedPokerHands(ctx, data.FinishedPokerHands, botIDs, now)
	if err != nil {
		return err
	}

	createdWithdrawals, err := s.seedManualWithdrawals(ctx, data.ManualWithdrawals, botIDs)
	if err != nil {
		return err
	}

	s.logger.Info("devsim_seed_completed",
		"bots", len(botIDs),
		"open_tables", createdTables,
		"poker_seats", seatedBots,
		"tournaments", createdTournaments,
		"finished_matches", createdMatches,
		"poker_hands", createdHands,
		"manual_withdrawals", createdWithdrawals,
	)
	return nil
}

func (s *Seeder) ResetOpenLobbyTables(ctx context.Context, rebuyer PokerRebuyer) (ResetResult, error) {
	if !s.isActive() {
		return ResetResult{Status: "disabled"}, nil
	}

	data, ok, err := s.loadSeedData()
	if err != nil || !ok {
		return ResetResult{Status: "skipped"}, err
	}

	botIDs, err := s.seedBots(ctx, data.Bots)
	if err != nil {
		return ResetResult{}, err
	}

	createdTables, err := s.seedOpenTables(ctx, data.OpenTables, botIDs)
	if err != nil {
		return ResetResult{}, err
	}

	rebought, err := s.rebuyBustedPokerBots(ctx, rebuyer)
	if err != nil {
		return ResetResult{}, err
	}

	return ResetResult{
		Status:        "ok",
		TablesCreated: createdTables,
		BotsRebought:  rebought,
	}, nil
}

func (s *Seeder) loadSeedData() (SeedData, bool, error) {
	if s.dataPath == "" {
		return SeedData{}, false, nil
	}
	raw, err := os.ReadFile(s.dataPath)
	if errors.Is(err, os.ErrNotExist) {
		return SeedData{}, false, nil
	}
	if err != nil {
		return SeedData{}, false, fmt.Errorf("read dev seed file %s: %w", s.dataPath, err)
	}

	var data SeedData
	if err := json.Unmarshal(raw, &data); err != nil {
		return SeedData{}, false, fmt.Errorf("parse dev seed file %s: %w", s.dataPath, err)
	}
	return data, true, nil
}

func (s *Seeder) seedBots(ctx context.Context, bots []BotSeed) (map[string]int64, error) {
	ids := make(map[string]int64, len(bots))
	for _, b := range bots {
		if b.Username == "" {
			continue
		}
		balance, err := parseMoney(b.Balance)
		if err != nil {
			return nil, fmt.Errorf("parse bot %s balance: %w", b.Username, err)
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return nil, fmt.Errorf("begin seed bot tx: %w", err)
		}

		var botID int64
		err = tx.QueryRow(ctx, `
			SELECT user_id
			FROM user_identities
			WHERE provider = $1 AND provider_uid = $2
		`, identityProviderBot, b.Username).Scan(&botID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, "SELECT id FROM users WHERE username = $1", b.Username).Scan(&botID)
			if errors.Is(err, pgx.ErrNoRows) {
				elo := b.ELORating
				if elo <= 0 {
					elo = 1200
				}
				publicCode, err := auth.GenerateUniquePublicCode(ctx, tx)
				if err != nil {
					_ = tx.Rollback(ctx)
					return nil, fmt.Errorf("generate bot %s public code: %w", b.Username, err)
				}
				err = tx.QueryRow(ctx, `
					INSERT INTO users (public_code, username, display_name, elo_rating, role, is_bot)
					VALUES ($1, $2, $3, $4, 'player', TRUE)
					RETURNING id
				`, publicCode, b.Username, b.DisplayName, elo).Scan(&botID)
				if err != nil {
					_ = tx.Rollback(ctx)
					return nil, fmt.Errorf("insert bot %s: %w", b.Username, err)
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO wallets (user_id, balance, locked_balance, wager_remaining)
					VALUES ($1, 0, 0, 0)
					ON CONFLICT (user_id) DO NOTHING
				`, botID); err != nil {
					_ = tx.Rollback(ctx)
					return nil, fmt.Errorf("insert bot %s wallet: %w", b.Username, err)
				}
				if err := s.walletService.CreditBonusTxWithKey(ctx, tx, botID, balance, txTypeDeposit, 0, "devsim:bot_init:"+b.Username); err != nil {
					_ = tx.Rollback(ctx)
					return nil, fmt.Errorf("fund bot %s wallet: %w", b.Username, err)
				}
			} else if err != nil {
				_ = tx.Rollback(ctx)
				return nil, fmt.Errorf("lookup bot %s by username: %w", b.Username, err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO user_identities (user_id, provider, provider_uid)
				VALUES ($1, $2, $3)
				ON CONFLICT (provider, provider_uid) DO NOTHING
			`, botID, identityProviderBot, b.Username); err != nil {
				_ = tx.Rollback(ctx)
				return nil, fmt.Errorf("insert bot %s identity: %w", b.Username, err)
			}
		} else if err != nil {
			_ = tx.Rollback(ctx)
			return nil, fmt.Errorf("lookup bot %s identity: %w", b.Username, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit seed bot %s: %w", b.Username, err)
		}
		ids[b.Username] = botID
	}
	return ids, nil
}

func (s *Seeder) seedOpenTables(ctx context.Context, tables []OpenTableSeed, botIDs map[string]int64) (int, error) {
	created := 0
	for _, t := range tables {
		creatorID, ok := botIDs[t.Creator]
		if !ok {
			continue
		}
		stake, err := parseMoney(t.StakeAmount)
		if err != nil {
			return created, fmt.Errorf("parse open table %s stake: %w", t.Key, err)
		}

		if err := EnsureBotBalance(ctx, s.pool, s.walletService, creatorID, stake); err != nil {
			return created, err
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return created, fmt.Errorf("begin open table tx: %w", err)
		}

		var gameID int16
		err = tx.QueryRow(ctx, "SELECT id FROM games WHERE code = $1 AND is_active = TRUE", t.GameCode).Scan(&gameID)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("lookup game %s: %w", t.GameCode, err)
		}

		var exists bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1
				FROM matches m
				JOIN match_players mp ON mp.match_id = m.id
				JOIN users u ON u.id = mp.user_id
				WHERE m.game_id = $1
				  AND m.stake_amount = $2
				  AND m.status = 'waiting'
				  AND m.is_private = FALSE
				  AND m.tournament_id IS NULL
				  AND u.is_bot = TRUE
			)
		`, gameID, stake.StringFixed(moneyScale)).Scan(&exists)
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("check existing open table %s: %w", t.Key, err)
		}
		if exists {
			_ = tx.Rollback(ctx)
			continue
		}

		marker, err := json.Marshal(map[string]string{"devsim_key": t.Key})
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("marshal table marker: %w", err)
		}

		var matchID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO matches (game_id, stake_amount, status, is_private, game_state)
			VALUES ($1, $2, 'waiting', FALSE, $3)
			RETURNING id
		`, gameID, stake.StringFixed(moneyScale), marker).Scan(&matchID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert open table %s: %w", t.Key, err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO match_players (match_id, user_id, bet_amount, seat)
			VALUES ($1, $2, $3, 0)
		`, matchID, creatorID, stake.StringFixed(moneyScale)); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert open table %s player: %w", t.Key, err)
		}

		if err := s.walletService.LockStakeTx(ctx, tx, creatorID, stake, matchID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("lock open table %s stake: %w", t.Key, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return created, fmt.Errorf("commit open table %s: %w", t.Key, err)
		}
		created++
	}
	return created, nil
}

func (s *Seeder) seedPokerSeats(ctx context.Context, seats []PokerSeatSeed, botIDs map[string]int64) (int, error) {
	seated := 0
	for _, ps := range seats {
		botID, ok := botIDs[ps.Username]
		if !ok {
			continue
		}
		buyIn, err := parseMoney(ps.BuyIn)
		if err != nil {
			return seated, fmt.Errorf("parse poker seat %s/%d buy_in: %w", ps.TableName, ps.SeatIndex, err)
		}

		if err := EnsureBotBalance(ctx, s.pool, s.walletService, botID, buyIn); err != nil {
			return seated, err
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return seated, fmt.Errorf("begin poker seat tx: %w", err)
		}

		var (
			tableID  int64
			maxSeats int
		)
		err = tx.QueryRow(ctx, `
			SELECT id, max_seats
			FROM poker_tables
			WHERE name = $1 AND is_active = TRUE
			FOR SHARE
		`, ps.TableName).Scan(&tableID, &maxSeats)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return seated, fmt.Errorf("lookup poker table %s: %w", ps.TableName, err)
		}
		if ps.SeatIndex < 0 || ps.SeatIndex >= maxSeats {
			_ = tx.Rollback(ctx)
			continue
		}

		var occupied bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1
				FROM poker_table_seats
				WHERE table_id = $1 AND (seat_index = $2 OR user_id = $3)
			)
		`, tableID, ps.SeatIndex, botID).Scan(&occupied)
		if err != nil {
			_ = tx.Rollback(ctx)
			return seated, fmt.Errorf("check poker seat %s/%d: %w", ps.TableName, ps.SeatIndex, err)
		}
		if occupied {
			_ = tx.Rollback(ctx)
			continue
		}

		if err := s.walletService.LockStakeTx(ctx, tx, botID, buyIn, tableID); err != nil {
			_ = tx.Rollback(ctx)
			return seated, fmt.Errorf("lock poker seat %s/%d buy_in: %w", ps.TableName, ps.SeatIndex, err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO poker_table_seats (table_id, seat_index, user_id, locked_buy_in, stack, is_sitting_out, auto_top_up)
			VALUES ($1, $2, $3, $4, $4, FALSE, FALSE)
		`, tableID, ps.SeatIndex, botID, buyIn.StringFixed(moneyScale)); err != nil {
			_ = tx.Rollback(ctx)
			return seated, fmt.Errorf("insert poker seat %s/%d: %w", ps.TableName, ps.SeatIndex, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return seated, fmt.Errorf("commit poker seat %s/%d: %w", ps.TableName, ps.SeatIndex, err)
		}
		seated++
	}
	return seated, nil
}

func (s *Seeder) seedTournaments(ctx context.Context, items []TournamentSeed, botIDs map[string]int64) (int, error) {
	created := 0
	for _, item := range items {
		if item.Title == "" || item.MaxPlayers < 2 {
			continue
		}
		entryFee, err := parseMoney(item.EntryFee)
		if err != nil {
			return created, fmt.Errorf("parse tournament %s entry_fee: %w", item.Title, err)
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return created, fmt.Errorf("begin seed tournament tx: %w", err)
		}

		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM tournaments WHERE title = $1)", item.Title).Scan(&exists); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("check tournament %s: %w", item.Title, err)
		}
		if exists {
			_ = tx.Rollback(ctx)
			continue
		}

		var gameID int16
		err = tx.QueryRow(ctx, "SELECT id FROM games WHERE code = $1 AND is_active = TRUE", item.GameCode).Scan(&gameID)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("lookup tournament game %s: %w", item.GameCode, err)
		}

		startsIn := item.StartsInHours
		if startsIn <= 0 {
			startsIn = 2
		}
		startsAt := time.Now().UTC().Add(time.Duration(startsIn) * time.Hour)

		var tournamentID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO tournaments (game_id, title, entry_fee, prize_pool, max_players, status, starts_at, bracket_data)
			VALUES ($1, $2, $3, 0, $4, 'scheduled', $5, '{"players":[]}'::jsonb)
			RETURNING id
		`, gameID, item.Title, entryFee.StringFixed(moneyScale), item.MaxPlayers, startsAt).Scan(&tournamentID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert tournament %s: %w", item.Title, err)
		}

		players := make([]int64, 0, len(item.Bots))
		prizePool := decimal.Zero
		for _, username := range item.Bots {
			if len(players) >= item.MaxPlayers-1 {
				break
			}
			botID, ok := botIDs[username]
			if !ok {
				continue
			}
			if err := s.walletService.LockStakeTx(ctx, tx, botID, entryFee, tournamentID); err != nil {
				_ = tx.Rollback(ctx)
				return created, fmt.Errorf("lock tournament %s bot %s stake: %w", item.Title, username, err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO tournament_participants (tournament_id, user_id)
				VALUES ($1, $2)
				ON CONFLICT (tournament_id, user_id) DO NOTHING
			`, tournamentID, botID); err != nil {
				_ = tx.Rollback(ctx)
				return created, fmt.Errorf("insert tournament %s participant: %w", item.Title, err)
			}
			players = append(players, botID)
			prizePool = prizePool.Add(entryFee)
		}

		bracketRaw, err := json.Marshal(map[string]any{"players": players})
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("encode tournament %s bracket: %w", item.Title, err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tournaments
			SET prize_pool = $1, bracket_data = $2
			WHERE id = $3
		`, prizePool.StringFixed(moneyScale), bracketRaw, tournamentID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("update tournament %s pool: %w", item.Title, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return created, fmt.Errorf("commit tournament %s: %w", item.Title, err)
		}
		created++
	}
	return created, nil
}

func (s *Seeder) seedFinishedMatches(ctx context.Context, items []FinishedMatchSeed, botIDs map[string]int64, now time.Time) (int, error) {
	periodStart := weekStartUTC(now)
	created := 0
	for _, item := range items {
		p1, ok1 := botIDs[item.Player1]
		p2, ok2 := botIDs[item.Player2]
		winnerID, okW := botIDs[item.Winner]
		if !ok1 || !ok2 || !okW || p1 == p2 || (winnerID != p1 && winnerID != p2) {
			continue
		}
		stake, err := parseMoney(item.StakeAmount)
		if err != nil {
			return created, fmt.Errorf("parse finished match %s stake: %w", item.Key, err)
		}
		seedHash := deterministicHash("devsim:match:" + item.Key)

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return created, fmt.Errorf("begin finished match tx: %w", err)
		}

		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM matches WHERE rng_seed_hash = $1)", seedHash).Scan(&exists); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("check finished match %s: %w", item.Key, err)
		}
		if exists {
			_ = tx.Rollback(ctx)
			continue
		}

		var (
			gameID  int16
			commStr string
		)
		err = tx.QueryRow(ctx, "SELECT id, commission_pct::text FROM games WHERE code = $1", item.GameCode).Scan(&gameID, &commStr)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("lookup game %s for finished match: %w", item.GameCode, err)
		}
		commPct, err := decimal.NewFromString(commStr)
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("parse commission for %s: %w", item.GameCode, err)
		}

		pot := stake.Mul(decimal.NewFromInt(2))
		commission := pot.Mul(commPct).Div(decimalHundred).Round(moneyScale)
		payout := pot.Sub(commission)
		finishedAt := clampedPastTime(now, periodStart, item.MinutesAgo)
		createdAt := finishedAt.Add(-4 * time.Minute)
		stateJSON, _ := json.Marshal(map[string]any{"devsim_key": item.Key, "finished": true})

		var matchID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO matches (game_id, stake_amount, commission_amount, status, winner_id, game_state, rng_seed_hash, is_draw, created_at, finished_at)
			VALUES ($1, $2, $3, 'finished', $4, $5, $6, FALSE, $7, $8)
			RETURNING id
		`, gameID, stake.StringFixed(moneyScale), commission.StringFixed(moneyScale), winnerID, stateJSON, seedHash, createdAt, finishedAt).Scan(&matchID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert finished match %s: %w", item.Key, err)
		}

		p1Pay := decimal.Zero
		p2Pay := decimal.Zero
		if winnerID == p1 {
			p1Pay = payout
		} else {
			p2Pay = payout
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO match_players (match_id, user_id, bet_amount, payout_amount, seat)
			VALUES ($1, $2, $3, $4, 0), ($1, $5, $3, $6, 1)
		`, matchID, p1, stake.StringFixed(moneyScale), p1Pay.StringFixed(moneyScale), p2, p2Pay.StringFixed(moneyScale)); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert finished match %s players: %w", item.Key, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return created, fmt.Errorf("commit finished match %s: %w", item.Key, err)
		}
		created++
	}
	return created, nil
}

func (s *Seeder) seedFinishedPokerHands(ctx context.Context, items []FinishedPokerSeed, botIDs map[string]int64, now time.Time) (int, error) {
	periodStart := weekStartUTC(now)
	created := 0
	for _, item := range items {
		potTotal, err := parseMoney(item.PotTotal)
		if err != nil {
			return created, fmt.Errorf("parse poker hand %s pot: %w", item.Key, err)
		}
		rakeAmount, err := decimal.NewFromString(item.RakeAmount)
		if err != nil || rakeAmount.IsNegative() {
			return created, fmt.Errorf("parse poker hand %s rake: %w", item.Key, err)
		}
		seedHash := deterministicHash("devsim:poker_hand:" + item.Key)

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return created, fmt.Errorf("begin poker hand seed tx: %w", err)
		}

		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM poker_hands WHERE rng_seed_hash = $1)", seedHash).Scan(&exists); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("check poker hand %s: %w", item.Key, err)
		}
		if exists {
			_ = tx.Rollback(ctx)
			continue
		}

		var tableID int64
		err = tx.QueryRow(ctx, "SELECT id FROM poker_tables WHERE name = $1", item.TableName).Scan(&tableID)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("lookup poker table %s: %w", item.TableName, err)
		}

		var nextHandNumber int64
		if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(hand_number), 0) + 1 FROM poker_hands WHERE table_id = $1", tableID).Scan(&nextHandNumber); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("query next hand number for %s: %w", item.TableName, err)
		}

		winnerIDs := make([]int64, 0, 1)
		for _, p := range item.Players {
			pay, err := decimal.NewFromString(p.PayoutAmount)
			if err != nil {
				_ = tx.Rollback(ctx)
				return created, fmt.Errorf("parse poker player payout: %w", err)
			}
			if pay.GreaterThan(decimal.Zero) {
				if uid, ok := botIDs[p.Username]; ok {
					winnerIDs = append(winnerIDs, uid)
				}
			}
		}

		summaryRaw, _ := json.Marshal(map[string]any{
			"hand_number": nextHandNumber,
			"rake_amount": rakeAmount.StringFixed(moneyScale),
			"winner_ids":  winnerIDs,
			"is_showdown": true,
			"devsim_key":  item.Key,
		})
		finishedAt := clampedPastTime(now, periodStart, item.MinutesAgo)

		var handID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO poker_hands (table_id, hand_number, pot_total, rake_amount, rng_seed_hash, summary_json, finished_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, tableID, nextHandNumber, potTotal.StringFixed(moneyScale), rakeAmount.StringFixed(moneyScale), seedHash, summaryRaw, finishedAt).Scan(&handID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert poker hand %s: %w", item.Key, err)
		}

		for _, p := range item.Players {
			uid, ok := botIDs[p.Username]
			if !ok {
				continue
			}
			bet, err := decimal.NewFromString(p.BetAmount)
			if err != nil {
				_ = tx.Rollback(ctx)
				return created, fmt.Errorf("parse poker player bet: %w", err)
			}
			pay, err := decimal.NewFromString(p.PayoutAmount)
			if err != nil {
				_ = tx.Rollback(ctx)
				return created, fmt.Errorf("parse poker player payout: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO poker_hand_players (hand_id, user_id, bet_amount, payout_amount)
				VALUES ($1, $2, $3, $4)
			`, handID, uid, bet.StringFixed(moneyScale), pay.StringFixed(moneyScale)); err != nil {
				_ = tx.Rollback(ctx)
				return created, fmt.Errorf("insert poker hand player %s: %w", p.Username, err)
			}
		}

		if err := tx.Commit(ctx); err != nil {
			return created, fmt.Errorf("commit poker hand %s: %w", item.Key, err)
		}
		created++
	}
	return created, nil
}

func (s *Seeder) seedManualWithdrawals(ctx context.Context, items []ManualWithdrawalSeed, botIDs map[string]int64) (int, error) {
	created := 0
	for _, item := range items {
		botID, ok := botIDs[item.Username]
		if !ok {
			continue
		}
		amount, err := parseMoney(item.Amount)
		if err != nil {
			return created, fmt.Errorf("parse manual withdrawal %s amount: %w", item.Key, err)
		}
		memo := "devsim:wd:" + item.Key

		if err := EnsureBotBalance(ctx, s.pool, s.walletService, botID, amount); err != nil {
			return created, err
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return created, fmt.Errorf("begin manual withdrawal tx: %w", err)
		}

		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM crypto_transfers WHERE memo = $1)", memo).Scan(&exists); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("check manual withdrawal %s: %w", item.Key, err)
		}
		if exists {
			_ = tx.Rollback(ctx)
			continue
		}

		var (
			balStr    string
			lockedStr string
		)
		if err := tx.QueryRow(ctx, `
			SELECT balance::text, locked_balance::text
			FROM wallets
			WHERE user_id = $1
			FOR UPDATE
		`, botID).Scan(&balStr, &lockedStr); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("lock bot wallet for withdrawal %s: %w", item.Key, err)
		}
		bal, err := decimal.NewFromString(balStr)
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, err
		}
		locked, err := decimal.NewFromString(lockedStr)
		if err != nil {
			_ = tx.Rollback(ctx)
			return created, err
		}
		if bal.LessThan(amount) {
			_ = tx.Rollback(ctx)
			continue
		}

		newBal := bal.Sub(amount)
		newLocked := locked.Add(amount)
		if _, err := tx.Exec(ctx, `
			UPDATE wallets
			SET balance = $1, locked_balance = $2, updated_at = NOW()
			WHERE user_id = $3
		`, newBal.StringFixed(moneyScale), newLocked.StringFixed(moneyScale), botID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("update bot wallet for withdrawal %s: %w", item.Key, err)
		}

		var transferID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO crypto_transfers (user_id, direction, wallet_address, memo, amount, status)
			VALUES ($1, 'withdraw', $2, $3, $4, 'manual_review')
			RETURNING id
		`, botID, item.WalletAddress, memo, amount.StringFixed(moneyScale)).Scan(&transferID); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert manual withdrawal %s: %w", item.Key, err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO transactions (user_id, type, amount, balance_after, reference_id, status, idempotency_key)
			VALUES ($1, $2, $3, $4, $5, 'pending', $6)
		`, botID, txTypeWithdrawLock, amount.Neg().StringFixed(moneyScale), newBal.StringFixed(moneyScale), transferID, memo); err != nil {
			_ = tx.Rollback(ctx)
			return created, fmt.Errorf("insert withdrawal lock tx %s: %w", item.Key, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return created, fmt.Errorf("commit manual withdrawal %s: %w", item.Key, err)
		}
		created++
	}
	return created, nil
}

func (s *Seeder) rebuyBustedPokerBots(ctx context.Context, rebuyer PokerRebuyer) (int, error) {
	if rebuyer == nil {
		return 0, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT pts.table_id, pts.user_id, pt.min_buy_in::text, pt.max_buy_in::text
		FROM poker_table_seats pts
		JOIN poker_tables pt ON pt.id = pts.table_id
		JOIN users u ON u.id = pts.user_id
		WHERE u.is_bot = TRUE AND pts.stack = 0 AND pt.is_active = TRUE
	`)
	if err != nil {
		return 0, fmt.Errorf("query busted poker bots: %w", err)
	}
	defer rows.Close()

	type bustedSeat struct {
		tableID int64
		userID  int64
		amount  decimal.Decimal
	}
	items := make([]bustedSeat, 0)
	for rows.Next() {
		var (
			item   bustedSeat
			minStr string
			maxStr string
		)
		if err := rows.Scan(&item.tableID, &item.userID, &minStr, &maxStr); err != nil {
			return 0, fmt.Errorf("scan busted poker bot: %w", err)
		}
		minBuyIn, err := decimal.NewFromString(minStr)
		if err != nil {
			return 0, err
		}
		maxBuyIn, err := decimal.NewFromString(maxStr)
		if err != nil {
			return 0, err
		}
		item.amount = defaultRebuyAmount(minBuyIn, maxBuyIn)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	rebought := 0
	for _, item := range items {
		if err := EnsureBotBalance(ctx, s.pool, s.walletService, item.userID, item.amount); err != nil {
			return rebought, err
		}
		if err := rebuyer.RebuyBot(ctx, item.tableID, item.userID, item.amount); err == nil {
			rebought++
		}
	}
	return rebought, nil
}

func EnsureBotBalance(ctx context.Context, pool *pgxpool.Pool, walletService *wallet.Service, botID int64, minAmount decimal.Decimal) error {
	if pool == nil || walletService == nil || !minAmount.GreaterThan(decimal.Zero) {
		return nil
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bot topup tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		isBot  bool
		balStr string
	)
	err = tx.QueryRow(ctx, `
		SELECT u.is_bot, w.balance::text
		FROM users u
		JOIN wallets w ON w.user_id = u.id
		WHERE u.id = $1
		FOR UPDATE OF w
	`, botID).Scan(&isBot, &balStr)
	if err != nil {
		return fmt.Errorf("lock bot wallet %d: %w", botID, err)
	}
	if !isBot {
		return fmt.Errorf("user %d is not a dev bot", botID)
	}

	bal, err := decimal.NewFromString(balStr)
	if err != nil {
		return fmt.Errorf("parse bot wallet balance: %w", err)
	}
	if bal.GreaterThanOrEqual(minAmount) {
		return nil
	}

	topUp := minAmount.Sub(bal).Add(decimal.NewFromInt(100)).Round(moneyScale)
	if err := walletService.CreditBonusTxWithKey(ctx, tx, botID, topUp, txTypeDeposit, 0, ""); err != nil {
		return fmt.Errorf("credit bot topup: %w", err)
	}
	return tx.Commit(ctx)
}

func listBotIDs(ctx context.Context, pool *pgxpool.Pool) ([]int64, error) {
	if pool == nil {
		return nil, nil
	}
	rows, err := pool.Query(ctx, `
		SELECT id
		FROM users
		WHERE is_bot = TRUE AND is_blocked = FALSE
		ORDER BY elo_rating DESC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list dev bot ids: %w", err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan bot id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func isBotUser(ctx context.Context, pool *pgxpool.Pool, userID int64) bool {
	if pool == nil || userID <= 0 {
		return false
	}
	var isBot bool
	err := pool.QueryRow(ctx, "SELECT is_bot FROM users WHERE id = $1", userID).Scan(&isBot)
	return err == nil && isBot
}

func parseMoney(raw string) (decimal.Decimal, error) {
	v, err := decimal.NewFromString(raw)
	if err != nil || !v.GreaterThan(decimal.Zero) {
		return decimal.Zero, fmt.Errorf("invalid positive amount %q", raw)
	}
	return v.Round(moneyScale), nil
}

func deterministicHash(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func weekStartUTC(now time.Time) time.Time {
	u := now.UTC()
	weekdayOffset := (int(u.Weekday()) + 6) % 7
	return time.Date(u.Year(), u.Month(), u.Day()-weekdayOffset, 0, 0, 0, 0, time.UTC)
}

func clampedPastTime(now time.Time, minTime time.Time, minutesAgo int) time.Time {
	if minutesAgo <= 0 {
		minutesAgo = 10
	}
	candidate := now.UTC().Add(-time.Duration(minutesAgo) * time.Minute)
	if candidate.Before(minTime) {
		return minTime
	}
	return candidate
}

func defaultRebuyAmount(minBuyIn decimal.Decimal, maxBuyIn decimal.Decimal) decimal.Decimal {
	mid := minBuyIn.Add(maxBuyIn).Div(decimal.NewFromInt(2)).Round(2)
	if mid.LessThan(minBuyIn) {
		return minBuyIn.Round(moneyScale)
	}
	if mid.GreaterThan(maxBuyIn) {
		return maxBuyIn.Round(moneyScale)
	}
	return mid.Round(moneyScale)
}

func cryptoRandInt(max int) int {
	if max <= 1 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0
	}
	return int(n.Int64())
}

func randomDelay(minDelay time.Duration, maxDelay time.Duration) time.Duration {
	if maxDelay <= minDelay {
		return minDelay
	}
	span := int(maxDelay - minDelay)
	if span <= 0 {
		return minDelay
	}
	return minDelay + time.Duration(cryptoRandInt(span+1))
}
