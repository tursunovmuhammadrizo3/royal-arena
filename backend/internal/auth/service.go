package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
)

const (
	rolePlayer = "player"
	roleAdmin  = "admin"

	providerTelegram = "telegram"
	providerEmail    = "email"

	defaultLang  = "ru"
	defaultTheme = "royal_stake"

	moneyScale int32 = 9
)

var (
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrUserBlocked         = errors.New("account is blocked")
	ErrForbidden           = errors.New("forbidden")
	ErrNotConfigured       = errors.New("auth service not configured")
	ErrDevLoginDisabled    = errors.New("dev login endpoint is disabled")
	ErrInvalidTermsVersion = errors.New("invalid terms version")
	ErrInvalidPreference   = errors.New("invalid preference value")
	errUserNotFound        = errors.New("user not found")

	termsVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
	allowedLangs        = []string{"uz", "ru", "en"}
	allowedThemes       = []string{"royal_stake", "stake_ocean", "roobet_midnight"}
)

type Config struct {
	AppEnv              string
	TelegramBotToken    string
	TelegramBotUsername string
	JWTSecret           string
	AdminJWTSecret      string
	JWTTTL              time.Duration
}

type Service struct {
	pool   *pgxpool.Pool
	cfg    Config
	logger *slog.Logger
	now    func() time.Time
}

type PlayerProfile struct {
	ID                   int64      `json:"id"`
	PublicCode           string     `json:"public_code"`
	Username             string     `json:"username"`
	DisplayName          string     `json:"display_name"`
	ELORating            int        `json:"elo_rating"`
	Balance              string     `json:"balance"`
	LockedBalance        string     `json:"locked_balance"`
	WagerRemaining       string     `json:"wager_remaining"`
	ReferralLink         string     `json:"referral_link"`
	AcceptedTermsAt      *time.Time `json:"accepted_terms_at"`
	AcceptedTermsVersion string     `json:"accepted_terms_version"`
	PreferredLang        string     `json:"preferred_lang"`
	PreferredTheme       string     `json:"preferred_theme"`
	OnboardingCompleted  bool       `json:"onboarding_completed"`
	FreeGamesUsedToday   int        `json:"free_games_used_today"`
	FreeGamesRemaining   int        `json:"free_games_remaining"`
	FreerollTickets      int        `json:"freeroll_tickets"`
}

type TelegramAuthResult struct {
	Token      string        `json:"token"`
	User       PlayerProfile `json:"user"`
	StartParam string        `json:"start_param"`
}

type AdminProfile struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type AdminAuthResult struct {
	Token string       `json:"token"`
	Admin AdminProfile `json:"admin"`
}

type telegramUserRow struct {
	profile   PlayerProfile
	role      string
	isBlocked bool
}

func NewService(pool *pgxpool.Pool, cfg Config, logger *slog.Logger) *Service {
	return &Service{
		pool:   pool,
		cfg:    cfg,
		logger: logger,
		now:    time.Now,
	}
}

func (s *Service) AuthenticateTelegram(ctx context.Context, rawInitData string) (TelegramAuthResult, error) {
	if s.cfg.JWTSecret == "" || s.cfg.TelegramBotToken == "" {
		return TelegramAuthResult{}, ErrNotConfigured
	}

	now := s.now()
	payload, err := validateTelegramInitData(rawInitData, s.cfg.TelegramBotToken, now)
	if err != nil {
		return TelegramAuthResult{}, err
	}

	return s.loginOrCreateTelegramUser(ctx, payload, now)
}

