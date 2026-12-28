package poker

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

const (
	streetWaiting = "waiting"

	actionSitOut      = "sit_out"
	actionSitIn       = "sit_in"
	actionUseTimeBank = "use_time_bank"
	actionSmallBlind  = "sb"
	actionBigBlind    = "bb"

	defaultTurnSeconds     = 20
	defaultTimeBankSeconds = 30
	defaultTimeBankAdd     = 15 * time.Second
	maxConsecutiveTimeouts = 2
)

var (
	ErrTableNotFound         = errors.New("poker table not found")
	ErrTableInactive         = errors.New("poker table is inactive")
	ErrInvalidSeat           = errors.New("invalid seat index")
	ErrSeatOccupied          = errors.New("seat is already occupied")
	ErrAlreadySeated         = errors.New("already seated at this table")
	ErrNotSeated             = errors.New("not seated at this table")
	ErrInvalidBuyIn          = errors.New("buy-in amount is outside table limits")
	ErrMinStake              = errors.New("Minimal stavka 0.1 TON")
	ErrInvalidRebuy          = errors.New("rebuy amount is invalid or exceeds max buy-in")
	ErrTimeBankUnavailable   = errors.New("time bank is not available")
	ErrCannotReRaise         = errors.New("cannot re-raise after short all-in")
	ErrTableBusy             = errors.New("poker table is settling previous hand")
	ErrBotSimulationDisabled = errors.New("bot simulation is disabled outside dev environment")
	ErrInvalidMaxSeats       = errors.New("max_seats must be 5 or 9")
	ErrForbidden             = errors.New("forbidden")
	ErrSameIP                = errors.New("cannot sit at a table from the same ip address")
)

type TableConfig struct {
	ID              int64
	Name            string
	MaxSeats        int
	SmallBlind      decimal.Decimal
	BigBlind        decimal.Decimal
	MinBuyIn        decimal.Decimal
	MaxBuyIn        decimal.Decimal
	RakePct         decimal.Decimal
	RakeCap         decimal.Decimal
	TurnSeconds     int
	TimeBankSeconds int
	IsActive        bool
	IsFreeGame      bool
}

type TableSummary struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	MaxSeats        int    `json:"max_seats"`
	SmallBlind      string `json:"small_blind"`
	BigBlind        string `json:"big_blind"`
	MinBuyIn        string `json:"min_buy_in"`
	MaxBuyIn        string `json:"max_buy_in"`
	RakePct         string `json:"rake_pct"`
	RakeCap         string `json:"rake_cap"`
	TurnSeconds     int    `json:"turn_seconds"`
	TimeBankSeconds int    `json:"time_bank_seconds"`
	IsActive        bool   `json:"is_active"`
	IsFreeGame      bool   `json:"is_free_game,omitempty"`
	OccupiedSeats   int    `json:"occupied_seats"`
	ActivePlayers   int    `json:"active_players"`
	HandNumber      int64  `json:"hand_number"`
}

type ActionPayload struct {
	Action string           `json:"action"`
	Amount *decimal.Decimal `json:"amount,omitempty"`
}

type SeatView struct {
	SeatIndex        int      `json:"seat_index"`
	Occupied         bool     `json:"occupied"`
	UserID           int64    `json:"user_id,omitempty"`
	Username         string   `json:"username,omitempty"`
	DisplayName      string   `json:"display_name,omitempty"`
	IsBot            bool     `json:"-"`
	Stack            string   `json:"stack,omitempty"`
	StreetBet        string   `json:"street_bet,omitempty"`
	HandBet          string   `json:"hand_bet,omitempty"`
	InHand           bool     `json:"in_hand"`
	Folded           bool     `json:"folded"`
	AllIn            bool     `json:"all_in"`
	IsSittingOut     bool     `json:"is_sitting_out"`
	PendingStand     bool     `json:"pending_stand,omitempty"`
	AutoTopUp        bool     `json:"auto_top_up,omitempty"`
	TimeBankSeconds  int      `json:"time_bank_seconds,omitempty"`
	HasCards         bool     `json:"has_cards"`
	HoleCards        []string `json:"hole_cards,omitempty"`
	LastAction       string   `json:"last_action,omitempty"`
	LastActionAmount string   `json:"last_action_amount,omitempty"`
	LastPayout       string   `json:"last_payout,omitempty"`
	LastHandRank     string   `json:"last_hand_rank,omitempty"`
	LastHandRankUZ   string   `json:"last_hand_rank_uz,omitempty"`
	IsDealer         bool     `json:"is_dealer"`
	IsSmallBlind     bool     `json:"is_small_blind"`
	IsBigBlind       bool     `json:"is_big_blind"`
	IsTurn           bool     `json:"is_turn"`
}

type TableShowdown struct {
	HandNumber   int64              `json:"hand_number"`
	PotTotal     string             `json:"pot_total"`
	RakeAmount   string             `json:"rake_amount"`
	Community    []string           `json:"community"`
	Pots         []PotView          `json:"pots"`
	Payouts      map[int64]string   `json:"payouts"`
	HoleCards    map[int64][]string `json:"hole_cards,omitempty"`
	HandRanks    map[int64]string   `json:"hand_ranks,omitempty"`
	HandRanksUZ  map[int64]string   `json:"hand_ranks_uz,omitempty"`
	WinningCards map[int64][]string `json:"winning_cards,omitempty"`
	WinnerIDs    []int64            `json:"winner_ids"`
	IsSplitPot   bool               `json:"is_split_pot,omitempty"`
	RNGSeedHash  string             `json:"rng_seed_hash"`
	RNGSeed      string             `json:"rng_seed,omitempty"`
}

