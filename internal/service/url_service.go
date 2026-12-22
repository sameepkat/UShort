package service

import (
	"context"
	"errors"
	"log"
	neturl "net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sameepkat/ushort/internal/cache"
	"github.com/sameepkat/ushort/internal/encoding"
	"github.com/sameepkat/ushort/internal/models"
	"github.com/sameepkat/ushort/internal/ratelimit"
	"gorm.io/gorm"
)

var (
	ErrURLNotFound       = errors.New("URL not found")
	ErrInvalidURL        = errors.New("invalid URL")
	ErrInvalidCustomCode = errors.New("custom code must be 3-40 characters using letters, numbers, hyphens, or underscores")
	ErrReservedCode      = errors.New("custom code is reserved")
	ErrCustomCodeTaken   = errors.New("custom code already in use")
	ErrRateLimitExceeded = errors.New("rate limit exceeded, please try again shortly")

	customCodePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,40}$`)
	reservedCodes     = map[string]struct{}{
		"login":       {},
		"signup":      {},
		"register":    {},
		"logout":      {},
		"shorten":     {},
		"continue":    {},
		"urls":        {},
		"api":         {},
		"health":      {},
		"dashboard":   {},
		"favicon.ico": {},
	}
)

// ValidateOriginalURL verifies the destination URL uses http or https with a non-empty host.
func ValidateOriginalURL(raw string) error {
	parsed, err := neturl.ParseRequestURI(raw)
	if err != nil {
		return ErrInvalidURL
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ErrInvalidURL
	}
	if parsed.Host == "" {
		return ErrInvalidURL
	}
	return nil
}

// ValidateCustomCode checks format and prevents shadowing application routes.
func ValidateCustomCode(code string) error {
	if !customCodePattern.MatchString(code) {
		return ErrInvalidCustomCode
	}
	if _, reserved := reservedCodes[strings.ToLower(code)]; reserved {
		return ErrReservedCode
	}
	return nil
}

type URLService struct {
	db          *gorm.DB
	cache       *cache.Cache
	rateLimiter *ratelimit.RateLimiter
	mu          sync.Mutex
}

func NewURLService(db *gorm.DB, redisURL string) (*URLService, error) {
	cache, err := cache.NewCache(redisURL)
	if err != nil {
		return nil, err
	}

	rateLimiter := ratelimit.NewRateLimiter(5, time.Second)

	return &URLService{
		db:          db,
		cache:       cache,
		rateLimiter: rateLimiter,
	}, nil
}

func (s *URLService) CreateShortURL(ctx context.Context, originalURL string, userID *uint64, customCode string, expiresAt time.Time) (*models.URL, error) {
	if !s.rateLimiter.Allow(userID) {
		return nil, ErrRateLimitExceeded
	}

	if err := ValidateOriginalURL(originalURL); err != nil {
		return nil, err
	}

	customCode = strings.TrimSpace(customCode)
	if customCode != "" {
		if err := ValidateCustomCode(customCode); err != nil {
			return nil, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if customCode != "" {
		var existingURL models.URL
		if err := s.db.Where("short_code = ?", customCode).First(&existingURL).Error; err == nil {
			return nil, ErrCustomCodeTaken
		}
	}

	tx := s.db.Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}

	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	url := &models.URL{
		OriginalURL: originalURL,
		UserID:      userID,
		CreatedAt:   time.Now(),
	}

	if !expiresAt.IsZero() {
		url.ExpiresAt = expiresAt
	}

	if err := tx.Create(url).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	if customCode != "" {
		url.ShortCode = customCode
	} else {
		url.ShortCode = encoding.Encode(url.ID)
	}

	if err := tx.Save(url).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	if err := tx.Commit().Error; err != nil {
		return nil, err
	}

	if err := s.cache.Set(ctx, url.ShortCode, url, 1*time.Hour); err != nil {
		log.Printf("Failed to cache new URL: %v", err)
	}

	return url, nil
}

func (s *URLService) GetOriginalURL(ctx context.Context, shortCode string) (*models.URL, error) {
	if cached, err := s.cache.Get(ctx, shortCode); err != nil {
		log.Printf("Cache read failed for %s: %v", shortCode, err)
	} else if cached != nil {
		if !cached.ExpiresAt.IsZero() && cached.ExpiresAt.Before(time.Now()) {
			_ = s.cache.Delete(ctx, shortCode)
			return nil, ErrURLNotFound
		}
		if err := s.db.Model(&models.URL{}).Where("id = ?", cached.ID).UpdateColumn("click_count", gorm.Expr("click_count + ?", 1)).Error; err != nil {
			log.Printf("Failed to increment click count for %s: %v", shortCode, err)
		}
		return cached, nil
	}

	var url models.URL
	if err := s.db.Where("short_code = ?", shortCode).First(&url).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrURLNotFound
		}
		return nil, err
	}

	if !url.ExpiresAt.IsZero() && url.ExpiresAt.Before(time.Now()) {
		return nil, ErrURLNotFound
	}

	if err := s.db.Model(&url).UpdateColumn("click_count", gorm.Expr("click_count + ?", 1)).Error; err != nil {
		log.Printf("Failed to increment click count for %s: %v", shortCode, err)
	} else {
		url.ClickCount++
	}

	if err := s.cache.Set(ctx, shortCode, &url, 1*time.Hour); err != nil {
		log.Printf("Failed to cache URL: %v", err)
	}

	return &url, nil
}

func (s *URLService) GetUserURLs(userID uint64) ([]models.URL, error) {
	var urls []models.URL
	if err := s.db.Where("user_id = ?", userID).Order("created_at DESC").Find(&urls).Error; err != nil {
		return nil, err
	}
	return urls, nil
}

func (s *URLService) DeleteURL(ctx context.Context, id uint64, userID uint64) error {
	var url models.URL
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&url).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrURLNotFound
		}
		return err
	}

	if err := s.db.Delete(&url).Error; err != nil {
		return err
	}

	if err := s.cache.Delete(ctx, url.ShortCode); err != nil {
		log.Printf("Failed to delete URL from cache: %v", err)
	}

	return nil
}

func (s *URLService) UpdateURL(ctx context.Context, id uint64, userID uint64, originalURL *string, customCode *string, expiresAt *time.Time, clearExpiry bool) (*models.URL, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var url models.URL
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&url).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrURLNotFound
		}
		return nil, err
	}

	oldShortCode := url.ShortCode

	if originalURL != nil {
		trimmed := strings.TrimSpace(*originalURL)
		if err := ValidateOriginalURL(trimmed); err != nil {
			return nil, err
		}
		url.OriginalURL = trimmed
	}

	if customCode != nil {
		trimmedCode := strings.TrimSpace(*customCode)
		if trimmedCode != "" && trimmedCode != url.ShortCode {
			if err := ValidateCustomCode(trimmedCode); err != nil {
				return nil, err
			}
			var existing models.URL
			if err := s.db.Where("short_code = ? AND id <> ?", trimmedCode, url.ID).First(&existing).Error; err == nil {
				return nil, ErrCustomCodeTaken
			}
			url.ShortCode = trimmedCode
		}
	}

	if clearExpiry {
		url.ExpiresAt = time.Time{}
	} else if expiresAt != nil {
		url.ExpiresAt = *expiresAt
	}

	if err := s.db.Save(&url).Error; err != nil {
		return nil, err
	}

	if oldShortCode != url.ShortCode {
		if err := s.cache.Delete(ctx, oldShortCode); err != nil {
			log.Printf("Failed to evict old short code %s from cache: %v", oldShortCode, err)
		}
	}
	if err := s.cache.Set(ctx, url.ShortCode, &url, 1*time.Hour); err != nil {
		log.Printf("Failed to refresh URL cache for %s: %v", url.ShortCode, err)
	}

	return &url, nil
}

func (s *URLService) HealthCheck(ctx context.Context) error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return err
	}
	if err := s.cache.Ping(ctx); err != nil {
		return err
	}
	return nil
}

func (s *URLService) Close() error {
	return s.cache.Close()
}
