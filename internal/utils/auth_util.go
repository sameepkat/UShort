package utils

import (
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sameepkat/ushort/internal/models"
	"golang.org/x/crypto/bcrypt"
)

var (
	jwtSecretWarnOnce sync.Once
)

// ValidateJWTConfig fails fast in release mode when JWT_SECRET is not configured.
func ValidateJWTConfig(isRelease bool) error {
	if isRelease && os.Getenv("JWT_SECRET") == "" {
		return fmt.Errorf("JWT_SECRET environment variable must be set in release mode")
	}
	return nil
}

// GetJWTKey returns the HMAC signing secret from JWT_SECRET, falling back to a dev default with a warning.
func GetJWTKey() []byte {
	if secret := os.Getenv("JWT_SECRET"); secret != "" {
		return []byte(secret)
	}
	jwtSecretWarnOnce.Do(func() {
		log.Println("WARNING: JWT_SECRET not set; using insecure default secret (dev only)")
	})
	return []byte("asupersecretkey")
}

func GenerateHashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func CompareHashPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func ParseToken(tokenString string) (claims *models.Claims, err error) {
	token, err := jwt.ParseWithClaims(tokenString, &models.Claims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return GetJWTKey(), nil
	})

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*models.Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	return claims, nil
}