type TableView struct {
	ID              int64          `json:"id"`
	Name            string         `json:"name"`
	MaxSeats        int            `json:"max_seats"`
	SmallBlind      string         `json:"small_blind"`
	BigBlind        string         `json:"big_blind"`
	MinBuyIn        string         `json:"min_buy_in"`
	MaxBuyIn        string         `json:"max_buy_in"`
	RakePct         string         `json:"rake_pct"`
	RakeCap         string         `json:"rake_cap"`
	TurnSeconds     int            `json:"turn_seconds"`
	TimeBankSeconds int            `json:"time_bank_seconds"`
	IsActive        bool           `json:"is_active"`
	IsFreeGame      bool           `json:"is_free_game,omitempty"`
	HandNumber      int64          `json:"hand_number"`
	HandActive      bool           `json:"hand_active"`
	Street          string         `json:"street"`
	DealerSeat      int            `json:"dealer_seat"`
	SmallBlindSeat  int            `json:"small_blind_seat"`
	BigBlindSeat    int            `json:"big_blind_seat"`
	ActionSeat      int            `json:"action_seat"`
	CurrentTurn     int64          `json:"current_turn"`
	TurnDeadline    *time.Time     `json:"turn_deadline,omitempty"`
	PotTotal        string         `json:"pot_total"`
	Pots            []PotView      `json:"pots"`
	CurrentBet      string         `json:"current_bet"`
	MinRaise        string         `json:"min_raise"`
	ToCall          string         `json:"to_call"`
	MinRaiseTotal   string         `json:"min_raise_total"`
	MaxRaiseTotal   string         `json:"max_raise_total"`
	CanCheck        bool           `json:"can_check"`
	CanRaise        bool           `json:"can_raise"`
	CanUseTimeBank  bool           `json:"can_use_time_bank"`
	HeroSeatIndex   int            `json:"hero_seat_index"`
	HeroHandLabelUZ string         `json:"hero_hand_label_uz,omitempty"`
	Community       []string       `json:"community"`
	RNGSeedHash     string         `json:"rng_seed_hash,omitempty"`
	RNGSeed         string         `json:"rng_seed,omitempty"`
	Seats           []SeatView     `json:"seats"`
	LastShowdown    *TableShowdown `json:"last_showdown,omitempty"`
}

type seatState struct {
	index                int
	userID               int64
	username             string
	displayName          string
	isBot                bool
	isTest               bool
	clientIP             string
	lockedBuyIn          decimal.Decimal
	stack                decimal.Decimal
	pendingRebuy         decimal.Decimal
	isSittingOut         bool
	pendingStand         bool
	autoTopUp            bool
	timeBankRemaining    time.Duration
	timeBankUsedThisTurn bool
	consecutiveTimeouts  int

	inHand           bool
	folded           bool
	allIn            bool
	holeCards        [2]card
	streetBet        decimal.Decimal
	handBet          decimal.Decimal
	acted            bool
	canReRaise       bool
	lastAction       string
	lastActionAmount decimal.Decimal
	lastPayout       decimal.Decimal
	lastHandRank     string
	lastHandRankUZ   string
}

type completedHandPlayer struct {
	userID       int64
	seatIndex    int
	isBot        bool
	isTest       bool
	betAmount    decimal.Decimal
	payoutAmount decimal.Decimal
	stackAfter   decimal.Decimal
}

type completedHandSummary struct {
	HandNumber int64            `json:"hand_number"`
	Community  []string         `json:"community"`
	Pots       []PotView        `json:"pots"`
	RakeAmount string           `json:"rake_amount"`
	WinnerIDs  []int64          `json:"winner_ids"`
	IsShowdown bool             `json:"is_showdown"`
	IsSplitPot bool             `json:"is_split_pot,omitempty"`
	HandRanks  map[int64]string `json:"hand_ranks,omitempty"`
}

type completedHand struct {
	tableID     int64
	handNumber  int64
	potTotal    decimal.Decimal
	rakeAmount  decimal.Decimal
	rngSeedHash string
	rngSeed     string
	isFreeGame  bool
	flopDealt   bool
	isShowdown  bool
	showdown    *TableShowdown
	summaryJSON json.RawMessage
	players     []completedHandPlayer
}

type actionOutcome struct {
	changed        bool
	completed      *completedHand
	nextTurnUserID int64
	resetTurnTimer bool
	turnDuration   time.Duration
}

type table struct {
	mu sync.Mutex

	cfg               TableConfig
	seats             []*seatState
	spectators        map[int64]struct{}
	dealerSeat        int
	sbSeat            int
	bbSeat            int
	actionSeat        int
	handNumber        int64
	handActive        bool
	settling          bool
	street            string
	deck              []card
	rngSeed           string
	rngSeedHash       string
	lastCompletedSeed string
	community         []card
	flopDealt         bool
	currentBet        decimal.Decimal
	minRaise          decimal.Decimal
	turnTimer         *time.Timer
	turnTimerGen      uint64
	turnDeadline      time.Time
	nextHandTimer     *time.Timer
	nextHandGen       uint64
	lastActivityAt    time.Time
	idleSince         time.Time
	lastShowdown      *TableShowdown
	closed            bool
}

func newTable(cfg TableConfig) *table {
	cfg = normalizeTableConfig(cfg)
	now := time.Now().UTC()
	return &table{
		cfg:            cfg,
		seats:          make([]*seatState, cfg.MaxSeats),
		spectators:     make(map[int64]struct{}),
		dealerSeat:     -1,
		sbSeat:         -1,
		bbSeat:         -1,
		actionSeat:     -1,
		street:         streetWaiting,
		community:      make([]card, 0, 5),
		lastActivityAt: now,
		idleSince:      now,
	}
}

func normalizeTableConfig(cfg TableConfig) TableConfig {
	if cfg.TurnSeconds <= 0 {
		cfg.TurnSeconds = defaultTurnSeconds
	}
	if cfg.TimeBankSeconds <= 0 {
		cfg.TimeBankSeconds = defaultTimeBankSeconds
	}
	if cfg.IsFreeGame {
		cfg.RakePct = decimal.Zero
		cfg.RakeCap = decimal.Zero
	}
	return cfg
}

func (t *table) seatByUserIDLocked(userID int64) *seatState {
	for _, s := range t.seats {
		if s != nil && s.userID == userID {
			return s
		}
	}
	return nil
}

