package tests

import (
	"errors"
	"testing"

	"github.com/sameepkat/ushort/internal/service"
)

func TestValidateOriginalURL(t *testing.T) {
	valid := []string{
		"https://example.com",
		"http://example.com/path?a=1#frag",
		"https://sub.domain.co.uk:8443/hello",
	}
	for _, u := range valid {
		if err := service.ValidateOriginalURL(u); err != nil {
			t.Errorf("expected valid URL %q, got error: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"example.com",
		"ftp://example.com/file",
		"javascript:alert(1)",
		"https://",
	}
	for _, u := range invalid {
		if err := service.ValidateOriginalURL(u); !errors.Is(err, service.ErrInvalidURL) {
			t.Errorf("expected ErrInvalidURL for %q, got: %v", u, err)
		}
	}
}

func TestValidateCustomCode(t *testing.T) {
	valid := []string{"abc", "my-link_1", "Launch2026"}
	for _, code := range valid {
		if err := service.ValidateCustomCode(code); err != nil {
			t.Errorf("expected valid code %q, got error: %v", code, err)
		}
	}

	reserved := []string{"login", "Signup", "URLS", "shorten", "logout", "continue", "favicon.ico"}
	for _, code := range reserved {
		err := service.ValidateCustomCode(code)
		if code == "favicon.ico" {
			if !errors.Is(err, service.ErrInvalidCustomCode) {
				t.Errorf("expected ErrInvalidCustomCode for %q, got: %v", code, err)
			}
			continue
		}
		if !errors.Is(err, service.ErrReservedCode) {
			t.Errorf("expected ErrReservedCode for %q, got: %v", code, err)
		}
	}

	invalid := []string{"ab", "has space", "bad/slash", "a@b", "this-alias-is-far-too-long-to-be-allowed-here"}
	for _, code := range invalid {
		if err := service.ValidateCustomCode(code); !errors.Is(err, service.ErrInvalidCustomCode) {
			t.Errorf("expected ErrInvalidCustomCode for %q, got: %v", code, err)
		}
	}
}
