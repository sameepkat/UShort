package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sameepkat/ushort/internal/ratelimit"
)

func RateLimitByIP(limiter *ratelimit.RateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "ip:" + c.ClientIP()
		if !limiter.AllowKey(key) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many requests. Please wait a moment and try again."})
			c.Abort()
			return
		}
		c.Next()
	}
}
