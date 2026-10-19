package auth

import (
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const minimumPasswordLength = 8

func HashPassword(password string) (string, error) {
	if len(password) < minimumPasswordLength {
		return "", fmt.Errorf("%w: password must contain at least %d bytes", ErrInvalidArgument, minimumPasswordLength)
	}
	if len(password) > 72 {
		return "", fmt.Errorf("%w: password must not exceed 72 bytes", ErrInvalidArgument)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func VerifyPassword(password, passwordHash string) bool {
	if strings.TrimSpace(passwordHash) == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) == nil
}