func (t *table) summaryLocked() TableSummary {
	occupied := 0
	active := 0
	for _, s := range t.seats {
		if s != nil {
			occupied++
			if !s.isSittingOut && s.stack.GreaterThan(decimal.Zero) {
				active++
			}
		}
	}
	return TableSummary{
		ID:              t.cfg.ID,
		Name:            t.cfg.Name,
		MaxSeats:        t.cfg.MaxSeats,
		SmallBlind:      formatMoney(t.cfg.SmallBlind),
		BigBlind:        formatMoney(t.cfg.BigBlind),
		MinBuyIn:        formatMoney(t.cfg.MinBuyIn),
		MaxBuyIn:        formatMoney(t.cfg.MaxBuyIn),
		RakePct:         t.cfg.RakePct.StringFixed(2),
		RakeCap:         formatMoney(t.cfg.RakeCap),
		TurnSeconds:     t.cfg.TurnSeconds,
		TimeBankSeconds: t.cfg.TimeBankSeconds,
		IsActive:        t.cfg.IsActive,
		IsFreeGame:      t.cfg.IsFreeGame,
		OccupiedSeats:   occupied,
		ActivePlayers:   active,
		HandNumber:      t.handNumber,
	}
}

func (t *table) recipientIDsLocked() []int64 {
	seen := make(map[int64]struct{}, len(t.spectators)+t.cfg.MaxSeats)
	ids := make([]int64, 0, len(t.spectators)+t.cfg.MaxSeats)
	for uid := range t.spectators {
		if _, ok := seen[uid]; !ok {
			seen[uid] = struct{}{}
			ids = append(ids, uid)
		}
	}
	for _, s := range t.seats {
		if s != nil {
			if _, ok := seen[s.userID]; !ok {
				seen[s.userID] = struct{}{}
				ids = append(ids, s.userID)
			}
		}
	}
	return ids
}

func (t *table) eligibleSeatsLocked() []int {
	eligible := make([]int, 0, t.cfg.MaxSeats)
	for i, s := range t.seats {
		if s != nil && !s.isSittingOut && !s.pendingStand && s.stack.GreaterThan(decimal.Zero) {
			eligible = append(eligible, i)
		}
	}
	return eligible
}

func (t *table) startHandLocked(now time.Time) (actionOutcome, error) {
	if t.closed || !t.cfg.IsActive || t.handActive || t.settling {
		return actionOutcome{}, nil
	}

	for _, s := range t.seats {
		if s != nil && s.pendingRebuy.GreaterThan(decimal.Zero) {
			s.stack = s.stack.Add(s.pendingRebuy)
			s.pendingRebuy = decimal.Zero
		}
	}

	eligible := t.eligibleSeatsLocked()
	if len(eligible) < 2 {
		t.street = streetWaiting
		t.sbSeat = -1
		t.bbSeat = -1
		t.actionSeat = -1
		t.turnDeadline = time.Time{}
		if t.idleSince.IsZero() {
			t.idleSince = now.UTC()
		}
		return actionOutcome{}, nil
	}

	deck, seed, hash, err := newShuffledDeckWithCommitment()
	if err != nil {
		return actionOutcome{}, err
	}

	return t.startHandWithDeckLocked(deck, seed, hash, now), nil
}

func (t *table) startHandWithDeckLocked(deck []card, seed string, hash string, now time.Time) actionOutcome {
	eligible := t.eligibleSeatsLocked()
	t.handNumber++
	t.deck = deck
	t.rngSeed = seed
	t.rngSeedHash = hash
	t.lastCompletedSeed = ""
	t.lastShowdown = nil
	t.community = make([]card, 0, 5)
	t.flopDealt = false
	t.handActive = true
	t.street = streetPreflop
	t.lastActivityAt = now.UTC()
	t.idleSince = time.Time{}

	t.dealerSeat = t.nextSeatMatchingLocked(t.dealerSeat, func(s *seatState) bool {
		return !s.isSittingOut && !s.pendingStand && s.stack.GreaterThan(decimal.Zero)
	})

	if len(eligible) == 2 {
		t.sbSeat = t.dealerSeat
		t.bbSeat = t.nextSeatMatchingLocked(t.dealerSeat, func(s *seatState) bool {
			return !s.isSittingOut && !s.pendingStand && s.stack.GreaterThan(decimal.Zero)
		})
	} else {
		t.sbSeat = t.nextSeatMatchingLocked(t.dealerSeat, func(s *seatState) bool {
			return !s.isSittingOut && !s.pendingStand && s.stack.GreaterThan(decimal.Zero)
		})
		t.bbSeat = t.nextSeatMatchingLocked(t.sbSeat, func(s *seatState) bool {
			return !s.isSittingOut && !s.pendingStand && s.stack.GreaterThan(decimal.Zero)
		})
	}

	for _, s := range t.seats {
		if s == nil {
			continue
		}
		s.inHand = false
		s.folded = false
		s.allIn = false
		s.holeCards = [2]card{}
		s.streetBet = decimal.Zero
		s.handBet = decimal.Zero
		s.acted = false
		s.canReRaise = false
		s.lastAction = ""
		s.lastActionAmount = decimal.Zero
		s.lastPayout = decimal.Zero
		s.lastHandRank = ""
		s.lastHandRankUZ = ""
		s.timeBankUsedThisTurn = false
	}

	for _, idx := range eligible {
		s := t.seats[idx]
		s.inHand = true
		s.canReRaise = true
	}

	dealOrder := t.inHandOrderFromLocked(t.sbSeat)
	for round := range 2 {
		for _, idx := range dealOrder {
			t.seats[idx].holeCards[round] = t.drawCardLocked()
		}
	}

	sbSeat := t.seats[t.sbSeat]
	sbPosted := decimalMin(t.cfg.SmallBlind, sbSeat.stack)
	t.postChipsLocked(sbSeat, sbPosted)
	sbSeat.lastAction = actionSmallBlind
	sbSeat.lastActionAmount = sbPosted
	if sbSeat.stack.Equal(decimal.Zero) {
		sbSeat.allIn = true
		sbSeat.acted = true
		sbSeat.canReRaise = false
	}

	bbSeat := t.seats[t.bbSeat]
	bbPosted := decimalMin(t.cfg.BigBlind, bbSeat.stack)
	t.postChipsLocked(bbSeat, bbPosted)
	bbSeat.lastAction = actionBigBlind
	bbSeat.lastActionAmount = bbPosted
	if bbSeat.stack.Equal(decimal.Zero) {
		bbSeat.allIn = true
		bbSeat.acted = true
		bbSeat.canReRaise = false
	}

	t.currentBet = decimalMax(sbSeat.streetBet, bbSeat.streetBet)
	t.minRaise = t.cfg.BigBlind

	if !t.anySeatNeedsActionLocked() {
		t.dealRemainingCommunityLocked()
		completed := t.finishHandLocked(true)
		return actionOutcome{
			changed:   true,
			completed: completed,
		}
	}

	startSearchAfter := t.bbSeat
	if len(eligible) == 2 {
		startSearchAfter = t.dealerSeat - 1
		if startSearchAfter < 0 {
			startSearchAfter = t.cfg.MaxSeats - 1
		}
	}
	t.actionSeat = t.nextSeatMatchingLocked(startSearchAfter, func(s *seatState) bool {
		return s.inHand && !s.folded && !s.allIn && (!s.acted || s.streetBet.LessThan(t.currentBet))
	})
	if t.actionSeat < 0 {
		t.dealRemainingCommunityLocked()
		completed := t.finishHandLocked(true)
		return actionOutcome{
			changed:   true,
			completed: completed,
		}
	}

	turnDuration := time.Duration(t.cfg.TurnSeconds) * time.Second
	t.turnDeadline = now.Add(turnDuration)
	return actionOutcome{
		changed:        true,
		nextTurnUserID: t.seats[t.actionSeat].userID,
		resetTurnTimer: true,
		turnDuration:   turnDuration,
	}
}

