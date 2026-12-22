package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sameepkat/ushort/internal/service"
)

type UpdateURLRequest struct {
	URL         *string    `json:"url"`
	CustomCode  *string    `json:"custom_code"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ClearExpiry bool       `json:"clear_expiry"`
}

func GetUserURLs(urlService *service.URLService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userIdValue, exists := c.Get("UserID")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}

		limit := 0
		if raw := c.Query("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 200 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be between 1 and 200"})
				return
			}
			limit = parsed
		}

		offset := 0
		if raw := c.Query("offset"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "offset must be 0 or greater"})
				return
			}
			offset = parsed
		}

		query := c.Query("q")
		userId := uint64(userIdValue.(uint))
		urls, total, err := urlService.GetUserURLsPaginated(userId, query, limit, offset)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load URLs"})
			return
		}

		items := make([]ShortenResponse, 0, len(urls))
		for i := range urls {
			items = append(items, toShortenResponse(c, &urls[i]))
		}

		c.JSON(http.StatusOK, gin.H{
			"urls":   items,
			"total":  total,
			"limit":  limit,
			"offset": offset,
		})
	}
}

func GetURLAnalytics(urlService *service.URLService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userIdValue, exists := c.Get("UserID")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}

		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL ID"})
			return
		}

		days := 7
		if raw := c.Query("days"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || (parsed != 7 && parsed != 30) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "days must be 7 or 30"})
				return
			}
			days = parsed
		}

		userId := uint64(userIdValue.(uint))
		analytics, err := urlService.GetURLAnalytics(id, userId, days)
		if err != nil {
			if errors.Is(err, service.ErrURLNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": "URL not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load analytics"})
			return
		}

		c.JSON(http.StatusOK, analytics)
	}
}

func UpdateURL(urlService *service.URLService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userIdValue, exists := c.Get("UserID")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}

		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL ID"})
			return
		}

		var req UpdateURLRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		userId := uint64(userIdValue.(uint))
		updated, err := urlService.UpdateURL(
			c.Request.Context(),
			id,
			userId,
			req.URL,
			req.CustomCode,
			req.ExpiresAt,
			req.ClearExpiry,
		)
		if err != nil {
			switch {
			case errors.Is(err, service.ErrURLNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "URL not found"})
			case errors.Is(err, service.ErrCustomCodeTaken):
				c.JSON(http.StatusConflict, gin.H{"error": "Custom alias is already in use"})
			case errors.Is(err, service.ErrReservedCode):
				c.JSON(http.StatusBadRequest, gin.H{"error": "That custom alias is reserved"})
			case errors.Is(err, service.ErrInvalidCustomCode):
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			case errors.Is(err, service.ErrInvalidURL):
				c.JSON(http.StatusBadRequest, gin.H{"error": "Please provide a valid http:// or https:// URL"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update URL"})
			}
			return
		}

		c.JSON(http.StatusOK, toShortenResponse(c, updated))
	}
}

func DeleteURL(urlService *service.URLService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userIdValue, exists := c.Get("UserID")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}

		idParam := c.Param("id")
		id, err := strconv.ParseUint(idParam, 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL ID"})
			return
		}

		userId := uint64(userIdValue.(uint))
		if err := urlService.DeleteURL(c.Request.Context(), id, userId); err != nil {
			if errors.Is(err, service.ErrURLNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": "URL not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete URL"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "deleted"})
	}
}

func HealthCheck(urlService *service.URLService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := urlService.HealthCheck(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
