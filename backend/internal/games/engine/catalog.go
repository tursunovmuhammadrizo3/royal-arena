package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	defaultChessTimeControlSec = 300
	defaultHistoryScope        = "all"
)

var (
	ErrInvalidScope = errors.New("scope must be all or mine")
	validGameCodes  = []string{"checkers", "bura", "chess", "poker"}
)

type PokerLiveProvider interface {
	LiveTableSnapshot(tableID int64) (potTotal string, handNumber int64, spectatorCount int, ok bool)
}

type LiveMatchPlayer struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	ELORating   int    `json:"elo_rating"`
	Seat        int    `json:"seat"`
}

type LiveMatchItem struct {
	MatchID             int64             `json:"match_id"`
	TableID             int64             `json:"table_id,omitempty"`
	GameCode            string            `json:"game_code"`
	Name                string            `json:"name,omitempty"`
	MaxSeats            int               `json:"max_seats,omitempty"`
	SmallBlind          string            `json:"small_blind,omitempty"`
	BigBlind            string            `json:"big_blind,omitempty"`
	MinBuyIn            string            `json:"min_buy_in,omitempty"`
	MaxBuyIn            string            `json:"max_buy_in,omitempty"`
	OccupiedSeats       int               `json:"occupied_seats,omitempty"`
	ActivePlayers       int               `json:"active_players,omitempty"`
	HandNumber          int64             `json:"hand_number,omitempty"`
	Players             []LiveMatchPlayer `json:"players"`
	StakeAmount         string            `json:"stake_amount"`
	PotAmount           string            `json:"pot_amount"`
	NetPayout           string            `json:"net_payout,omitempty"`
	TimeControlSec      int               `json:"time_control_sec"`
	WhiteTimeMs         int64             `json:"white_time_ms"`
	BlackTimeMs         int64             `json:"black_time_ms"`
	TurnStartedAtUnixMs int64             `json:"turn_started_at_unix_ms"`
	SpectatorCount      int               `json:"spectator_count"`
	IsFreeGame          bool              `json:"is_free_game,omitempty"`
	StartedAt           time.Time         `json:"started_at"`
}

type GameHistoryItem struct {
	MatchID        int64             `json:"match_id"`
	TableID        int64             `json:"table_id,omitempty"`
	GameCode       string            `json:"game_code"`
	Players        []LiveMatchPlayer `json:"players"`
	WinnerID       *int64            `json:"winner_id,omitempty"`
	WinnerUsername string            `json:"winner_username"`
	IsDraw         bool              `json:"is_draw"`
	IsFreeGame     bool              `json:"is_free_game,omitempty"`
	StakeAmount    string            `json:"stake_amount"`
	PotAmount      string            `json:"pot_amount"`
	PayoutAmount   string            `json:"payout_amount"`
	NetPayout      string            `json:"net_payout"`
	RNGSeedHash    string            `json:"rng_seed_hash"`
	FinishedAt     time.Time         `json:"finished_at"`
}

func (m *MatchManager) SetPokerLiveProvider(provider PokerLiveProvider) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pokerLive = provider
}

func (m *MatchManager) getPokerLiveProvider() PokerLiveProvider {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pokerLive
}

func (m *MatchManager) ListLiveByGame(ctx context.Context, rawGameCode string) ([]LiveMatchItem, error) {
	code := normalizeGameCode(rawGameCode)
	if !slices.Contains(validGameCodes, code) {
		return nil, ErrGameUnavailable
	}
	if code == "poker" {
		return m.listLivePokerTables(ctx)
	}
	return m.listLiveDuelMatches(ctx, code)
}

func (m *MatchManager) ListHistoryByGame(ctx context.Context, rawGameCode string, userID int64, rawScope string, limit int) ([]GameHistoryItem, error) {
	code := normalizeGameCode(rawGameCode)
	if !slices.Contains(validGameCodes, code) {
		return nil, ErrGameUnavailable
	}
	scope := strings.ToLower(strings.TrimSpace(rawScope))
	if scope == "" {
		scope = defaultHistoryScope
	}
	if scope != "all" && scope != "mine" {
		return nil, ErrInvalidScope
	}
	if code == "poker" {
		return m.listPokerHistoryByGame(ctx, userID, scope, limit)
	}
	return m.listDuelHistoryByGame(ctx, code, userID, scope, limit)
}