func (t *table) applyActionLocked(userID int64, rawPayload json.RawMessage, now time.Time, timeBankAdd time.Duration) (actionOutcome, error) {
	seat := t.seatByUserIDLocked(userID)
	if seat == nil {
		return actionOutcome{}, ErrNotSeated
	}

	var payload ActionPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return actionOutcome{}, ErrInvalidAction
	}

	action := strings.ToLower(strings.TrimSpace(payload.Action))
	switch action {
	case actionSitOut:
		seat.isSittingOut = true
		seat.lastAction = actionSitOut
		seat.lastActionAmount = decimal.Zero
		if t.handActive && seat.inHand && !seat.folded && !seat.allIn && t.actionSeat == seat.index {
			if seat.streetBet.Equal(t.currentBet) {
				seat.acted = true
				seat.canReRaise = false
				seat.lastAction = actionCheck
			} else {
				seat.folded = true
				seat.acted = true
				seat.canReRaise = false
				seat.lastAction = actionFold
			}
			return t.progressAfterActionLocked(seat.index, now), nil
		}
		return actionOutcome{changed: true}, nil

	case actionSitIn:
		seat.isSittingOut = false
		seat.consecutiveTimeouts = 0
		if seat.lastAction == actionSitOut {
			seat.lastAction = ""
		}
		if !t.handActive && !t.settling {
			out, err := t.startHandLocked(now)
			if err != nil {
				return actionOutcome{}, err
			}
			out.changed = true
			return out, nil
		}
		return actionOutcome{changed: true}, nil

	case actionUseTimeBank:
		if !t.handActive || t.actionSeat != seat.index {
			return actionOutcome{}, ErrNotYourTurn
		}
		if seat.timeBankUsedThisTurn || seat.timeBankRemaining <= 0 {
			return actionOutcome{}, ErrTimeBankUnavailable
		}
		if timeBankAdd <= 0 {
			timeBankAdd = defaultTimeBankAdd
		}
		add := timeBankAdd
		if add > seat.timeBankRemaining {
			add = seat.timeBankRemaining
		}
		seat.timeBankRemaining -= add
		seat.timeBankUsedThisTurn = true
		base := t.turnDeadline
		if base.Before(now) {
			base = now
		}
		t.turnDeadline = base.Add(add)
		return actionOutcome{
			changed:        true,
			nextTurnUserID: seat.userID,
			resetTurnTimer: true,
			turnDuration:   t.turnDeadline.Sub(now),
		}, nil
	}

	if !t.handActive {
		return actionOutcome{}, ErrGameFinished
	}
	if t.actionSeat != seat.index || !seat.inHand || seat.folded || seat.allIn {
		return actionOutcome{}, ErrNotYourTurn
	}

	seat.consecutiveTimeouts = 0
	if err := t.executeBettingActionLocked(seat, action, payload.Amount); err != nil {
		return actionOutcome{}, err
	}
	t.lastActivityAt = now.UTC()
	return t.progressAfterActionLocked(seat.index, now), nil
}

func (t *table) handleTurnTimeoutLocked(expectedGen uint64, timedOutUserID int64, now time.Time) (actionOutcome, bool) {
	if !t.handActive || t.turnTimerGen != expectedGen || t.actionSeat < 0 {
		return actionOutcome{}, false
	}
	seat := t.seats[t.actionSeat]
	if seat == nil || seat.userID != timedOutUserID || !seat.inHand || seat.folded || seat.allIn {
		return actionOutcome{}, false
	}

	seat.consecutiveTimeouts++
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
	if seat.consecutiveTimeouts >= maxConsecutiveTimeouts {
		seat.isSittingOut = true
	}
	t.lastActivityAt = now.UTC()

	return t.progressAfterActionLocked(seat.index, now), true
}

