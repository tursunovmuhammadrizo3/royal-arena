package auth

import (
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxInitDataAge     = 24 * time.Hour
	maxInitDataSkew    = 5 * time.Minute
	maxDisplayNameLen  = 128
	referralCodePrefix = "ref_"
)

var (
	errInvalidInitData      = errors.New("invalid telegram init data")
	errExpiredInitData      = errors.New("telegram init data expired")
	errMissingTelegramToken = errors.New("telegram bot token not configured")
)

type telegramUser struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

type telegramPayload struct {
	TelegramID   int64
	Username     string
	DisplayName  string
	StartParam   string
	ReferrerID   *int64
	ReferrerCode string
}

func validateTelegramInitData(rawInitData string, botToken string, now time.Time) (telegramPayload, error) {
	if botToken == "" {
		return telegramPayload{}, errMissingTelegramToken
	}

	trimmed := strings.TrimSpace(rawInitData)
	if trimmed == "" {
		return telegramPayload{}, errInvalidInitData
	}

	values, err := url.ParseQuery(trimmed)
	if err != nil {
		return telegramPayload{}, errInvalidInitData
	}

	for _, list := range values {
		if len(list) != 1 {
			return telegramPayload{}, errInvalidInitData
		}
	}

	providedHashHex := values.Get("hash")
	if providedHashHex == "" {
		return telegramPayload{}, errInvalidInitData
	}

	providedHash, err := hex.DecodeString(providedHashHex)
	if err != nil {
		return telegramPayload{}, errInvalidInitData
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		if key != "hash" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)

	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+values.Get(key))
	}
	dataCheckString := strings.Join(lines, "\n")

	secretKey := computeHMACSHA256([]byte("WebAppData"), []byte(botToken))
	expectedHash := computeHMACSHA256(secretKey, []byte(dataCheckString))
	if !hmac.Equal(providedHash, expectedHash) {
		return telegramPayload{}, errInvalidInitData
	}

	authDateRaw := values.Get("auth_date")
	authDateUnix, err := strconv.ParseInt(authDateRaw, 10, 64)
	if err != nil || authDateUnix <= 0 {
		return telegramPayload{}, errInvalidInitData
	}

	authTime := time.Unix(authDateUnix, 0)
	if now.Sub(authTime) > maxInitDataAge {
		return telegramPayload{}, errExpiredInitData
	}
	if authTime.Sub(now) > maxInitDataSkew {
		return telegramPayload{}, errInvalidInitData
	}

	userRaw := values.Get("user")
	if userRaw == "" {
		return telegramPayload{}, errInvalidInitData
	}

	var tgUser telegramUser
	if err := json.Unmarshal([]byte(userRaw), &tgUser); err != nil {
		return telegramPayload{}, errInvalidInitData
	}
	if tgUser.ID <= 0 {
		return telegramPayload{}, errInvalidInitData
	}

	startParam := strings.TrimSpace(values.Get("start_param"))
	return telegramPayload{
		TelegramID:   tgUser.ID,
		Username:     strings.TrimSpace(tgUser.Username),
		DisplayName:  buildDisplayName(tgUser.FirstName, tgUser.LastName),
		StartParam:   startParam,
		ReferrerID:   parseReferrerID(startParam),
		ReferrerCode: parseReferrerCode(startParam),
	}, nil
}

func buildDisplayName(firstName string, lastName string) string {
	first := strings.TrimSpace(firstName)
	last := strings.TrimSpace(lastName)
	var combined string
	switch {
	case first != "" && last != "":
		combined = first + " " + last
	case first != "":
		combined = first
	default:
		combined = last
	}
	runes := []rune(combined)
	if len(runes) > maxDisplayNameLen {
		return string(runes[:maxDisplayNameLen])
	}
	return combined
}

func extractRefToken(startParam string) string {
	trimmed := strings.TrimSpace(startParam)
	if strings.HasPrefix(trimmed, referralCodePrefix) {
		return strings.TrimPrefix(trimmed, referralCodePrefix)
	}
	if strings.HasPrefix(trimmed, "invite_") {
		if idx := strings.LastIndex(trimmed, "_r"); idx != -1 {
			return trimmed[idx+2:]
		}
	}
	return ""
}

func parseReferrerID(startParam string) *int64 {
	idText := extractRefToken(startParam)
	if idText == "" {
		return nil
	}

	referrerID, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || referrerID <= 0 {
		return nil
	}

	return &referrerID
}

func parseReferrerCode(startParam string) string {
	token := extractRefToken(startParam)
	if token == "" {
		return ""
	}
	code, ok := normalizePublicCode(token)
	if !ok {
		return ""
	}
	return code
}