func (m *MatchManager) listLiveDuelMatches(ctx context.Context, gameCode string) ([]LiveMatchItem, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT m.id, g.code, g.commission_pct::text, m.stake_amount::text,
		       m.time_control_sec, m.white_time_ms, m.black_time_ms, m.is_free_game, m.created_at
		FROM matches m
		JOIN games g ON g.id = m.game_id
		WHERE g.code = $1 AND m.status = $2
		ORDER BY m.created_at DESC, m.id DESC
	`, gameCode, statusActive)
	if err != nil {
		return nil, fmt.Errorf("list live matches for %s: %w", gameCode, err)
	}
	defer rows.Close()

	items := make([]LiveMatchItem, 0)
	matchIDs := make([]int64, 0)
	for rows.Next() {
		var (
			item     LiveMatchItem
			commStr  string
			stakeStr string
		)
		if err := rows.Scan(
			&item.MatchID,
			&item.GameCode,
			&commStr,
			&stakeStr,
			&item.TimeControlSec,
			&item.WhiteTimeMs,
			&item.BlackTimeMs,
			&item.IsFreeGame,
			&item.StartedAt,
		); err != nil {
			return nil, fmt.Errorf("scan live match: %w", err)
		}
		stake, err := decimal.NewFromString(stakeStr)
		if err != nil {
			return nil, fmt.Errorf("parse live match stake: %w", err)
		}
		commPct, err := decimal.NewFromString(commStr)
		if err != nil {
			return nil, fmt.Errorf("parse live match commission: %w", err)
		}
		item.StakeAmount = stake.StringFixed(moneyScale)
		item.PotAmount, item.NetPayout = calculatePotAndNetPayout(stake, commPct)
		item.Players = make([]LiveMatchPlayer, 0, 2)

		if am := m.getActiveMatch(item.MatchID); am != nil {
			am.mu.Lock()
			tc, whiteMs, blackMs, turnStartMs := readClockState(am.game)
			if tc > 0 {
				item.TimeControlSec = tc
				item.WhiteTimeMs = whiteMs
				item.BlackTimeMs = blackMs
				item.TurnStartedAtUnixMs = turnStartMs
			}
			item.SpectatorCount = len(am.spectators)
			am.mu.Unlock()
		}

		items = append(items, item)
		matchIDs = append(matchIDs, item.MatchID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate live matches: %w", err)
	}
	if len(matchIDs) == 0 {
		return items, nil
	}

	playersByMatch, err := m.loadMatchPlayersMap(ctx, matchIDs)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if ps, ok := playersByMatch[items[i].MatchID]; ok {
			items[i].Players = ps
		}
	}
	return items, nil
}

func (m *MatchManager) listLivePokerTables(ctx context.Context) ([]LiveMatchItem, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT pt.id, pt.name, pt.max_seats,
		       pt.small_blind::text, pt.big_blind::text,
		       pt.min_buy_in::text, pt.max_buy_in::text,
		       pt.is_free_game,
		       COUNT(pts.user_id) AS occupied_seats,
		       COUNT(pts.user_id) FILTER (WHERE pts.is_sitting_out = FALSE AND pts.stack > 0) AS active_players,
		       MIN(pts.joined_at) AS started_at
		FROM poker_tables pt
		JOIN poker_table_seats pts ON pts.table_id = pt.id
		WHERE pt.is_active = TRUE
		GROUP BY pt.id
		HAVING COUNT(pts.user_id) > 0
		ORDER BY pt.id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list live poker tables: %w", err)
	}
	defer rows.Close()

	pokerLive := m.getPokerLiveProvider()
	items := make([]LiveMatchItem, 0)
	tableIDs := make([]int64, 0)
	for rows.Next() {
		var (
			item   LiveMatchItem
			sbStr  string
			bbStr  string
			minStr string
			maxStr string
		)
		if err := rows.Scan(
			&item.TableID,
			&item.Name,
			&item.MaxSeats,
			&sbStr,
			&bbStr,
			&minStr,
			&maxStr,
			&item.IsFreeGame,
			&item.OccupiedSeats,
			&item.ActivePlayers,
			&item.StartedAt,
		); err != nil {
			return nil, fmt.Errorf("scan live poker table: %w", err)
		}
		sb, err := formatMoneyString(sbStr)
		if err != nil {
			return nil, err
		}
		bb, err := formatMoneyString(bbStr)
		if err != nil {
			return nil, err
		}
		minBuy, err := formatMoneyString(minStr)
		if err != nil {
			return nil, err
		}
		maxBuy, err := formatMoneyString(maxStr)
		if err != nil {
			return nil, err
		}

		item.MatchID = item.TableID
		item.GameCode = "poker"
		item.SmallBlind = sb
		item.BigBlind = bb
		item.MinBuyIn = minBuy
		item.MaxBuyIn = maxBuy
		item.StakeAmount = bb
		item.PotAmount = "0.000000000"
		item.Players = make([]LiveMatchPlayer, 0)

		if pokerLive != nil {
			if potTotal, handNum, specCount, ok := pokerLive.LiveTableSnapshot(item.TableID); ok {
				item.PotAmount = potTotal
				item.HandNumber = handNum
				item.SpectatorCount = specCount
			}
		}

		items = append(items, item)
		tableIDs = append(tableIDs, item.TableID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate live poker tables: %w", err)
	}
	if len(tableIDs) == 0 {
		return items, nil
	}

	seatRows, err := m.pool.Query(ctx, `
		SELECT pts.table_id, pts.user_id, COALESCE(u.username, ''), COALESCE(u.display_name, ''), u.elo_rating, pts.seat_index
		FROM poker_table_seats pts
		JOIN users u ON u.id = pts.user_id
		WHERE pts.table_id = ANY($1)
		ORDER BY pts.table_id ASC, pts.seat_index ASC
	`, tableIDs)
	if err != nil {
		return nil, fmt.Errorf("load live poker players: %w", err)
	}
	defer seatRows.Close()

	playersByTable := make(map[int64][]LiveMatchPlayer, len(tableIDs))
	for seatRows.Next() {
		var (
			tableID int64
			player  LiveMatchPlayer
		)
		if err := seatRows.Scan(&tableID, &player.UserID, &player.Username, &player.DisplayName, &player.ELORating, &player.Seat); err != nil {
			return nil, fmt.Errorf("scan live poker player: %w", err)
		}
		playersByTable[tableID] = append(playersByTable[tableID], player)
	}
	if err := seatRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate live poker players: %w", err)
	}

	for i := range items {
		if ps, ok := playersByTable[items[i].TableID]; ok {
			items[i].Players = ps
		}
	}
	return items, nil
}

func (m *MatchManager) listDuelHistoryByGame(ctx context.Context, gameCode string, userID int64, scope string, limit int) ([]GameHistoryItem, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT m.id, g.code, m.stake_amount::text, m.commission_amount::text,
		       m.winner_id, COALESCE(wu.username, ''), m.is_draw, m.is_free_game,
		       COALESCE(m.rng_seed_hash, ''), m.finished_at
		FROM matches m
		JOIN games g ON g.id = m.game_id
		LEFT JOIN users wu ON wu.id = m.winner_id
		WHERE g.code = $1
		  AND m.status = $2
		  AND m.finished_at IS NOT NULL
		  AND ($3 = 'all' OR EXISTS (
		      SELECT 1 FROM match_players mp_me
		      WHERE mp_me.match_id = m.id AND mp_me.user_id = $4
		  ))
		ORDER BY m.finished_at DESC, m.id DESC
		LIMIT $5
	`, gameCode, statusFinished, scope, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list history for %s: %w", gameCode, err)
	}
	defer rows.Close()

	items := make([]GameHistoryItem, 0)
	matchIDs := make([]int64, 0)
	for rows.Next() {
		var (
			item     GameHistoryItem
			stakeStr string
			commStr  string
		)
		if err := rows.Scan(
			&item.MatchID,
			&item.GameCode,
			&stakeStr,
			&commStr,
			&item.WinnerID,
			&item.WinnerUsername,
			&item.IsDraw,
			&item.IsFreeGame,
			&item.RNGSeedHash,
			&item.FinishedAt,
		); err != nil {
			return nil, fmt.Errorf("scan game history: %w", err)
		}
		stake, err := decimal.NewFromString(stakeStr)
		if err != nil {
			return nil, fmt.Errorf("parse history stake: %w", err)
		}
		comm, err := decimal.NewFromString(commStr)
		if err != nil {
			return nil, fmt.Errorf("parse history commission: %w", err)
		}
		pot := stake.Mul(decimalTwo)
		netPayout := pot.Sub(comm)
		if item.IsDraw || item.WinnerID == nil {
			netPayout = stake
		}
		item.StakeAmount = stake.StringFixed(moneyScale)
		item.PotAmount = pot.StringFixed(moneyScale)
		item.PayoutAmount = netPayout.StringFixed(moneyScale)
		item.NetPayout = netPayout.StringFixed(moneyScale)
		item.Players = make([]LiveMatchPlayer, 0, 2)

		items = append(items, item)
		matchIDs = append(matchIDs, item.MatchID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate game history: %w", err)
	}
	if len(matchIDs) == 0 {
		return items, nil
	}

	playersByMatch, err := m.loadMatchPlayersMap(ctx, matchIDs)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if ps, ok := playersByMatch[items[i].MatchID]; ok {
			items[i].Players = ps
		}
	}
	return items, nil
}

