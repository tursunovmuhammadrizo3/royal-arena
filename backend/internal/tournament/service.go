package tournament

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/wallet"
)

const (
	statusScheduled = "scheduled"
	statusActive    = "active"
	statusFinished  = "finished"
	statusCanceled  = "canceled"

	slotPending  = "pending"
	slotActive   = "active"
	slotFinished = "finished"

	txTypeTournamentEntry  = "tournament_entry"
	txTypeTournamentPrize  = "tournament_prize"
	txTypeTournamentRefund = "tournament_refund"

	defaultCheckInterval = 15 * time.Second
	moneyScale     int32 = 9
)

var (
	ErrTournamentNotFound  = errors.New("tournament not found")
	ErrTournamentNotOpen   = errors.New("tournament registration is closed")
	ErrTournamentFull      = errors.New("tournament is full")
	ErrAlreadyJoined         = errors.New("already joined tournament")
	ErrInvalidStatusFilter   = errors.New("invalid status filter")
	ErrTournamentNotCanceled = errors.New("tournament cannot be canceled")
	ErrInsufficientTickets   = errors.New("insufficient freeroll tickets")

	decimalSeventy = decimal.NewFromInt(70)
)

type BracketMatch struct {
	Round    int    `json:"round"`
	Slot     int    `json:"slot"`
	MatchID  int64  `json:"match_id,omitempty"`
	Player1  int64  `json:"player1,omitempty"`
	Player2  int64  `json:"player2,omitempty"`
	WinnerID int64  `json:"winner_id,omitempty"`
	LoserID  int64  `json:"loser_id,omitempty"`
	IsBye    bool   `json:"is_bye,omitempty"`
	Status   string `json:"status"`
}

type BracketData struct {
	Players     []int64          `json:"players"`
	Size        int              `json:"size,omitempty"`
	TotalRounds int              `json:"total_rounds,omitempty"`
	Rounds      [][]BracketMatch `json:"rounds,omitempty"`
	ChampionID  int64            `json:"champion_id,omitempty"`
	RunnerUpID  int64            `json:"runner_up_id,omitempty"`
}

type Tournament struct {
	ID            int64       `json:"id"`
	GameID        int16       `json:"game_id"`
	GameCode      string      `json:"game_code"`
	GameName      string      `json:"game_name"`
	Title         string      `json:"title"`
	EntryFee      string      `json:"entry_fee"`
	PrizePool     string      `json:"prize_pool"`
	MaxPlayers    int         `json:"max_players"`
	PlayerCount   int         `json:"player_count"`
	Status        string      `json:"status"`
	StartsAt      time.Time   `json:"starts_at"`
	BracketData   BracketData `json:"bracket_data"`
	CreatedAt     time.Time   `json:"created_at"`
}

type PrizeBreakdown struct {
	Commission  decimal.Decimal
	NetPool     decimal.Decimal
	FirstPrize  decimal.Decimal
	SecondPrize decimal.Decimal
}

type readySlot struct {
	round   int
	slot    int
	player1 int64
	player2 int64
}

type prizePayout struct {
	userID int64
	amount decimal.Decimal
}

type Service struct {
	pool          *pgxpool.Pool
	walletService *wallet.Service
	matchManager  *engine.MatchManager
	checkInterval time.Duration
	logger        *slog.Logger
}

func NewService(pool *pgxpool.Pool, walletService *wallet.Service, matchManager *engine.MatchManager, checkInterval time.Duration, logger *slog.Logger) *Service {
	if checkInterval <= 0 {
		checkInterval = defaultCheckInterval
	}
	return &Service{
		pool:          pool,
		walletService: walletService,
		matchManager:  matchManager,
		checkInterval: checkInterval,
		logger:        logger,
	}
}

func (s *Service) ListTournaments(ctx context.Context, rawStatus string) ([]Tournament, error) {
	status := strings.ToLower(strings.TrimSpace(rawStatus))
	if status != "" && status != statusScheduled && status != statusActive && status != statusFinished {
		return nil, ErrInvalidStatusFilter
	}
	return s.listByStatus(ctx, status, false)
}