func (t *table) executeBettingActionLocked(seat *seatState, action string, amount *decimal.Decimal) error {
	switch action {
	case actionFold:
		seat.folded = true
		seat.acted = true
		seat.canReRaise = false
		seat.lastAction = actionFold
		seat.lastActionAmount = decimal.Zero
		return nil

	case actionCheck:
		if !seat.streetBet.Equal(t.currentBet) {
			return ErrCannotCheck
		}
		seat.acted = true
		seat.canReRaise = false
		seat.lastAction = actionCheck
		seat.lastActionAmount = decimal.Zero
		return nil

	case actionCall:
		toCall := t.currentBet.Sub(seat.streetBet)
		if !toCall.GreaterThan(decimal.Zero) {
			return ErrNothingToCall
		}
		posted := decimalMin(toCall, seat.stack)
		t.postChipsLocked(seat, posted)
		seat.acted = true
		seat.canReRaise = false
		if seat.stack.Equal(decimal.Zero) {
			seat.allIn = true
			seat.lastAction = actionAllIn
		} else {
			seat.lastAction = actionCall
		}
		seat.lastActionAmount = posted
		return nil

	case actionRaise:
		if amount == nil {
			return ErrInvalidRaise
		}
		target := *amount
		if !target.Equal(target.Round(moneyScale)) || !target.GreaterThan(t.currentBet) {
			return ErrInvalidRaise
		}
		toAdd := target.Sub(seat.streetBet)
		if !toAdd.GreaterThan(decimal.Zero) || toAdd.GreaterThan(seat.stack) {
			return ErrInvalidRaise
		}

		isAllIn := toAdd.Equal(seat.stack)
		raiseInc := target.Sub(t.currentBet)
		if !isAllIn {
			if !seat.canReRaise {
				return ErrCannotReRaise
			}
			if raiseInc.LessThan(t.minRaise) {
				return ErrInvalidRaise
			}
		}

		t.postChipsLocked(seat, toAdd)
		t.applyRaiseReopenLocked(seat, target, raiseInc)
		if isAllIn {
			seat.allIn = true
			seat.lastAction = actionAllIn
		} else {
			seat.lastAction = actionRaise
		}
		seat.lastActionAmount = target
		return nil

	case actionAllIn:
		if !seat.stack.GreaterThan(decimal.Zero) {
			return ErrInvalidAction
		}
		target := seat.streetBet.Add(seat.stack)
		if target.GreaterThan(t.currentBet) && !seat.canReRaise {
			return ErrCannotReRaise
		}
		allInAdd := seat.stack
		t.postChipsLocked(seat, allInAdd)
		seat.allIn = true
		seat.acted = true
		seat.canReRaise = false
		if seat.streetBet.GreaterThan(t.currentBet) {
			raiseInc := seat.streetBet.Sub(t.currentBet)
			t.applyRaiseReopenLocked(seat, seat.streetBet, raiseInc)
		}
		seat.lastAction = actionAllIn
		seat.lastActionAmount = seat.streetBet
		return nil

	default:
		return ErrInvalidAction
	}
}

func (t *table) applyRaiseReopenLocked(actor *seatState, target decimal.Decimal, raiseInc decimal.Decimal) {
	isFullRaise := raiseInc.GreaterThanOrEqual(t.minRaise)
	t.currentBet = target
	actor.acted = true
	actor.canReRaise = false
	if isFullRaise {
		t.minRaise = raiseInc
	}
	for _, other := range t.seats {
		if other == nil || other.index == actor.index || !other.inHand || other.folded || other.allIn {
			continue
		}
		other.acted = false
		if isFullRaise {
			other.canReRaise = true
		}
	}
}

func (t *table) progressAfterActionLocked(lastActorSeat int, now time.Time) actionOutcome {
	nonFolded := 0
	canAct := 0
	for _, s := range t.seats {
		if s == nil || !s.inHand || s.folded {
			continue
		}
		nonFolded++
		if !s.allIn {
			canAct++
		}
	}

	if nonFolded <= 1 {
		return actionOutcome{
			changed:   true,
			completed: t.finishHandLocked(false),
		}
	}

	if t.anySeatNeedsActionLocked() {
		nextSeat := t.nextSeatMatchingLocked(lastActorSeat, func(s *seatState) bool {
			return s.inHand && !s.folded && !s.allIn && (!s.acted || s.streetBet.LessThan(t.currentBet))
		})
		if nextSeat >= 0 {
			t.actionSeat = nextSeat
			t.seats[nextSeat].timeBankUsedThisTurn = false
			turnDuration := time.Duration(t.cfg.TurnSeconds) * time.Second
			t.turnDeadline = now.Add(turnDuration)
			return actionOutcome{
				changed:        true,
				nextTurnUserID: t.seats[nextSeat].userID,
				resetTurnTimer: true,
				turnDuration:   turnDuration,
			}
		}
	}

	if canAct <= 1 {
		t.dealRemainingCommunityLocked()
		return actionOutcome{
			changed:   true,
			completed: t.finishHandLocked(true),
		}
	}

	switch t.street {
	case streetPreflop:
		t.street = streetFlop
		t.dealCommunityLocked(3)
		t.flopDealt = true
	case streetFlop:
		t.street = streetTurn
		t.dealCommunityLocked(1)
	case streetTurn:
		t.street = streetRiver
		t.dealCommunityLocked(1)
	default:
		return actionOutcome{
			changed:   true,
			completed: t.finishHandLocked(true),
		}
	}

	t.currentBet = decimal.Zero
	t.minRaise = t.cfg.BigBlind
	for _, s := range t.seats {
		if s == nil {
			continue
		}
		s.streetBet = decimal.Zero
		if s.inHand && !s.folded && !s.allIn {
			s.acted = false
			s.canReRaise = true
			s.timeBankUsedThisTurn = false
			s.lastAction = ""
			s.lastActionAmount = decimal.Zero
		}
	}

	t.actionSeat = t.nextSeatMatchingLocked(t.dealerSeat, func(s *seatState) bool {
		return s.inHand && !s.folded && !s.allIn
	})
	if t.actionSeat < 0 {
		t.dealRemainingCommunityLocked()
		return actionOutcome{
			changed:   true,
			completed: t.finishHandLocked(true),
		}
	}

	turnDuration := time.Duration(t.cfg.TurnSeconds) * time.Second
	t.turnDeadline = now.Add(turnDuration)
	return actionOutcome{
		changed:        true,
		nextTurnUserID: t.seats[t.actionSeat].userID,
		resetTurnTimer: true,
		turnDuration:   turnDuration,
	}
}

