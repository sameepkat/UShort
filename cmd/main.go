package main

import (
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/sameepkat/ushort/internal/api/routes"
	"github.com/sameepkat/ushort/internal/database"
	"github.com/sameepkat/ushort/internal/service"
	"github.com/sameepkat/ushort/internal/utils"
)

func main() {
	ginMode := getEnv("GIN_MODE", gin.ReleaseMode)
	gin.SetMode(ginMode)

	if err := utils.ValidateJWTConfig(ginMode == gin.ReleaseMode); err != nil {
		log.Fatal(err)
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("Database URL not set")
	}

	u, err := url.Parse(databaseURL)
	if err != nil {
		log.Fatalf("Invalid DATABASE_URL: %v", err)
	}
	userInfo := u.User
	password, _ := userInfo.Password()

	config := database.Config{
		Host:     u.Hostname(),
		Port:     u.Port(),
		User:     userInfo.Username(),
		Password: password,
		DBName:   strings.TrimPrefix(u.Path, "/"),
		SSLMode:  u.Query().Get("sslmode"),
	}
	redisURL := getEnv("REDIS_URL", "redis://localhost:6379/0")
	db, err := database.NewDB(config)
	if err != nil {
		log.Fatal(err)
	}
	urlService, err := service.NewURLService(db, redisURL)
	if err != nil {
		log.Fatal(err)
	}
	defer urlService.Close()

	userService := service.NewUserService(db)

	corsOrigins := parseCSVEnv("CORS_ALLOWED_ORIGINS", []string{
		"http://localhost:5173",
		"https://ushortlink.netlify.app",
	})

	router := gin.Default()
	router.Use(cors.New(cors.Config{
		AllowOrigins:     corsOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	root := router.Group("/")
	{
		routes.SetupRoutes(root, urlService, userService)
	}

	port := getEnv("PORT", "8080")
	router.Run(":" + port)
}

func parseCSVEnv(key string, fallback []string) []string {
	raw, exists := os.LookupEnv(key)
	if !exists || strings.TrimSpace(raw) == "" {
		return fallback
	}
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimRight(strings.TrimSpace(p), "/")
		if trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	if len(origins) == 0 {
		return fallback
	}
	return origins
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}
