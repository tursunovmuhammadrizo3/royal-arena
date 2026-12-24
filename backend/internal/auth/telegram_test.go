package auth

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func buildSignedInitData(botToken string, fields map[string]string) string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	lines := make([]string, 0, len(keys))
	values := url.Values{}
	for _, k := range keys {
		lines = append(lines, k+"="+fields[k])
		values.Set(k, fields[k])
	}

	secretKey := computeHMACSHA256([]byte("WebAppData"), []byte(botToken))
	hash := computeHMACSHA256(secretKey, []byte(strings.Join(lines, "\n")))
	values.Set("hash", hex.EncodeToString(hash))
	return values.Encode()
}

func TestValidateTelegramInitDataValidWithReferralAndDisplayName(t *testing.T) {
	now := time.Unix(1700000000, 0)
	botToken := "123456:test-bot-token"
	userJSON, err := json.Marshal(telegramUser{
		ID:        777,
		Username:  "ali",
		FirstName: "Ali",
		LastName:  "Valiyev",
	})
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}

	raw := buildSignedInitData(botToken, map[string]string{
		"auth_date":   strconv.FormatInt(now.Add(-time.Hour).Unix(), 10),
		"start_param": "ref_42",
		"user":        string(userJSON),
	})

	payload, err := validateTelegramInitData(raw, botToken, now)
	if err != nil {
		t.Fatalf("expected valid init data, got error: %v", err)
	}
	if payload.TelegramID != 777 {
		t.Fatalf("expected telegram id 777, got %d", payload.TelegramID)
	}
	if payload.Username != "ali" {
		t.Fatalf("expected username ali, got %q", payload.Username)
	}
	if payload.DisplayName != "Ali Valiyev" {
		t.Fatalf("expected display name Ali Valiyev, got %q", payload.DisplayName)
	}
	if payload.StartParam != "ref_42" {
		t.Fatalf("expected start param ref_42, got %q", payload.StartParam)
	}
	if payload.ReferrerID == nil || *payload.ReferrerID != 42 {
		t.Fatalf("expected referrer id 42, got %v", payload.ReferrerID)
	}
}

func TestValidateTelegramInitDataJoinCodePreservesStartParam(t *testing.T) {
	now := time.Unix(1700000000, 0)
	botToken := "123456:test-bot-token"

	raw := buildSignedInitData(botToken, map[string]string{
		"auth_date":   strconv.FormatInt(now.Unix(), 10),
		"start_param": "join_ROOM99",
		"user":        `{"id":888,"username":"vali","first_name":"Vali"}`,
	})

	payload, err := validateTelegramInitData(raw, botToken, now)
	if err != nil {
		t.Fatalf("expected valid init data, got error: %v", err)
	}
	if payload.StartParam != "join_ROOM99" {
		t.Fatalf("expected start param join_ROOM99, got %q", payload.StartParam)
	}
	if payload.ReferrerID != nil {
		t.Fatalf("expected nil referrer id for join code, got %v", *payload.ReferrerID)
	}
	if payload.DisplayName != "Vali" {
		t.Fatalf("expected display name Vali, got %q", payload.DisplayName)
	}
}

func TestValidateTelegramInitDataRejectsTamperedHashAndPayload(t *testing.T) {
	now := time.Unix(1700000000, 0)
	botToken := "123456:test-bot-token"

	valid := buildSignedInitData(botToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"user":      `{"id":777,"username":"ali"}`,
	})

	parsed, err := url.ParseQuery(valid)
	if err != nil {
		t.Fatalf("parse valid query: %v", err)
	}
	origHash := parsed.Get("hash")
	replacementChar := "0"
	if strings.HasPrefix(origHash, "0") {
		replacementChar = "1"
	}
	parsed.Set("hash", replacementChar+origHash[1:])
	if _, err := validateTelegramInitData(parsed.Encode(), botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for tampered hash, got %v", err)
	}

	tampered := strings.Replace(valid, "ali", "bob", 1)
	if _, err := validateTelegramInitData(tampered, botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for tampered data, got %v", err)
	}

	if _, err := validateTelegramInitData(valid, "wrong-token", now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for wrong token, got %v", err)
	}

	if _, err := validateTelegramInitData("", botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for empty init data, got %v", err)
	}

	if _, err := validateTelegramInitData(valid+"&auth_date=1700000000", botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for duplicate key, got %v", err)
	}

	missingHash, err := url.ParseQuery(valid)
	if err != nil {
		t.Fatalf("parse valid query: %v", err)
	}
	missingHash.Del("hash")
	if _, err := validateTelegramInitData(missingHash.Encode(), botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for missing hash, got %v", err)
	}

	missingUser := buildSignedInitData(botToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
	})
	if _, err := validateTelegramInitData(missingUser, botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for missing user, got %v", err)
	}

	invalidUserID := buildSignedInitData(botToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"user":      `{"id":0,"username":"ali"}`,
	})
	if _, err := validateTelegramInitData(invalidUserID, botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for non-positive user id, got %v", err)
	}
}