func (s *Service) ListAllTournaments(ctx context.Context, rawStatus string) ([]Tournament, error) {
	status := strings.ToLower(strings.TrimSpace(rawStatus))
	if status != "" && status != statusScheduled && status != statusActive && status != statusFinished && status != statusCanceled {
		return nil, ErrInvalidStatusFilter
	}
	return s.listByStatus(ctx, status, true)
}

func (s *Service) listByStatus(ctx context.Context, status string, includeCanceled bool) ([]Tournament, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.game_id, g.code, g.name, t.title, t.entry_fee::text, t.prize_pool::text,
		       t.max_players, t.status, t.starts_at, t.bracket_data, t.created_at
		FROM tournaments t
		JOIN games g ON g.id = t.game_id
		WHERE ($1 = '' AND ($5 OR t.status IN ($2, $3, $4))) OR t.status = $1
		ORDER BY t.starts_at ASC, t.id DESC
	`, status, statusScheduled, statusActive, statusFinished, includeCanceled)
	if err != nil {
		return nil, fmt.Errorf("list tournaments: %w", err)
	}
	defer rows.Close()

	items := make([]Tournament, 0)
	for rows.Next() {
		item, err := scanTournament(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tournaments: %w", err)
	}

	return items, nil
}

func (s *Service) CancelTournament(ctx context.Context, tournamentID int64) (Tournament, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tournament{}, fmt.Errorf("begin cancel tournament tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		status     string
		entryStr   string
		bracketRaw []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT status, entry_fee::text, bracket_data
		FROM tournaments
		WHERE id = $1
		FOR UPDATE
	`, tournamentID).Scan(&status, &entryStr, &bracketRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tournament{}, ErrTournamentNotFound
	}
	if err != nil {
		return Tournament{}, fmt.Errorf("lock tournament for cancel: %w", err)
	}
	if status != statusScheduled && status != statusActive {
		return Tournament{}, ErrTournamentNotCanceled
	}

	bracket, err := decodeBracket(bracketRaw)
	if err != nil {
		return Tournament{}, err
	}
	entryFee, err := decimal.NewFromString(entryStr)
	if err != nil {
		return Tournament{}, fmt.Errorf("parse tournament entry fee: %w", err)
	}

	sortedPlayers := slices.Clone(bracket.Players)
	slices.Sort(sortedPlayers)

	for _, uid := range sortedPlayers {
		if entryFee.IsZero() {
			if _, err := tx.Exec(ctx, "UPDATE users SET freeroll_tickets = freeroll_tickets + 1 WHERE id = $1", uid); err != nil {
				return Tournament{}, fmt.Errorf("refund freeroll ticket: %w", err)
			}
			continue
		}
		if status == statusScheduled {
			if err := s.walletService.RefundStakeTx(ctx, tx, uid, entryFee, tournamentID); err != nil {
				return Tournament{}, err
			}
		} else {
			if err := s.walletService.CreditBonusTx(ctx, tx, uid, entryFee, txTypeTournamentRefund, tournamentID); err != nil {
				return Tournament{}, err
			}
		}
	}

	if _, err := tx.Exec(ctx, "UPDATE tournaments SET status = $1, prize_pool = 0 WHERE id = $2", statusCanceled, tournamentID); err != nil {
		return Tournament{}, fmt.Errorf("cancel tournament: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Tournament{}, fmt.Errorf("commit cancel tournament tx: %w", err)
	}

	s.logger.Info("tournament_canceled_by_admin", "tournament_id", tournamentID, "refunded_count", len(sortedPlayers))
	return s.GetTournament(ctx, tournamentID)
}

