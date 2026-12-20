package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	tokenTypePlayer = "player"
	tokenTypeAdmin  = "admin"
	maxIssuedSkew   = 5 * time.Minute
)

var (
	errInvalidToken = errors.New("invalid token")
	errExpiredToken = errors.New("token expired")
	errMissingSecret = errors.New("jwt secret not configured")
)

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type Claims struct {
	UserID    int64  `json:"sub"`
	Role      string `json:"role"`
	TokenType string `json:"typ"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

func signToken(secret string, userID int64, role string, tokenType string, ttl time.Duration, now time.Time) (string, error) {
	if secret == "" {
		return "", errMissingSecret
	}

	headerBytes, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", err
	}

	claims := Claims{
		UserID:    userID,
		Role:      role,
		TokenType: tokenType,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(ttl).Unix(),
	}
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	signature := computeHMACSHA256([]byte(secret), []byte(signingInput))

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func verifyToken(secret string, token string, expectedType string, now time.Time) (Claims, error) {
	if secret == "" {
		return Claims{}, errMissingSecret
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errInvalidToken
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, errInvalidToken
	}

	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return Claims{}, errInvalidToken
	}
	if header.Alg != "HS256" || header.Typ != "JWT" {
		return Claims{}, errInvalidToken
	}

	providedSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, errInvalidToken
	}

	signingInput := parts[0] + "." + parts[1]
	expectedSig := computeHMACSHA256([]byte(secret), []byte(signingInput))
	if !hmac.Equal(providedSig, expectedSig) {
		return Claims{}, errInvalidToken
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, errInvalidToken
	}

	var claims Claims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return Claims{}, errInvalidToken
	}

	if claims.UserID <= 0 || claims.TokenType != expectedType {
		return Claims{}, errInvalidToken
	}
	if claims.ExpiresAt <= now.Unix() {
		return Claims{}, errExpiredToken
	}
	if claims.IssuedAt > now.Add(maxIssuedSkew).Unix() {
		return Claims{}, errInvalidToken
	}

	return claims, nil
}

func computeHMACSHA256(key []byte, message []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(message)
	return mac.Sum(nil)
}