func (m *MatchManager) listPokerHistoryByGame(ctx context.Context, userID int64, scope string, limit int) ([]GameHistoryItem, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT ph.id, ph.table_id, pt.big_blind::text, ph.pot_total::text, ph.rake_amount::text,
		       ph.is_free_hand, COALESCE(ph.rng_seed_hash, ''), ph.finished_at
		FROM poker_hands ph
		JOIN poker_tables pt ON pt.id = ph.table_id
		WHERE ($1 = 'all' OR EXISTS (
		    SELECT 1 FROM poker_hand_players php_me
		    WHERE php_me.hand_id = ph.id AND php_me.user_id = $2
		))
		ORDER BY ph.finished_at DESC, ph.id DESC
		LIMIT $3
	`, scope, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list poker history: %w", err)
	}
	defer rows.Close()

	items := make([]GameHistoryItem, 0)
	handIDs := make([]int64, 0)
	for rows.Next() {
		var (
			item    GameHistoryItem
			bbStr   string
			potStr  string
			rakeStr string
		)
		if err := rows.Scan(
			&item.MatchID,
			&item.TableID,
			&bbStr,
			&potStr,
			&rakeStr,
			&item.IsFreeGame,
			&item.RNGSeedHash,
			&item.FinishedAt,
		); err != nil {
			return nil, fmt.Errorf("scan poker history: %w", err)
		}
		bb, err := decimal.NewFromString(bbStr)
		if err != nil {
			return nil, err
		}
		pot, err := decimal.NewFromString(potStr)
		if err != nil {
			return nil, err
		}
		rake, err := decimal.NewFromString(rakeStr)
		if err != nil {
			return nil, err
		}
		netPayout := pot.Sub(rake)
		if netPayout.IsNegative() {
			netPayout = decimal.Zero
		}
		item.GameCode = "poker"
		item.StakeAmount = bb.StringFixed(moneyScale)
		item.PotAmount = pot.StringFixed(moneyScale)
		item.PayoutAmount = netPayout.StringFixed(moneyScale)
		item.NetPayout = netPayout.StringFixed(moneyScale)
		item.Players = make([]LiveMatchPlayer, 0)

		items = append(items, item)
		handIDs = append(handIDs, item.MatchID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate poker history: %w", err)
	}
	if len(handIDs) == 0 {
		return items, nil
	}

	pRows, err := m.pool.Query(ctx, `
		SELECT php.hand_id, php.user_id, COALESCE(u.username, ''), COALESCE(u.display_name, ''),
		       u.elo_rating, php.payout_amount::text
		FROM poker_hand_players php
		JOIN users u ON u.id = php.user_id
		WHERE php.hand_id = ANY($1)
		ORDER BY php.hand_id ASC, php.payout_amount DESC, php.user_id ASC
	`, handIDs)
	if err != nil {
		return nil, fmt.Errorf("load poker history players: %w", err)
	}
	defer pRows.Close()

	type pokerWinnerMeta struct {
		userID   int64
		username string
		payout   decimal.Decimal
	}
	playersByHand := make(map[int64][]LiveMatchPlayer, len(handIDs))
	winnerByHand := make(map[int64]pokerWinnerMeta, len(handIDs))
	for pRows.Next() {
		var (
			handID int64
			player LiveMatchPlayer
			payStr string
		)
		if err := pRows.Scan(&handID, &player.UserID, &player.Username, &player.DisplayName, &player.ELORating, &payStr); err != nil {
			return nil, fmt.Errorf("scan poker history player: %w", err)
		}
		player.Seat = len(playersByHand[handID])
		playersByHand[handID] = append(playersByHand[handID], player)
		pay, err := decimal.NewFromString(payStr)
		if err != nil {
			return nil, err
		}
		if cur, exists := winnerByHand[handID]; (!exists && pay.GreaterThan(decimal.Zero)) || (exists && pay.GreaterThan(cur.payout)) {
			winnerByHand[handID] = pokerWinnerMeta{
				userID:   player.UserID,
				username: player.Username,
				payout:   pay,
			}
		}
	}
	if err := pRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate poker history players: %w", err)
	}

	for i := range items {
		if ps, ok := playersByHand[items[i].MatchID]; ok {
			items[i].Players = ps
		}
		if win, ok := winnerByHand[items[i].MatchID]; ok {
			uid := win.userID
			items[i].WinnerID = &uid
			items[i].WinnerUsername = win.username
			items[i].PayoutAmount = win.payout.StringFixed(moneyScale)
		}
	}
	return items, nil
}

func (m *MatchManager) loadMatchPlayersMap(ctx context.Context, matchIDs []int64) (map[int64][]LiveMatchPlayer, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT mp.match_id, mp.user_id, COALESCE(u.username, ''), COALESCE(u.display_name, ''), u.elo_rating, mp.seat
		FROM match_players mp
		JOIN users u ON u.id = mp.user_id
		WHERE mp.match_id = ANY($1)
		ORDER BY mp.match_id ASC, mp.seat ASC, mp.user_id ASC
	`, matchIDs)
	if err != nil {
		return nil, fmt.Errorf("load match players: %w", err)
	}
	defer rows.Close()

	out := make(map[int64][]LiveMatchPlayer, len(matchIDs))
	for rows.Next() {
		var (
			matchID int64
			player  LiveMatchPlayer
		)
		if err := rows.Scan(&matchID, &player.UserID, &player.Username, &player.DisplayName, &player.ELORating, &player.Seat); err != nil {
			return nil, fmt.Errorf("scan match player: %w", err)
		}
		out[matchID] = append(out[matchID], player)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate match players: %w", err)
	}
	return out, nil
}