func (s *Service) GetTournament(ctx context.Context, tournamentID int64) (Tournament, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT t.id, t.game_id, g.code, g.name, t.title, t.entry_fee::text, t.prize_pool::text,
		       t.max_players, t.status, t.starts_at, t.bracket_data, t.created_at
		FROM tournaments t
		JOIN games g ON g.id = t.game_id
		WHERE t.id = $1
	`, tournamentID)

	item, err := scanTournament(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tournament{}, ErrTournamentNotFound
	}
	if err != nil {
		return Tournament{}, err
	}
	return item, nil
}

func (s *Service) JoinTournament(ctx context.Context, tournamentID int64, userID int64) (Tournament, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tournament{}, fmt.Errorf("begin join tournament tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		status     string
		entryStr   string
		poolStr    string
		maxPlayers int
		isDue      bool
		bracketRaw []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT status, entry_fee::text, prize_pool::text, max_players, (starts_at <= NOW()), bracket_data
		FROM tournaments
		WHERE id = $1
		FOR UPDATE
	`, tournamentID).Scan(&status, &entryStr, &poolStr, &maxPlayers, &isDue, &bracketRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tournament{}, ErrTournamentNotFound
	}
	if err != nil {
		return Tournament{}, fmt.Errorf("lock tournament for join: %w", err)
	}

	if status != statusScheduled || isDue {
		return Tournament{}, ErrTournamentNotOpen
	}

	bracket, err := decodeBracket(bracketRaw)
	if err != nil {
		return Tournament{}, err
	}
	if slices.Contains(bracket.Players, userID) {
		return Tournament{}, ErrAlreadyJoined
	}
	if len(bracket.Players) >= maxPlayers {
		return Tournament{}, ErrTournamentFull
	}

	entryFee, err := decimal.NewFromString(entryStr)
	if err != nil {
		return Tournament{}, fmt.Errorf("parse entry fee: %w", err)
	}
	prizePool, err := decimal.NewFromString(poolStr)
	if err != nil {
		return Tournament{}, fmt.Errorf("parse prize pool: %w", err)
	}

	newPrizePool := prizePool
	if entryFee.IsZero() {
		var tickets int
		if err := tx.QueryRow(ctx, "SELECT freeroll_tickets FROM users WHERE id = $1 FOR UPDATE", userID).Scan(&tickets); err != nil {
			return Tournament{}, fmt.Errorf("lock user freeroll tickets: %w", err)
		}
		if tickets < 1 {
			return Tournament{}, ErrInsufficientTickets
		}
		if _, err := tx.Exec(ctx, "UPDATE users SET freeroll_tickets = freeroll_tickets - 1 WHERE id = $1", userID); err != nil {
			return Tournament{}, fmt.Errorf("consume freeroll ticket: %w", err)
		}
	} else {
		if err := s.walletService.LockStakeTx(ctx, tx, userID, entryFee, tournamentID); err != nil {
			return Tournament{}, err
		}
		newPrizePool = prizePool.Add(entryFee)
	}

	bracket.Players = append(bracket.Players, userID)
	isFull := len(bracket.Players) >= maxPlayers
	updatedRaw, err := json.Marshal(bracket)
	if err != nil {
		return Tournament{}, fmt.Errorf("encode bracket data: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE tournaments
		SET prize_pool = $1, bracket_data = $2
		WHERE id = $3
	`, newPrizePool.StringFixed(moneyScale), updatedRaw, tournamentID); err != nil {
		return Tournament{}, fmt.Errorf("update tournament on join: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO tournament_participants (tournament_id, user_id)
		VALUES ($1, $2)
		ON CONFLICT (tournament_id, user_id) DO NOTHING
	`, tournamentID, userID); err != nil {
		return Tournament{}, fmt.Errorf("insert tournament participant: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Tournament{}, fmt.Errorf("commit join tournament tx: %w", err)
	}

	if isFull {
		if err := s.startOrCancelTournament(ctx, tournamentID); err != nil {
			s.logger.Error("tournament_instant_start_failed", "tournament_id", tournamentID, "error", err)
		}
	}

	return s.GetTournament(ctx, tournamentID)
}

func (s *Service) StartScheduler(ctx context.Context) {
	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	s.logger.Info("tournament_scheduler_started", "interval", s.checkInterval.String())

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("tournament_scheduler_stopped")
			return
		case <-ticker.C:
			cycleCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if err := s.ProcessDueTournaments(cycleCtx); err != nil {
				s.logger.Error("tournament_scheduler_cycle_failed", "error", err)
			}
			cancel()
		}
	}
}

