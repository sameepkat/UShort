package handlers

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/sameepkat/ushort/internal/models"
	"github.com/sameepkat/ushort/internal/service"
	"github.com/sameepkat/ushort/internal/utils"
)

const tokenCookieTTL = 24 * time.Hour

func cookieSettings() (secure bool, sameSite http.SameSite) {
	secure = strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true")
	switch strings.ToLower(os.Getenv("COOKIE_SAMESITE")) {
	case "none":
		sameSite = http.SameSiteNoneMode
	case "strict":
		sameSite = http.SameSiteStrictMode
	default:
		sameSite = http.SameSiteLaxMode
	}
	return secure, sameSite
}

func setAuthCookie(c *gin.Context, value string, maxAge int) {
	secure, sameSite := cookieSettings()
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "token",
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
}

func LoginHandler(userService *service.UserService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}

		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		user, err := userService.Authenticate(c, input.Email, input.Password)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}

		now := time.Now()
		expirationTime := now.Add(tokenCookieTTL)
		claims := models.Claims{
			UserID: user.ID,
			Name:   user.Name,
			Email:  user.Email,
			Role:   user.Role,
			RegisteredClaims: jwt.RegisteredClaims{
				ExpiresAt: jwt.NewNumericDate(expirationTime),
				IssuedAt:  jwt.NewNumericDate(now),
				Subject:   user.Email,
			},
		}

		token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		tokenString, err := token.SignedString(utils.GetJWTKey())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not generate session token"})
			return
		}

		setAuthCookie(c, tokenString, int(tokenCookieTTL.Seconds()))
		c.JSON(http.StatusOK, gin.H{
			"message": "user logged in",
			"user": gin.H{
				"name":  user.Name,
				"email": user.Email,
				"role":  user.Role,
			},
		})
	}
}

func SignupHandler(userService *service.UserService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			Name     string `json:"name"`
			Email    string `json:"email"`
			Password string `json:"password"`
		}

		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		email := strings.TrimSpace(input.Email)
		if email == "" || !strings.Contains(email, "@") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Please provide a valid email address"})
			return
		}
		if len(input.Password) < 8 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password must be at least 8 characters"})
			return
		}

		_, err := userService.CreateUser(c, input.Name, email, input.Password)
		if err != nil {
			if errors.Is(err, service.ErrEmailExists) {
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusCreated, gin.H{"message": "user created"})
	}
}

func LogoutHandler(c *gin.Context) {
	setAuthCookie(c, "", -1)
	c.JSON(http.StatusOK, gin.H{"message": "logged out"})
}

func Continue(c *gin.Context) {
	cookie, err := c.Cookie("token")
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	claims, err := utils.ParseToken(cookie)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	if claims.Role != "user" && claims.Role != "admin" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"user": gin.H{
			"name":  claims.Name,
			"email": claims.Email,
			"role":  claims.Role,
		},
	})
}
