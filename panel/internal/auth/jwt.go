package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	algorithm  = "HmacSHA256"
	expireTime = 7 * 24 * time.Hour
	// maxTokenLength is several times what the longest user name needs.
	maxTokenLength = 4 << 10
)

type Claims struct {
	// ID tells the sign-ins of an account apart. Tokens of older panels have
	// none.
	ID     string `json:"jti,omitempty"`
	Sub    string `json:"sub"`
	Iat    int64  `json:"iat"`
	IatMs  int64  `json:"iat_ms"`
	Exp    int64  `json:"exp"`
	User   string `json:"user"`
	Name   string `json:"name"`
	RoleID int    `json:"role_id"`
}

// SessionID names the sign-in a token belongs to. Without an ID that is the
// account and the millisecond the token was made in.
func (c Claims) SessionID() string {
	if c.ID != "" {
		return c.ID
	}
	return c.Sub + "-" + strconv.FormatInt(c.IatMs, 10)
}

type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

func GenerateToken(userID int64, username string, roleID int, secret string) (string, error) {
	return GenerateTokenAt(userID, username, roleID, secret, time.Now())
}

func GenerateTokenAt(userID int64, username string, roleID int, secret string, now time.Time) (string, error) {
	header := tokenHeader{Alg: algorithm, Typ: "JWT"}
	claims := Claims{
		ID:     rand.Text(),
		Sub:    strconv.FormatInt(userID, 10),
		Iat:    now.Unix(),
		IatMs:  now.UnixMilli(),
		Exp:    now.Add(expireTime).Unix(),
		User:   username,
		Name:   username,
		RoleID: roleID,
	}

	headerPart, err := encodeJSON(header)
	if err != nil {
		return "", err
	}
	payloadPart, err := encodeJSON(claims)
	if err != nil {
		return "", err
	}
	sig := sign(headerPart+"."+payloadPart, secret)

	return headerPart + "." + payloadPart + "." + sig, nil
}

func ValidateToken(token, secret string) (Claims, bool) {
	claims, err := ParseClaims(token, secret)
	if err != nil {
		return Claims{}, false
	}
	return claims, true
}

func ParseClaims(token, secret string) (Claims, error) {
	if len(token) > maxTokenLength {
		return Claims{}, errors.New("invalid token")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("invalid token")
	}

	signedContent := parts[0] + "." + parts[1]
	expected := sign(signedContent, secret)
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return Claims{}, errors.New("invalid signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, err
	}

	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, err
	}

	if claims.Exp <= time.Now().Unix() {
		return Claims{}, errors.New("token expired")
	}

	return claims, nil
}

func encodeJSON(v interface{}) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func sign(content, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(content))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