func TestValidateTelegramInitDataRejectsExpiredAndFutureAuthDate(t *testing.T) {
	now := time.Unix(1700000000, 0)
	botToken := "123456:test-bot-token"

	expired := buildSignedInitData(botToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Add(-24*time.Hour-time.Second).Unix(), 10),
		"user":      `{"id":777,"username":"ali"}`,
	})
	if _, err := validateTelegramInitData(expired, botToken, now); !errors.Is(err, errExpiredInitData) {
		t.Fatalf("expected expired error, got %v", err)
	}

	boundaryValid := buildSignedInitData(botToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Add(-24*time.Hour).Unix(), 10),
		"user":      `{"id":777,"username":"ali"}`,
	})
	if _, err := validateTelegramInitData(boundaryValid, botToken, now); err != nil {
		t.Fatalf("expected exact 24h boundary to be valid, got %v", err)
	}

	future := buildSignedInitData(botToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10),
		"user":      `{"id":777,"username":"ali"}`,
	})
	if _, err := validateTelegramInitData(future, botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for future auth_date, got %v", err)
	}

	nonPositive := buildSignedInitData(botToken, map[string]string{
		"auth_date": "0",
		"user":      `{"id":777,"username":"ali"}`,
	})
	if _, err := validateTelegramInitData(nonPositive, botToken, now); !errors.Is(err, errInvalidInitData) {
		t.Fatalf("expected invalid error for zero auth_date, got %v", err)
	}
}

func TestValidateTelegramInitDataRejectsMissingBotToken(t *testing.T) {
	now := time.Unix(1700000000, 0)
	if _, err := validateTelegramInitData("auth_date=1700000000", "", now); !errors.Is(err, errMissingTelegramToken) {
		t.Fatalf("expected missing bot token error, got %v", err)
	}
}

func TestParseReferrerID(t *testing.T) {
	if got := parseReferrerID("ref_123"); got == nil || *got != 123 {
		t.Fatalf("expected 123, got %v", got)
	}
	for _, invalid := range []string{"", "123", "ref_", "ref_0", "ref_-5", "ref_abc", "join_123", "ref_12x"} {
		if got := parseReferrerID(invalid); got != nil {
			t.Fatalf("expected nil for %q, got %v", invalid, *got)
		}
	}
}

func TestParseReferrerCode(t *testing.T) {
	if got := parseReferrerCode("ref_K7X9M2PQ"); got != "K7X9M2PQ" {
		t.Fatalf("expected K7X9M2PQ, got %q", got)
	}
	if got := parseReferrerCode("ref_k7x9m2pq"); got != "K7X9M2PQ" {
		t.Fatalf("expected normalized public code, got %q", got)
	}
	if got := parseReferrerCode("invite_chess_s2_rK7X9M2PQ"); got != "K7X9M2PQ" {
		t.Fatalf("expected normalized public code from inline invite, got %q", got)
	}
	if got := parseReferrerID("invite_bura_r456"); got == nil || *got != 456 {
		t.Fatalf("expected referrer id 456 from inline invite, got %v", got)
	}
	for _, invalid := range []string{"ref_123", "ref_K7X9M2P0", "ref_K7X9M2P", "join_K7X9M2PQ"} {
		if got := parseReferrerCode(invalid); got != "" {
			t.Fatalf("expected empty for %q, got %q", invalid, got)
		}
	}
}

func TestBuildDisplayName(t *testing.T) {
	if got := buildDisplayName(" Ali ", " Valiyev "); got != "Ali Valiyev" {
		t.Fatalf("unexpected combined name: %q", got)
	}
	if got := buildDisplayName("Ali", ""); got != "Ali" {
		t.Fatalf("unexpected first-only name: %q", got)
	}
	if got := buildDisplayName("", "Valiyev"); got != "Valiyev" {
		t.Fatalf("unexpected last-only name: %q", got)
	}
	longName := strings.Repeat("ў", maxDisplayNameLen+20)
	truncated := buildDisplayName(longName, "")
	if len([]rune(truncated)) != maxDisplayNameLen {
		t.Fatalf("expected %d runes, got %d", maxDisplayNameLen, len([]rune(truncated)))
	}
}