func (t *table) finishHandLocked(isShowdown bool) *completedHand {
	t.stopTurnTimerLocked()
	t.turnDeadline = time.Time{}
	t.actionSeat = -1
	t.handActive = false
	t.settling = true
	nowUTC := time.Now().UTC()
	t.lastActivityAt = nowUTC
	t.idleSince = nowUTC

	contributions := make([]potContribution, 0, t.cfg.MaxSeats)
	for _, s := range t.seats {
		if s != nil && s.inHand {
			contributions = append(contributions, potContribution{
				seatIndex: s.index,
				userID:    s.userID,
				amount:    s.handBet,
				folded:    s.folded,
			})
		}
	}

	refundSeat, refunded := refundUncalledExcess(contributions)
	if refundSeat >= 0 && refunded.GreaterThan(decimal.Zero) && t.seats[refundSeat] != nil {
		rs := t.seats[refundSeat]
		rs.handBet = rs.handBet.Sub(refunded)
		rs.stack = rs.stack.Add(refunded)
	}

	pots := buildPots(contributions)
	totalPot := totalContributionPot(contributions)
	rake := decimal.Zero
	if !t.cfg.IsFreeGame {
		rake = calculateRake(totalPot, t.cfg.RakePct, t.cfg.RakeCap, t.flopDealt)
	}
	potRakes := distributeRakeAcrossPots(pots, rake)

	payoutBySeat := make(map[int]decimal.Decimal, len(contributions))
	for _, c := range contributions {
		payoutBySeat[c.seatIndex] = decimal.Zero
	}

	var (
		showdown       *TableShowdown
		winnerIDSet    = make(map[int64]struct{})
		isSplitOverall = false
		handRanks      map[int64]string
		handRanksUZ    map[int64]string
		revealedCards  map[int64][]string
		winningCards   map[int64][]string
	)

	if isShowdown {
		evals := make(map[int]handEvaluation, len(contributions))
		handRanks = make(map[int64]string, len(contributions))
		handRanksUZ = make(map[int64]string, len(contributions))
		revealedCards = make(map[int64][]string, len(contributions))
		winningCards = make(map[int64][]string, len(contributions))

		for _, s := range t.seats {
			if s == nil || !s.inHand || s.folded {
				continue
			}
			seven := make([]card, 0, 7)
			seven = append(seven, s.holeCards[0], s.holeCards[1])
			seven = append(seven, t.community...)
			eval := evaluateBestHandFull(seven)
			evals[s.index] = eval
			rankCode := handRankName(eval.score.category)
			rankUZ := handRankLabelUZ(eval.score.category)
			s.lastHandRank = rankCode
			s.lastHandRankUZ = rankUZ
			handRanks[s.userID] = rankCode
			handRanksUZ[s.userID] = rankUZ
			revealedCards[s.userID] = []string{s.holeCards[0].code, s.holeCards[1].code}
			winningCards[s.userID] = cardsToCodes(eval.cards[:])
		}

		for i, pot := range pots {
			netPot := pot.amount.Sub(potRakes[i])
			if !netPot.GreaterThan(decimal.Zero) || len(pot.eligibleSeats) == 0 {
				continue
			}

			var bestScore handScore
			winners := make([]int, 0, len(pot.eligibleSeats))
			for _, seatIdx := range pot.eligibleSeats {
				ev, ok := evals[seatIdx]
				if !ok {
					continue
				}
				if len(winners) == 0 {
					bestScore = ev.score
					winners = []int{seatIdx}
					continue
				}
				cmp := compareScores(ev.score, bestScore)
				if cmp > 0 {
					bestScore = ev.score
					winners = []int{seatIdx}
				} else if cmp == 0 {
					winners = append(winners, seatIdx)
				}
			}

			if len(winners) > 1 {
				isSplitOverall = true
			}
			shares := splitPotAmount(netPot, winners, t.dealerSeat, t.cfg.MaxSeats)
			for seatIdx, share := range shares {
				payoutBySeat[seatIdx] = payoutBySeat[seatIdx].Add(share)
				winnerIDSet[t.seats[seatIdx].userID] = struct{}{}
			}
		}
		t.street = streetShowdown
	} else {
		winnerSeat := -1
		for _, c := range contributions {
			if !c.folded {
				winnerSeat = c.seatIndex
				break
			}
		}
		if winnerSeat >= 0 {
			for i, pot := range pots {
				netPot := pot.amount.Sub(potRakes[i])
				payoutBySeat[winnerSeat] = payoutBySeat[winnerSeat].Add(netPot)
			}
			winnerIDSet[t.seats[winnerSeat].userID] = struct{}{}
		}
		t.street = streetWaiting
	}

	winnerIDs := make([]int64, 0, len(winnerIDSet))
	for uid := range winnerIDSet {
		winnerIDs = append(winnerIDs, uid)
	}
	slices.Sort(winnerIDs)

	players := make([]completedHandPlayer, 0, len(contributions))
	payoutsMap := make(map[int64]string, len(contributions))
	for _, c := range contributions {
		s := t.seats[c.seatIndex]
		payout := payoutBySeat[c.seatIndex]
		s.stack = s.stack.Add(payout)
		s.lastPayout = payout
		if s.pendingRebuy.GreaterThan(decimal.Zero) {
			s.stack = s.stack.Add(s.pendingRebuy)
			s.pendingRebuy = decimal.Zero
		}
		s.streetBet = decimal.Zero
		payoutsMap[s.userID] = formatMoney(payout)
		players = append(players, completedHandPlayer{
			userID:       s.userID,
			seatIndex:    s.index,
			isBot:        s.isBot,
			isTest:       s.isTest,
			betAmount:    c.amount,
			payoutAmount: payout,
			stackAfter:   s.stack,
		})
	}
	slices.SortFunc(players, func(a completedHandPlayer, b completedHandPlayer) int {
		if a.userID < b.userID {
			return -1
		}
		if a.userID > b.userID {
			return 1
		}
		return 0
	})

	potViews := toPotViews(pots)
	communityCodes := cardsToCodes(t.community)
	t.lastCompletedSeed = t.rngSeed

	if isShowdown {
		showdown = &TableShowdown{
			HandNumber:   t.handNumber,
			PotTotal:     formatMoney(totalPot),
			RakeAmount:   formatMoney(rake),
			Community:    communityCodes,
			Pots:         potViews,
			Payouts:      payoutsMap,
			HoleCards:    revealedCards,
			HandRanks:    handRanks,
			HandRanksUZ:  handRanksUZ,
			WinningCards: winningCards,
			WinnerIDs:    winnerIDs,
			IsSplitPot:   isSplitOverall,
			RNGSeedHash:  t.rngSeedHash,
			RNGSeed:      t.rngSeed,
		}
		t.lastShowdown = showdown
	} else {
		t.lastShowdown = nil
	}

	summary := completedHandSummary{
		HandNumber: t.handNumber,
		Community:  communityCodes,
		Pots:       potViews,
		RakeAmount: formatMoney(rake),
		WinnerIDs:  winnerIDs,
		IsShowdown: isShowdown,
		IsSplitPot: isSplitOverall,
		HandRanks:  handRanks,
	}
	summaryJSON, err := json.Marshal(summary)
	if err != nil {
		summaryJSON = json.RawMessage(`{}`)
	}

	return &completedHand{
		tableID:     t.cfg.ID,
		handNumber:  t.handNumber,
		potTotal:    totalPot,
		rakeAmount:  rake,
		rngSeedHash: t.rngSeedHash,
		rngSeed:     t.rngSeed,
		isFreeGame:  t.cfg.IsFreeGame,
		flopDealt:   t.flopDealt,
		isShowdown:  isShowdown,
		showdown:    showdown,
		summaryJSON: summaryJSON,
		players:     players,
	}
}