func (s *Service) ProcessDueTournaments(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `
		SELECT id
		FROM tournaments
		WHERE status = $1
		  AND (
		    starts_at <= NOW()
		    OR jsonb_array_length(
		      CASE WHEN jsonb_typeof(bracket_data->'players') = 'array'
		           THEN bracket_data->'players'
		           ELSE '[]'::jsonb
		      END
		    ) >= max_players
		  )
		ORDER BY starts_at ASC, id ASC
		LIMIT 20
	`, statusScheduled)
	if err != nil {
		return fmt.Errorf("query due tournaments: %w", err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("scan due tournament id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate due tournament ids: %w", err)
	}

	for _, id := range ids {
		if err := s.startOrCancelTournament(ctx, id); err != nil {
			s.logger.Error("process_due_tournament_failed", "tournament_id", id, "error", err)
		}
	}
	return nil
}

func (s *Service) startOrCancelTournament(ctx context.Context, tournamentID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tournament start tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		gameCode   string
		status     string
		entryStr   string
		maxPlayers int
		isDue      bool
		bracketRaw []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT g.code, t.status, t.entry_fee::text, t.max_players, (t.starts_at <= NOW()), t.bracket_data
		FROM tournaments t
		JOIN games g ON g.id = t.game_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, tournamentID).Scan(&gameCode, &status, &entryStr, &maxPlayers, &isDue, &bracketRaw)
	if errors.Is(err, pgx.ErrNoRows) || status != statusScheduled {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock due tournament: %w", err)
	}

	bracket, err := decodeBracket(bracketRaw)
	if err != nil {
		return err
	}
	if !isDue && len(bracket.Players) < maxPlayers {
		return nil
	}
	entryFee, err := decimal.NewFromString(entryStr)
	if err != nil {
		return fmt.Errorf("parse tournament entry fee: %w", err)
	}

	sortedPlayers := slices.Clone(bracket.Players)
	slices.Sort(sortedPlayers)

	if len(bracket.Players) < 2 {
		for _, uid := range sortedPlayers {
			if entryFee.IsZero() {
				if _, err := tx.Exec(ctx, "UPDATE users SET freeroll_tickets = freeroll_tickets + 1 WHERE id = $1", uid); err != nil {
					return fmt.Errorf("refund freeroll ticket: %w", err)
				}
				continue
			}
			if err := s.walletService.RefundStakeTx(ctx, tx, uid, entryFee, tournamentID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE tournaments SET status = $1, prize_pool = 0 WHERE id = $2", statusCanceled, tournamentID); err != nil {
			return fmt.Errorf("cancel tournament: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit cancel tournament tx: %w", err)
		}
		s.logger.Info("tournament_canceled_not_enough_players", "tournament_id", tournamentID, "refunded_count", len(sortedPlayers))
		return nil
	}

	if !entryFee.IsZero() {
		for _, uid := range sortedPlayers {
			if err := s.walletService.ConsumeLockedTx(ctx, tx, uid, entryFee, txTypeTournamentEntry, tournamentID); err != nil {
				return err
			}
		}
	}

	newBracket, err := buildBracket(bracket.Players)
	if err != nil {
		return err
	}
	for i, uid := range newBracket.Players {
		if _, err := tx.Exec(ctx, `
			INSERT INTO tournament_participants (tournament_id, user_id, seed)
			VALUES ($1, $2, $3)
			ON CONFLICT (tournament_id, user_id) DO UPDATE SET seed = EXCLUDED.seed
		`, tournamentID, uid, i+1); err != nil {
			return fmt.Errorf("update tournament seed: %w", err)
		}
	}
	encoded, err := json.Marshal(newBracket)
	if err != nil {
		return fmt.Errorf("encode built bracket: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE tournaments
		SET status = $1, bracket_data = $2
		WHERE id = $3
	`, statusActive, encoded, tournamentID); err != nil {
		return fmt.Errorf("activate tournament: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tournament start tx: %w", err)
	}

	s.logger.Info("tournament_started", "tournament_id", tournamentID, "players", len(bracket.Players), "game", gameCode)
	return s.launchReadyMatches(ctx, tournamentID, gameCode, findReadySlots(newBracket))
}

func (s *Service) OnMatchFinished(ctx context.Context, matchID int64, result engine.Result) {
	if err := s.advanceBracket(ctx, matchID, result); err != nil {
		s.logger.Error("tournament_advance_failed", "match_id", matchID, "error", err)
	}
}

func (s *Service) advanceBracket(ctx context.Context, matchID int64, result engine.Result) error {
	var tournamentID *int64
	err := s.pool.QueryRow(ctx, "SELECT tournament_id FROM matches WHERE id = $1", matchID).Scan(&tournamentID)
	if errors.Is(err, pgx.ErrNoRows) || tournamentID == nil {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lookup match tournament: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bracket advance tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		gameCode      string
		commissionStr string
		poolStr       string
		status        string
		bracketRaw    []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT g.code, g.commission_pct::text, t.prize_pool::text, t.status, t.bracket_data
		FROM tournaments t
		JOIN games g ON g.id = t.game_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, *tournamentID).Scan(&gameCode, &commissionStr, &poolStr, &status, &bracketRaw)
	if errors.Is(err, pgx.ErrNoRows) || status != statusActive {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock tournament for advance: %w", err)
	}

	bracket, err := decodeBracket(bracketRaw)
	if err != nil {
		return err
	}

	roundIdx, slotIdx, found := findMatchSlot(bracket, matchID)
	if !found {
		return nil
	}

	current := &bracket.Rounds[roundIdx][slotIdx]
	if current.Status == slotFinished {
		return nil
	}

	var ready []readySlot
	if result.IsDraw {
		current.MatchID = 0
		current.Status = slotPending
		ready = []readySlot{{
			round:   roundIdx,
			slot:    slotIdx,
			player1: current.Player1,
			player2: current.Player2,
		}}
	} else {
		if result.WinnerID <= 0 || (result.WinnerID != current.Player1 && result.WinnerID != current.Player2) {
			return fmt.Errorf("invalid winner %d for match %d", result.WinnerID, matchID)
		}
		loserID := current.Player1
		if result.WinnerID == current.Player1 {
			loserID = current.Player2
		}
		current.WinnerID = result.WinnerID
		current.LoserID = loserID
		current.Status = slotFinished

		if _, err := tx.Exec(ctx, `
			UPDATE tournament_participants
			SET eliminated = TRUE
			WHERE tournament_id = $1 AND user_id = $2
		`, *tournamentID, loserID); err != nil {
			return fmt.Errorf("mark participant eliminated: %w", err)
		}

		if roundIdx < len(bracket.Rounds)-1 {
			nextRound := roundIdx + 1
			nextIdx := slotIdx / 2
			nextSlot := &bracket.Rounds[nextRound][nextIdx]
			if slotIdx%2 == 0 {
				nextSlot.Player1 = result.WinnerID
			} else {
				nextSlot.Player2 = result.WinnerID
			}
			if isSlotReady(*nextSlot) {
				ready = []readySlot{{
					round:   nextRound,
					slot:    nextIdx,
					player1: nextSlot.Player1,
					player2: nextSlot.Player2,
				}}
			}
		} else {
			bracket.ChampionID = result.WinnerID
			bracket.RunnerUpID = loserID

			prizePool, err := decimal.NewFromString(poolStr)
			if err != nil {
				return fmt.Errorf("parse prize pool: %w", err)
			}
			commissionPct, err := decimal.NewFromString(commissionStr)
			if err != nil {
				return fmt.Errorf("parse commission pct: %w", err)
			}

			prizes := calculatePrizes(prizePool, commissionPct, len(bracket.Players))
			payouts := make([]prizePayout, 0, 2)
			if prizes.FirstPrize.IsPositive() {
				payouts = append(payouts, prizePayout{userID: result.WinnerID, amount: prizes.FirstPrize})
			}
			if prizes.SecondPrize.IsPositive() && loserID > 0 {
				payouts = append(payouts, prizePayout{userID: loserID, amount: prizes.SecondPrize})
			}
			slices.SortFunc(payouts, func(a prizePayout, b prizePayout) int {
				if a.userID < b.userID {
					return -1
				}
				if a.userID > b.userID {
					return 1
				}
				return 0
			})
			for _, p := range payouts {
				if err := s.walletService.CreditBonusTx(ctx, tx, p.userID, p.amount, txTypeTournamentPrize, *tournamentID); err != nil {
					return err
				}
			}
			status = statusFinished
			s.logger.Info("tournament_finished",
				"tournament_id", *tournamentID,
				"champion_id", result.WinnerID,
				"runner_up_id", loserID,
				"first_prize", prizes.FirstPrize.StringFixed(moneyScale),
				"second_prize", prizes.SecondPrize.StringFixed(moneyScale),
				"commission", prizes.Commission.StringFixed(moneyScale),
			)
		}
	}

	encoded, err := json.Marshal(bracket)
	if err != nil {
		return fmt.Errorf("encode updated bracket: %w", err)
	}

	if _, err := tx.Exec(ctx, "UPDATE tournaments SET status = $1, bracket_data = $2 WHERE id = $3", status, encoded, *tournamentID); err != nil {
		return fmt.Errorf("update tournament bracket: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit bracket advance tx: %w", err)
	}

	if len(ready) > 0 && s.matchManager != nil {
		return s.launchReadyMatches(ctx, *tournamentID, gameCode, ready)
	}
	return nil
}

func (s *Service) launchReadyMatches(ctx context.Context, tournamentID int64, gameCode string, slots []readySlot) error {
	if s.matchManager == nil || len(slots) == 0 {
		return nil
	}
	for _, rs := range slots {
		matchInfo, err := s.matchManager.StartTournamentMatch(ctx, tournamentID, gameCode, rs.player1, rs.player2)
		if err != nil {
			s.logger.Error("tournament_match_launch_failed", "tournament_id", tournamentID, "round", rs.round+1, "slot", rs.slot, "error", err)
			continue
		}
		if err := s.recordSlotMatchID(ctx, tournamentID, rs.round, rs.slot, matchInfo.ID); err != nil {
			s.logger.Error("tournament_record_match_id_failed", "tournament_id", tournamentID, "match_id", matchInfo.ID, "error", err)
		}
	}
	return nil
}

func (s *Service) recordSlotMatchID(ctx context.Context, tournamentID int64, roundIdx int, slotIdx int, matchID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT bracket_data FROM tournaments WHERE id = $1 FOR UPDATE", tournamentID).Scan(&raw); err != nil {
		return err
	}
	bracket, err := decodeBracket(raw)
	if err != nil {
		return err
	}
	updated := false
	if roundIdx < len(bracket.Rounds) && slotIdx < len(bracket.Rounds[roundIdx]) {
		slot := &bracket.Rounds[roundIdx][slotIdx]
		if slot.Status == slotPending && slot.MatchID == 0 {
			slot.MatchID = matchID
			slot.Status = slotActive
			updated = true
		}
	}
	if !updated {
		return nil
	}

	encoded, err := json.Marshal(bracket)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE tournaments SET bracket_data = $1 WHERE id = $2", encoded, tournamentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE matches SET tournament_round = $1, tournament_slot = $2 WHERE id = $3", roundIdx+1, slotIdx, matchID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func buildBracket(players []int64) (BracketData, error) {
	shuffled := slices.Clone(players)
	for i := len(shuffled) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return BracketData{}, fmt.Errorf("shuffle tournament players: %w", err)
		}
		j := int(jBig.Int64())
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	}

	size := nextPowerOfTwo(len(shuffled))
	totalRounds := 0
	for s := size; s > 1; s /= 2 {
		totalRounds++
	}

	rounds := make([][]BracketMatch, totalRounds)
	for r := range totalRounds {
		slotCount := size >> (r + 1)
		rounds[r] = make([]BracketMatch, slotCount)
		for s := range slotCount {
			rounds[r][s] = BracketMatch{
				Round:  r + 1,
				Slot:   s,
				Status: slotPending,
			}
		}
	}

	byeCount := size - len(shuffled)
	playerCursor := 0
	for s := range rounds[0] {
		if s < byeCount {
			p1 := shuffled[playerCursor]
			playerCursor++
			rounds[0][s].Player1 = p1
			rounds[0][s].WinnerID = p1
			rounds[0][s].IsBye = true
			rounds[0][s].Status = slotFinished
			if totalRounds > 1 {
				if s%2 == 0 {
					rounds[1][s/2].Player1 = p1
				} else {
					rounds[1][s/2].Player2 = p1
				}
			}
			continue
		}
		rounds[0][s].Player1 = shuffled[playerCursor]
		rounds[0][s].Player2 = shuffled[playerCursor+1]
		playerCursor += 2
	}

	return BracketData{
		Players:     shuffled,
		Size:        size,
		TotalRounds: totalRounds,
		Rounds:      rounds,
	}, nil
}

func calculatePrizes(prizePool decimal.Decimal, commissionPct decimal.Decimal, playerCount int) PrizeBreakdown {
	commission := prizePool.Mul(commissionPct).Shift(-2).Round(moneyScale)
	netPool := prizePool.Sub(commission)
	if playerCount <= 2 {
		return PrizeBreakdown{
			Commission:  commission,
			NetPool:     netPool,
			FirstPrize:  netPool,
			SecondPrize: decimal.Zero,
		}
	}
	first := netPool.Mul(decimalSeventy).Shift(-2).Round(moneyScale)
	second := netPool.Sub(first)
	return PrizeBreakdown{
		Commission:  commission,
		NetPool:     netPool,
		FirstPrize:  first,
		SecondPrize: second,
	}
}

func isSlotReady(slot BracketMatch) bool {
	return slot.Status == slotPending && slot.MatchID == 0 && slot.Player1 > 0 && slot.Player2 > 0
}

func findReadySlots(bracket BracketData) []readySlot {
	ready := make([]readySlot, 0)
	for r, round := range bracket.Rounds {
		for s, slot := range round {
			if isSlotReady(slot) {
				ready = append(ready, readySlot{
					round:   r,
					slot:    s,
					player1: slot.Player1,
					player2: slot.Player2,
				})
			}
		}
	}
	return ready
}

func findMatchSlot(bracket BracketData, matchID int64) (int, int, bool) {
	for r, round := range bracket.Rounds {
		for s, slot := range round {
			if slot.MatchID == matchID {
				return r, s, true
			}
		}
	}
	return 0, 0, false
}

func decodeBracket(raw []byte) (BracketData, error) {
	var data BracketData
	if len(raw) == 0 {
		data.Players = make([]int64, 0)
		return data, nil
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return BracketData{}, fmt.Errorf("decode bracket data: %w", err)
	}
	if data.Players == nil {
		data.Players = make([]int64, 0)
	}
	return data, nil
}

func nextPowerOfTwo(n int) int {
	p := 1
	for p < n {
		p *= 2
	}
	return p
}

func scanTournament(scanner interface{ Scan(dest ...any) error }) (Tournament, error) {
	var (
		item       Tournament
		entryStr   string
		poolStr    string
		bracketRaw []byte
	)
	if err := scanner.Scan(
		&item.ID,
		&item.GameID,
		&item.GameCode,
		&item.GameName,
		&item.Title,
		&entryStr,
		&poolStr,
		&item.MaxPlayers,
		&item.Status,
		&item.StartsAt,
		&bracketRaw,
		&item.CreatedAt,
	); err != nil {
		return Tournament{}, err
	}

	entryFee, err := decimal.NewFromString(entryStr)
	if err != nil {
		return Tournament{}, fmt.Errorf("parse entry fee: %w", err)
	}
	prizePool, err := decimal.NewFromString(poolStr)
	if err != nil {
		return Tournament{}, fmt.Errorf("parse prize pool: %w", err)
	}
	bracket, err := decodeBracket(bracketRaw)
	if err != nil {
		return Tournament{}, err
	}

	item.EntryFee = entryFee.StringFixed(moneyScale)
	item.PrizePool = prizePool.StringFixed(moneyScale)
	item.BracketData = bracket
	item.PlayerCount = len(bracket.Players)
	return item, nil
}