func (s *Service) AuthenticateDev(ctx context.Context, telegramID int64, rawUsername string, rawStartParam string) (TelegramAuthResult, error) {
	if s.cfg.AppEnv != config.EnvDev {
		return TelegramAuthResult{}, ErrDevLoginDisabled
	}
	if s.cfg.JWTSecret == "" {
		return TelegramAuthResult{}, ErrNotConfigured
	}
	if telegramID <= 0 {
		return TelegramAuthResult{}, ErrInvalidCredentials
	}
	startParam := strings.TrimSpace(rawStartParam)
	return s.loginOrCreateTelegramUser(ctx, telegramPayload{
		TelegramID:   telegramID,
		Username:     strings.TrimSpace(rawUsername),
		StartParam:   startParam,
		ReferrerID:   parseReferrerID(startParam),
		ReferrerCode: parseReferrerCode(startParam),
	}, s.now())
}

func (s *Service) loginOrCreateTelegramUser(ctx context.Context, payload telegramPayload, now time.Time) (TelegramAuthResult, error) {
	providerUID := strconv.FormatInt(payload.TelegramID, 10)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TelegramAuthResult{}, fmt.Errorf("begin telegram auth transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	lockKey := providerTelegram + ":" + providerUID
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", lockKey); err != nil {
		return TelegramAuthResult{}, fmt.Errorf("acquire telegram auth lock: %w", err)
	}

	userRow, err := findTelegramUser(ctx, tx, providerUID)
	if errors.Is(err, pgx.ErrNoRows) {
		userRow, err = createTelegramUser(ctx, tx, providerUID, payload.Username, payload.DisplayName, payload.ReferrerID, payload.ReferrerCode)
		if err != nil {
			return TelegramAuthResult{}, err
		}
	} else if err != nil {
		return TelegramAuthResult{}, err
	}

	if userRow.isBlocked {
		return TelegramAuthResult{}, ErrUserBlocked
	}

	if err := tx.Commit(ctx); err != nil {
		return TelegramAuthResult{}, fmt.Errorf("commit telegram auth transaction: %w", err)
	}

	userRow.profile.ReferralLink = BuildReferralLink(s.cfg.TelegramBotUsername, userRow.profile.PublicCode)
	userRow.profile.FreeGamesRemaining = computeFreeGamesRemaining(db.GetFreeDailyGamesLimit(ctx, s.pool), userRow.profile.FreeGamesUsedToday)

	token, err := signToken(s.cfg.JWTSecret, userRow.profile.ID, userRow.role, tokenTypePlayer, s.cfg.JWTTTL, now)
	if err != nil {
		return TelegramAuthResult{}, err
	}

	return TelegramAuthResult{
		Token:      token,
		User:       userRow.profile,
		StartParam: payload.StartParam,
	}, nil
}

func (s *Service) AuthenticateAdmin(ctx context.Context, rawEmail string, password string) (AdminAuthResult, error) {
	if s.cfg.AdminJWTSecret == "" {
		return AdminAuthResult{}, ErrNotConfigured
	}

	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if email == "" || password == "" {
		return AdminAuthResult{}, ErrInvalidCredentials
	}

	var (
		userID       int64
		username     string
		role         string
		isBlocked    bool
		passwordHash string
	)

	err := s.pool.QueryRow(ctx, `
		SELECT u.id, COALESCE(u.username, ''), u.role, u.is_blocked, COALESCE(ui.password_hash, '')
		FROM user_identities ui
		JOIN users u ON u.id = ui.user_id
		WHERE ui.provider = $1 AND ui.provider_uid = $2
	`, providerEmail, email).Scan(&userID, &username, &role, &isBlocked, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminAuthResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return AdminAuthResult{}, fmt.Errorf("query admin identity: %w", err)
	}

	if passwordHash == "" {
		return AdminAuthResult{}, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		return AdminAuthResult{}, ErrInvalidCredentials
	}

	if isBlocked {
		return AdminAuthResult{}, ErrUserBlocked
	}
	if role != roleAdmin {
		return AdminAuthResult{}, ErrForbidden
	}

	token, err := signToken(s.cfg.AdminJWTSecret, userID, role, tokenTypeAdmin, s.cfg.JWTTTL, s.now())
	if err != nil {
		return AdminAuthResult{}, err
	}

	return AdminAuthResult{
		Token: token,
		Admin: AdminProfile{
			ID:       userID,
			Email:    email,
			Username: username,
			Role:     role,
		},
	}, nil
}