func (t *table) stateForPlayerLocked(userID int64) TableView {
	showdownVisible := t.street == streetShowdown && t.lastShowdown != nil
	seats := make([]SeatView, t.cfg.MaxSeats)
	contributions := make([]potContribution, 0, t.cfg.MaxSeats)

	heroSeatIndex := -1
	var heroSeat *seatState
	for i := range t.cfg.MaxSeats {
		s := t.seats[i]
		if s == nil {
			seats[i] = SeatView{
				SeatIndex: i,
				Occupied:  false,
			}
			continue
		}

		isHero := s.userID == userID
		if isHero {
			heroSeatIndex = i
			heroSeat = s
		}
		if s.inHand {
			contributions = append(contributions, potContribution{
				seatIndex: i,
				userID:    s.userID,
				amount:    s.handBet,
				folded:    s.folded,
			})
		}

		var holeCards []string
		if s.inHand && (isHero || (showdownVisible && !s.folded)) {
			holeCards = []string{s.holeCards[0].code, s.holeCards[1].code}
		}

		seats[i] = SeatView{
			SeatIndex:        i,
			Occupied:         true,
			UserID:           s.userID,
			Username:         s.username,
			DisplayName:      s.displayName,
			IsBot:            s.isBot,
			Stack:            formatMoney(s.stack),
			StreetBet:        formatMoney(s.streetBet),
			HandBet:          formatMoney(s.handBet),
			InHand:           s.inHand,
			Folded:           s.folded,
			AllIn:            s.allIn,
			IsSittingOut:     s.isSittingOut,
			PendingStand:     s.pendingStand,
			AutoTopUp:        s.autoTopUp,
			TimeBankSeconds:  int(s.timeBankRemaining / time.Second),
			HasCards:         s.inHand && !s.folded,
			HoleCards:        holeCards,
			LastAction:       s.lastAction,
			LastActionAmount: formatOptionalMoney(s.lastActionAmount),
			LastPayout:       formatOptionalMoney(s.lastPayout),
			LastHandRank:     s.lastHandRank,
			LastHandRankUZ:   s.lastHandRankUZ,
			IsDealer:         i == t.dealerSeat,
			IsSmallBlind:     i == t.sbSeat,
			IsBigBlind:       i == t.bbSeat,
			IsTurn:           t.handActive && i == t.actionSeat,
		}
	}

	totalPot := totalContributionPot(contributions)
	var pots []potSlice
	if totalPot.GreaterThan(decimal.Zero) {
		if t.hasActiveAllInLocked() || !t.handActive {
			pots = buildPots(contributions)
		} else {
			activeSeats := make([]int, 0, len(contributions))
			activeUserIDs := make([]int64, 0, len(contributions))
			for _, c := range contributions {
				if !c.folded {
					activeSeats = append(activeSeats, c.seatIndex)
					activeUserIDs = append(activeUserIDs, c.userID)
				}
			}
			orderEligiblePairs(activeSeats, activeUserIDs)
			pots = []potSlice{{
				label:           "Asosiy bank",
				amount:          totalPot,
				eligibleSeats:   activeSeats,
				eligibleUserIDs: activeUserIDs,
			}}
		}
	}

	currentTurn := int64(0)
	if t.handActive && t.actionSeat >= 0 && t.seats[t.actionSeat] != nil {
		currentTurn = t.seats[t.actionSeat].userID
	}

	var deadline *time.Time
	if t.handActive && !t.turnDeadline.IsZero() {
		d := t.turnDeadline
		deadline = &d
	}

	toCall := decimal.Zero
	minRaiseTotal := decimal.Zero
	maxRaiseTotal := decimal.Zero
	canCheck := false
	canRaise := false
	canUseTimeBank := false
	heroHandLabel := ""

	if heroSeat != nil && heroSeat.inHand && !heroSeat.folded {
		codes := make([]string, 0, 2+len(t.community))
		codes = append(codes, heroSeat.holeCards[0].code, heroSeat.holeCards[1].code)
		codes = append(codes, cardsToCodes(t.community)...)
		heroHandLabel = HandRankLabelUZ(codes)
	}

	if t.handActive && heroSeat != nil && t.actionSeat == heroSeat.index && !heroSeat.folded && !heroSeat.allIn {
		if t.currentBet.GreaterThan(heroSeat.streetBet) {
			diff := t.currentBet.Sub(heroSeat.streetBet)
			toCall = decimalMin(diff, heroSeat.stack)
		} else {
			canCheck = true
		}

		maxRaiseTotal = heroSeat.streetBet.Add(heroSeat.stack)
		if heroSeat.canReRaise && maxRaiseTotal.GreaterThan(t.currentBet) {
			candidateMin := t.currentBet.Add(t.minRaise)
			if candidateMin.GreaterThan(maxRaiseTotal) {
				minRaiseTotal = maxRaiseTotal
			} else {
				minRaiseTotal = candidateMin
			}
			canRaise = true
		}
		canUseTimeBank = !heroSeat.timeBankUsedThisTurn && heroSeat.timeBankRemaining > 0
	}

	rngSeed := ""
	if !t.handActive && t.lastCompletedSeed != "" {
		rngSeed = t.lastCompletedSeed
	}

	return TableView{
		ID:              t.cfg.ID,
		Name:            t.cfg.Name,
		MaxSeats:        t.cfg.MaxSeats,
		SmallBlind:      formatMoney(t.cfg.SmallBlind),
		BigBlind:        formatMoney(t.cfg.BigBlind),
		MinBuyIn:        formatMoney(t.cfg.MinBuyIn),
		MaxBuyIn:        formatMoney(t.cfg.MaxBuyIn),
		RakePct:         t.cfg.RakePct.StringFixed(2),
		RakeCap:         formatMoney(t.cfg.RakeCap),
		TurnSeconds:     t.cfg.TurnSeconds,
		TimeBankSeconds: t.cfg.TimeBankSeconds,
		IsActive:        t.cfg.IsActive,
		IsFreeGame:      t.cfg.IsFreeGame,
		HandNumber:      t.handNumber,
		HandActive:      t.handActive,
		Street:          t.street,
		DealerSeat:      t.dealerSeat,
		SmallBlindSeat:  t.sbSeat,
		BigBlindSeat:    t.bbSeat,
		ActionSeat:      t.actionSeat,
		CurrentTurn:     currentTurn,
		TurnDeadline:    deadline,
		PotTotal:        formatMoney(totalPot),
		Pots:            toPotViews(pots),
		CurrentBet:      formatMoney(t.currentBet),
		MinRaise:        formatMoney(t.minRaise),
		ToCall:          formatMoney(toCall),
		MinRaiseTotal:   formatMoney(minRaiseTotal),
		MaxRaiseTotal:   formatMoney(maxRaiseTotal),
		CanCheck:        canCheck,
		CanRaise:        canRaise,
		CanUseTimeBank:  canUseTimeBank,
		HeroSeatIndex:   heroSeatIndex,
		HeroHandLabelUZ: heroHandLabel,
		Community:       cardsToCodes(t.community),
		RNGSeedHash:     t.rngSeedHash,
		RNGSeed:         rngSeed,
		Seats:           seats,
		LastShowdown:    cloneShowdown(t.lastShowdown),
	}
}

