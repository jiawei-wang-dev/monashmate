package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

const minimumHMACSecretBytes = 32

type TokenClaims struct {
	Subject     string              `json:"sub"`
	IssuedAt    int64               `json:"iat"`
	ExpiresAt   int64               `json:"exp"`
	Role        Role                `json:"role,omitempty"`
	Departments []fact.DepartmentID `json:"departments,omitempty"`
}

type TokenManager struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewTokenManager(secret string, ttl time.Duration) (*TokenManager, error) {
	if len([]byte(secret)) < minimumHMACSecretBytes {
		return nil, fmt.Errorf("%w: HMAC secret must contain at least %d bytes", ErrInvalidConfig, minimumHMACSecretBytes)
	}
	if ttl <= 0 {
		return nil, fmt.Errorf("%w: token TTL must be positive", ErrInvalidConfig)
	}
	return &TokenManager{secret: []byte(secret), ttl: ttl, now: time.Now}, nil
}

func (m *TokenManager) Issue(principal Principal) (string, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return "", ErrTokenSubjectMissing
	}
	now := m.now().UTC()
	claims := TokenClaims{
		Subject:     principal.UserID,
		IssuedAt:    now.Unix(),
		ExpiresAt:   now.Add(m.ttl).Unix(),
		Role:        principal.Role,
		Departments: append([]fact.DepartmentID(nil), principal.DepartmentScope.Departments...),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("encode token claims: %w", err)
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	signature := m.sign(encodedPayload)
	return "v1." + encodedPayload + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (m *TokenManager) Verify(token string) (TokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" || parts[1] == "" || parts[2] == "" {
		return TokenClaims{}, ErrMalformedToken
	}
	suppliedSignature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return TokenClaims{}, ErrMalformedToken
	}
	if !hmac.Equal(suppliedSignature, m.sign(parts[1])) {
		return TokenClaims{}, ErrInvalidSignature
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return TokenClaims{}, ErrMalformedToken
	}
	var claims TokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return TokenClaims{}, ErrMalformedToken
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return TokenClaims{}, ErrTokenSubjectMissing
	}
	now := m.now().UTC().Unix()
	if claims.ExpiresAt <= now {
		return TokenClaims{}, ErrTokenExpired
	}
	if claims.IssuedAt <= 0 || claims.ExpiresAt <= claims.IssuedAt || claims.IssuedAt > now+60 {
		return TokenClaims{}, ErrMalformedToken
	}
	return claims, nil
}

func (m *TokenManager) sign(encodedPayload string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	_, _ = mac.Write([]byte(encodedPayload))
	return mac.Sum(nil)
}
