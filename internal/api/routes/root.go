package routes

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sameepkat/ushort/internal/api/handlers"
	"github.com/sameepkat/ushort/internal/api/middleware"
	"github.com/sameepkat/ushort/internal/ratelimit"
	"github.com/sameepkat/ushort/internal/service"
)

func SetupRoutes(c *gin.RouterGroup, urlService *service.URLService, userService *service.UserService) {
	// Allow 10 auth attempts bursting per IP, refilling 1 token every 6 seconds.
	authLimiter := ratelimit.NewRateLimiter(10, 6*time.Second)

	c.GET("/health", handlers.HealthCheck(urlService))
	c.POST("/shorten", middleware.IsAuthorized, middleware.UrlSanitizer, handlers.Shorten(urlService))
	c.GET("/urls", middleware.IsAuthorized, handlers.GetUserURLs(urlService))
	c.GET("/urls/:id/analytics", middleware.IsAuthorized, handlers.GetURLAnalytics(urlService))
	c.PATCH("/urls/:id", middleware.IsAuthorized, handlers.UpdateURL(urlService))
	c.DELETE("/urls/:id", middleware.IsAuthorized, handlers.DeleteURL(urlService))
	c.GET("/continue", handlers.Continue)
	c.POST("/login", middleware.RateLimitByIP(authLimiter), handlers.LoginHandler(userService))
	c.POST("/register", middleware.RateLimitByIP(authLimiter), handlers.SignupHandler(userService))
	c.POST("/logout", handlers.LogoutHandler)
	c.GET("/favicon.ico", func(c *gin.Context) { c.Status(304) })
	c.GET("/:short_url", handlers.GetURL(urlService))
}
