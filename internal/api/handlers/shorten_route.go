package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sameepkat/ushort/internal/models"
	"github.com/sameepkat/ushort/internal/service"
)

type ShortenRequest struct {
	URL        string    `json:"url" binding:"required"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
	CustomCode string    `json:"custom_code,omitempty"`
}

type ShortenResponse struct {
	ID          uint64     `json:"id"`
	ShortCode   string     `json:"short_code"`
	ShortURL    string     `json:"short_url"`
	OriginalURL string     `json:"original_url"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	ClickCount  int64      `json:"click_count"`
}

func requestScheme(c *gin.Context) string {
	if proto := c.GetHeader("X-Forwarded-Proto"); proto != "" {
		return proto
	}
	if c.Request.TLS != nil {
		return "https"
	}
	return "http"
}

func toShortenResponse(c *gin.Context, url *models.URL) ShortenResponse {
	resp := ShortenResponse{
		ID:          url.ID,
		ShortCode:   url.ShortCode,
		ShortURL:    fmt.Sprintf("%s://%s/%s", requestScheme(c), c.Request.Host, url.ShortCode),
		OriginalURL: url.OriginalURL,
		CreatedAt:   url.CreatedAt,
		ClickCount:  url.ClickCount,
	}
	if !url.ExpiresAt.IsZero() {
		exp := url.ExpiresAt
		resp.ExpiresAt = &exp
	}
	return resp
}

func Shorten(urlService *service.URLService) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, exists := c.Get("sanitizedURL")
		if !exists {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		userIdValue, exists := c.Get("UserID")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}

		userId := uint64(userIdValue.(uint))

		req, ok := raw.(ShortenRequest)
		if !ok {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid request type"})
			return
		}

		url, err := urlService.CreateShortURL(c.Request.Context(), req.URL, &userId, req.CustomCode, req.ExpiresAt)
		if err != nil {
			switch {
			case errors.Is(err, service.ErrCustomCodeTaken):
				c.JSON(http.StatusConflict, gin.H{"error": "Custom alias is already in use"})
			case errors.Is(err, service.ErrReservedCode):
				c.JSON(http.StatusBadRequest, gin.H{"error": "That custom alias is reserved"})
			case errors.Is(err, service.ErrInvalidCustomCode):
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			case errors.Is(err, service.ErrRateLimitExceeded):
				c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
			case errors.Is(err, service.ErrInvalidURL):
				c.JSON(http.StatusBadRequest, gin.H{"error": "Please provide a valid http:// or https:// URL"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create short URL"})
			}
			return
		}

		c.JSON(http.StatusOK, toShortenResponse(c, url))
	}
}