func (s *Service) GetPlayerProfile(ctx context.Context, userID int64) (PlayerProfile, error) {
	var (
		profile   PlayerProfile
		isBlocked bool
		balStr    string
		lockedStr string
		wagerStr  string
	)

	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.public_code, COALESCE(u.username, ''), COALESCE(u.display_name, ''), u.elo_rating, u.is_blocked,
		       u.accepted_terms_at, COALESCE(u.accepted_terms_version, ''),
		       COALESCE(NULLIF(u.preferred_lang, ''), 'ru'), COALESCE(NULLIF(u.preferred_theme, ''), 'royal_stake'),
		       u.onboarding_completed,
		       CASE WHEN u.free_games_reset_date < CURRENT_DATE THEN 0 ELSE u.free_games_used_today END,
		       u.freeroll_tickets,
		       w.balance::text, w.locked_balance::text, w.wager_remaining::text
		FROM users u
		JOIN wallets w ON w.user_id = u.id
		WHERE u.id = $1
	`, userID).Scan(
		&profile.ID,
		&profile.PublicCode,
		&profile.Username,
		&profile.DisplayName,
		&profile.ELORating,
		&isBlocked,
		&profile.AcceptedTermsAt,
		&profile.AcceptedTermsVersion,
		&profile.PreferredLang,
		&profile.PreferredTheme,
		&profile.OnboardingCompleted,
		&profile.FreeGamesUsedToday,
		&profile.FreerollTickets,
		&balStr,
		&lockedStr,
		&wagerStr,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlayerProfile{}, errUserNotFound
	}
	if err != nil {
		return PlayerProfile{}, fmt.Errorf("query player profile: %w", err)
	}
	if isBlocked {
		return PlayerProfile{}, ErrUserBlocked
	}

	if err := assignFormattedBalances(&profile, balStr, lockedStr, wagerStr); err != nil {
		return PlayerProfile{}, err
	}
	profile.ReferralLink = BuildReferralLink(s.cfg.TelegramBotUsername, profile.PublicCode)
	profile.FreeGamesRemaining = computeFreeGamesRemaining(db.GetFreeDailyGamesLimit(ctx, s.pool), profile.FreeGamesUsedToday)
	return profile, nil
}

func (s *Service) CompleteOnboarding(ctx context.Context, userID int64) (PlayerProfile, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users
		SET onboarding_completed = TRUE
		WHERE id = $1
	`, userID)
	if err != nil {
		return PlayerProfile{}, fmt.Errorf("complete onboarding: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return PlayerProfile{}, errUserNotFound
	}
	return s.GetPlayerProfile(ctx, userID)
}

