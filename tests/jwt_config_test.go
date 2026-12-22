package tests

import (
	"testing"

	"github.com/sameepkat/ushort/internal/utils"
)

func TestJWTConfigValidation(t *testing.T) {
	t.Setenv("JWT_SECRET", "")

	if err := utils.ValidateJWTConfig(false); err != nil {
		t.Fatalf("expected dev mode without JWT_SECRET to succeed, got: %v", err)
	}
	if err := utils.ValidateJWTConfig(true); err == nil {
		t.Fatal("expected release mode without JWT_SECRET to fail")
	}

	t.Setenv("JWT_SECRET", "a-strong-test-secret")
	if err := utils.ValidateJWTConfig(true); err != nil {
		t.Fatalf("expected release mode with JWT_SECRET to succeed, got: %v", err)
	}
}