func (m *MatchManager) SpectateMatch(matchID int64, userID int64) error {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return ErrMatchNotFound
	}
	am.mu.Lock()
	defer am.mu.Unlock()
	if am.finished {
		return ErrMatchNotActive
	}
	if !containsPlayer(am.playerIDs, userID) {
		if am.spectators == nil {
			am.spectators = make(map[int64]struct{})
		}
		am.spectators[userID] = struct{}{}
	}
	m.sendSpectatorStateLocked(am, userID)
	return nil
}

func (m *MatchManager) UnspectateMatch(matchID int64, userID int64) {
	am := m.getActiveMatch(matchID)
	if am == nil {
		return
	}
	am.mu.Lock()
	delete(am.spectators, userID)
	am.mu.Unlock()
}

func (m *MatchManager) ActiveMatchIDsByGame(gameCode string) []int64 {
	code := normalizeGameCode(gameCode)
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]int64, 0)
	for id, am := range m.matches {
		if am.gameCode == code && am.tournamentID == 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func (m *MatchManager) HasActiveMatch(matchID int64) bool {
	return m.getActiveMatch(matchID) != nil
}

func normalizeGameCode(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func normalizeTimeControl(gameCode string, raw int) (int, error) {
	if normalizeGameCode(gameCode) != "chess" {
		return 0, nil
	}
	if raw == 0 {
		return defaultChessTimeControlSec, nil
	}
	if raw == 180 || raw == 300 || raw == 600 {
		return raw, nil
	}
	return 0, ErrInvalidTimeControl
}

func readClockState(game GameEngine) (int, int64, int64, int64) {
	if cg, ok := game.(ClockedGame); ok {
		return cg.ClockState()
	}
	return 0, 0, 0, 0
}

func calculatePotAndNetPayout(stake decimal.Decimal, commissionPct decimal.Decimal) (string, string) {
	pot := stake.Mul(decimalTwo)
	commission := pot.Mul(commissionPct).Shift(-2).Round(moneyScale)
	netPayout := pot.Sub(commission)
	return pot.StringFixed(moneyScale), netPayout.StringFixed(moneyScale)
}

func formatMoneyString(raw string) (string, error) {
	val, err := decimal.NewFromString(raw)
	if err != nil {
		return "", fmt.Errorf("parse decimal %q: %w", raw, err)
	}
	return val.StringFixed(moneyScale), nil
}