func (s *Service) AcceptTerms(ctx context.Context, userID int64, rawVersion string) (PlayerProfile, error) {
	version := strings.TrimSpace(rawVersion)
	if version == "" || len(version) > 16 || !termsVersionPattern.MatchString(version) {
		return PlayerProfile{}, ErrInvalidTermsVersion
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE users
		SET accepted_terms_at = NOW(), accepted_terms_version = $1
		WHERE id = $2
	`, version, userID)
	if err != nil {
		return PlayerProfile{}, fmt.Errorf("accept terms: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return PlayerProfile{}, errUserNotFound
	}

	return s.GetPlayerProfile(ctx, userID)
}

func (s *Service) UpdatePreferences(ctx context.Context, userID int64, rawLang *string, rawTheme *string) (PlayerProfile, error) {
	if rawLang == nil && rawTheme == nil {
		return PlayerProfile{}, ErrInvalidPreference
	}

	var (
		langVal  *string
		themeVal *string
	)
	if rawLang != nil {
		lang := strings.ToLower(strings.TrimSpace(*rawLang))
		if !slices.Contains(allowedLangs, lang) {
			return PlayerProfile{}, ErrInvalidPreference
		}
		langVal = &lang
	}
	if rawTheme != nil {
		theme := strings.ToLower(strings.TrimSpace(*rawTheme))
		if !slices.Contains(allowedThemes, theme) {
			return PlayerProfile{}, ErrInvalidPreference
		}
		themeVal = &theme
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE users
		SET preferred_lang = COALESCE($1, preferred_lang),
		    preferred_theme = COALESCE($2, preferred_theme)
		WHERE id = $3
	`, langVal, themeVal, userID)
	if err != nil {
		return PlayerProfile{}, fmt.Errorf("update preferences: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return PlayerProfile{}, errUserNotFound
	}

	return s.GetPlayerProfile(ctx, userID)
}

func (s *Service) getUserStatus(ctx context.Context, userID int64) (string, bool, error) {
	var (
		role      string
		isBlocked bool
	)

	err := s.pool.QueryRow(ctx, "SELECT role, is_blocked FROM users WHERE id = $1", userID).Scan(&role, &isBlocked)
	if err != nil {
		return "", false, err
	}

	return role, isBlocked, nil
}

func findTelegramUser(ctx context.Context, tx pgx.Tx, providerUID string) (telegramUserRow, error) {
	var (
		row       telegramUserRow
		balStr    string
		lockedStr string
		wagerStr  string
	)
	err := tx.QueryRow(ctx, `
		SELECT u.id, u.public_code, COALESCE(u.username, ''), COALESCE(u.display_name, ''), u.elo_rating, u.role, u.is_blocked,
		       u.accepted_terms_at, COALESCE(u.accepted_terms_version, ''),
		       COALESCE(NULLIF(u.preferred_lang, ''), 'ru'), COALESCE(NULLIF(u.preferred_theme, ''), 'royal_stake'),
		       u.onboarding_completed,
		       CASE WHEN u.free_games_reset_date < CURRENT_DATE THEN 0 ELSE u.free_games_used_today END,
		       u.freeroll_tickets,
		       w.balance::text, w.locked_balance::text, w.wager_remaining::text
		FROM user_identities ui
		JOIN users u ON u.id = ui.user_id
		JOIN wallets w ON w.user_id = u.id
		WHERE ui.provider = $1 AND ui.provider_uid = $2
	`, providerTelegram, providerUID).Scan(
		&row.profile.ID,
		&row.profile.PublicCode,
		&row.profile.Username,
		&row.profile.DisplayName,
		&row.profile.ELORating,
		&row.role,
		&row.isBlocked,
		&row.profile.AcceptedTermsAt,
		&row.profile.AcceptedTermsVersion,
		&row.profile.PreferredLang,
		&row.profile.PreferredTheme,
		&row.profile.OnboardingCompleted,
		&row.profile.FreeGamesUsedToday,
		&row.profile.FreerollTickets,
		&balStr,
		&lockedStr,
		&wagerStr,
	)
	if err != nil {
		return telegramUserRow{}, err
	}
	if err := assignFormattedBalances(&row.profile, balStr, lockedStr, wagerStr); err != nil {
		return telegramUserRow{}, err
	}

	return row, nil
}

func createTelegramUser(ctx context.Context, tx pgx.Tx, providerUID string, rawUsername string, displayName string, referrerID *int64, referrerCode string) (telegramUserRow, error) {
	usernamePtr, err := pickAvailableUsername(ctx, tx, rawUsername)
	if err != nil {
		return telegramUserRow{}, err
	}

	publicCode, err := GenerateUniquePublicCode(ctx, tx)
	if err != nil {
		return telegramUserRow{}, err
	}
	var (
		userID    int64
		eloRating int
	)
	if err := tx.QueryRow(ctx, `
		INSERT INTO users (public_code, username, display_name, role)
		VALUES ($1, $2, $3, $4)
		RETURNING id, elo_rating
	`, publicCode, usernamePtr, displayName, rolePlayer).Scan(&userID, &eloRating); err != nil {
		return telegramUserRow{}, fmt.Errorf("insert user: %w", err)
	}

	if referrerCode != "" {
		var resolvedID int64
		err := tx.QueryRow(ctx, "SELECT id FROM users WHERE public_code = $1 AND is_bot = FALSE", referrerCode).Scan(&resolvedID)
		if err == nil {
			referrerID = &resolvedID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return telegramUserRow{}, fmt.Errorf("check referrer public code: %w", err)
		}
	}
	if referrerID != nil && *referrerID != userID {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1 AND is_bot = FALSE)", *referrerID).Scan(&exists); err != nil {
			return telegramUserRow{}, fmt.Errorf("check referrer: %w", err)
		}
		if exists {
			if _, err := tx.Exec(ctx, "UPDATE users SET referrer_id = $1 WHERE id = $2", *referrerID, userID); err != nil {
				return telegramUserRow{}, fmt.Errorf("attach referrer: %w", err)
			}
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO user_identities (user_id, provider, provider_uid)
		VALUES ($1, $2, $3)
	`, userID, providerTelegram, providerUID); err != nil {
		return telegramUserRow{}, fmt.Errorf("insert telegram identity: %w", err)
	}

	var (
		row       telegramUserRow
		balStr    string
		lockedStr string
		wagerStr  string
	)
	row.profile.ID = userID
	row.profile.PublicCode = publicCode
	row.profile.DisplayName = displayName
	row.profile.ELORating = eloRating
	row.profile.PreferredLang = defaultLang
	row.profile.PreferredTheme = defaultTheme
	row.role = rolePlayer
	if usernamePtr != nil {
		row.profile.Username = *usernamePtr
	}

	if err := tx.QueryRow(ctx, `
		INSERT INTO wallets (user_id, balance, locked_balance, wager_remaining)
		VALUES ($1, 0, 0, 0)
		RETURNING balance::text, locked_balance::text, wager_remaining::text
	`, userID).Scan(&balStr, &lockedStr, &wagerStr); err != nil {
		return telegramUserRow{}, fmt.Errorf("insert wallet: %w", err)
	}
	if err := assignFormattedBalances(&row.profile, balStr, lockedStr, wagerStr); err != nil {
		return telegramUserRow{}, err
	}

	return row, nil
}

func BuildReferralLink(botUsername string, publicCode string) string {
	username := strings.TrimPrefix(strings.TrimSpace(botUsername), "@")
	code, ok := normalizePublicCode(publicCode)
	if username == "" || !ok {
		return ""
	}
	return fmt.Sprintf("https://t.me/%s?startapp=ref_%s", username, code)
}

func assignFormattedBalances(profile *PlayerProfile, balStr string, lockedStr string, wagerStr string) error {
	var err error
	if profile.Balance, err = formatMoney(balStr); err != nil {
		return err
	}
	if profile.LockedBalance, err = formatMoney(lockedStr); err != nil {
		return err
	}
	if profile.WagerRemaining, err = formatMoney(wagerStr); err != nil {
		return err
	}
	return nil
}

func formatMoney(raw string) (string, error) {
	value, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("parse decimal %q: %w", raw, err)
	}
	return value.StringFixed(moneyScale), nil
}

func pickAvailableUsername(ctx context.Context, tx pgx.Tx, candidate string) (*string, error) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" || len(trimmed) > 64 {
		return nil, nil
	}

	var taken bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE username = $1)", trimmed).Scan(&taken); err != nil {
		return nil, fmt.Errorf("check username availability: %w", err)
	}
	if taken {
		return nil, nil
	}

	return &trimmed, nil
}

func computeFreeGamesRemaining(limit int, used int) int {
	if limit <= 0 {
		return 0
	}
	if used < 0 {
		return limit
	}
	rem := limit - used
	if rem < 0 {
		return 0
	}
	return rem
}