func (t *table) hasActiveAllInLocked() bool {
	for _, s := range t.seats {
		if s != nil && s.inHand && !s.folded && s.allIn {
			return true
		}
	}
	return false
}

func (t *table) anySeatNeedsActionLocked() bool {
	canAct := 0
	for _, s := range t.seats {
		if s == nil || !s.inHand || s.folded || s.allIn {
			continue
		}
		canAct++
		if s.streetBet.LessThan(t.currentBet) {
			return true
		}
	}
	if canAct < 2 {
		return false
	}
	for _, s := range t.seats {
		if s == nil || !s.inHand || s.folded || s.allIn {
			continue
		}
		if !s.acted {
			return true
		}
	}
	return false
}

func (t *table) postChipsLocked(seat *seatState, amount decimal.Decimal) {
	seat.stack = seat.stack.Sub(amount)
	seat.streetBet = seat.streetBet.Add(amount)
	seat.handBet = seat.handBet.Add(amount)
}

func (t *table) drawCardLocked() card {
	c := t.deck[0]
	t.deck = t.deck[1:]
	return c
}

func (t *table) dealCommunityLocked(count int) {
	for range count {
		if len(t.deck) == 0 {
			break
		}
		t.community = append(t.community, t.drawCardLocked())
	}
}

func (t *table) dealRemainingCommunityLocked() {
	remaining := 5 - len(t.community)
	if remaining > 0 {
		t.dealCommunityLocked(remaining)
	}
	if len(t.community) >= 3 {
		t.flopDealt = true
	}
}

func (t *table) nextSeatMatchingLocked(afterSeat int, match func(*seatState) bool) int {
	if t.cfg.MaxSeats <= 0 {
		return -1
	}
	start := afterSeat + 1
	if afterSeat < 0 {
		start = 0
	}
	for offset := range t.cfg.MaxSeats {
		idx := (start + offset) % t.cfg.MaxSeats
		s := t.seats[idx]
		if s != nil && match(s) {
			return idx
		}
	}
	return -1
}

func (t *table) inHandOrderFromLocked(startSeat int) []int {
	order := make([]int, 0, t.cfg.MaxSeats)
	for offset := range t.cfg.MaxSeats {
		idx := (startSeat + offset) % t.cfg.MaxSeats
		s := t.seats[idx]
		if s != nil && s.inHand {
			order = append(order, idx)
		}
	}
	return order
}

func (t *table) stopTurnTimerLocked() {
	if t.turnTimer != nil {
		t.turnTimer.Stop()
		t.turnTimer = nil
	}
	t.turnTimerGen++
}

func (t *table) stopNextHandTimerLocked() {
	if t.nextHandTimer != nil {
		t.nextHandTimer.Stop()
		t.nextHandTimer = nil
	}
	t.nextHandGen++
}

func (t *table) stopAllTimersLocked() {
	t.stopTurnTimerLocked()
	t.stopNextHandTimerLocked()
}

func cloneShowdown(src *TableShowdown) *TableShowdown {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Community = slices.Clone(src.Community)
	cp.WinnerIDs = slices.Clone(src.WinnerIDs)
	if src.Pots != nil {
		cp.Pots = make([]PotView, len(src.Pots))
		for i, p := range src.Pots {
			cp.Pots[i] = PotView{
				Label:           p.Label,
				Amount:          p.Amount,
				EligibleSeats:   slices.Clone(p.EligibleSeats),
				EligibleUserIDs: slices.Clone(p.EligibleUserIDs),
			}
		}
	}
	cp.Payouts = cloneStringMap(src.Payouts)
	cp.HandRanks = cloneStringMap(src.HandRanks)
	cp.HandRanksUZ = cloneStringMap(src.HandRanksUZ)
	if src.HoleCards != nil {
		cp.HoleCards = make(map[int64][]string, len(src.HoleCards))
		for k, v := range src.HoleCards {
			cp.HoleCards[k] = slices.Clone(v)
		}
	}
	if src.WinningCards != nil {
		cp.WinningCards = make(map[int64][]string, len(src.WinningCards))
		for k, v := range src.WinningCards {
			cp.WinningCards[k] = slices.Clone(v)
		}
	}
	return &cp
}

func cloneStringMap(src map[int64]string) map[int64]string {
	if src == nil {
		return nil
	}
	dst := make(map[int64]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func decimalMin(a decimal.Decimal, b decimal.Decimal) decimal.Decimal {
	if a.LessThanOrEqual(b) {
		return a
	}
	return b
}

func decimalMax(a decimal.Decimal, b decimal.Decimal) decimal.Decimal {
	if a.GreaterThanOrEqual(b) {
		return a
	}
	return b
}

func formatOptionalMoney(amount decimal.Decimal) string {
	if !amount.GreaterThan(decimal.Zero) {
		return ""
	}
	return formatMoney(amount)
}
