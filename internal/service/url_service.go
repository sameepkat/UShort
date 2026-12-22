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

type DailyClick struct {
	Date   string `json:"date"`
	Clicks int64  `json:"clicks"`
}

type ReferrerStat struct {
	Referrer string `json:"referrer"`
	Clicks   int64  `json:"clicks"`
}

type URLAnalytics struct {
	URLID        uint64         `json:"url_id"`
	ShortCode    string         `json:"short_code"`
	Days         int            `json:"days"`
	TotalClicks  int64          `json:"total_clicks"`
	WindowClicks int64          `json:"window_clicks"`
	Daily        []DailyClick   `json:"daily"`
	Referrers    []ReferrerStat `json:"referrers"`
}

func sanitizeReferrer(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "Direct"
	}
	parsed, err := neturl.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "Direct"
	}
	return strings.ToLower(parsed.Host)
}

func (s *URLService) RecordClick(urlID uint64, referrer string) {
	click := &models.Click{
		URLID:     urlID,
		ClickedAt: time.Now().UTC(),
		Referrer:  sanitizeReferrer(referrer),
	}
	if err := s.db.Create(click).Error; err != nil {
		log.Printf("Failed to record click event for url %d: %v", urlID, err)
	}
}

func (s *URLService) GetUserURLs(userID uint64) ([]models.URL, error) {
	var urls []models.URL
	if err := s.db.Where("user_id = ?", userID).Order("created_at DESC").Find(&urls).Error; err != nil {
		return nil, err
	}
	return urls, nil
}

func (s *URLService) GetUserURLsPaginated(userID uint64, query string, limit, offset int) ([]models.URL, int64, error) {
	tx := s.db.Model(&models.URL{}).Where("user_id = ?", userID)
	q := strings.TrimSpace(query)
	if q != "" {
		pattern := "%" + q + "%"
		tx = tx.Where("short_code ILIKE ? OR original_url ILIKE ?", pattern, pattern)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if limit > 0 {
		tx = tx.Limit(limit)
	}
	if offset > 0 {
		tx = tx.Offset(offset)
	}

	var urls []models.URL
	if err := tx.Order("created_at DESC").Find(&urls).Error; err != nil {
		return nil, 0, err
	}
	return urls, total, nil
}

func (s *URLService) GetURLAnalytics(id uint64, userID uint64, days int) (*URLAnalytics, error) {
	if days != 7 && days != 30 {
		days = 7
	}

	var url models.URL
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&url).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrURLNotFound
		}
		return nil, err
	}

	now := time.Now().UTC()
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))

	var clicks []models.Click
	if err := s.db.Where("url_id = ? AND clicked_at >= ?", id, startDay).Find(&clicks).Error; err != nil {
		return nil, err
	}

	dayCounts := make(map[string]int64, days)
	refCounts := make(map[string]int64)
	for _, click := range clicks {
		dayKey := click.ClickedAt.UTC().Format("2006-01-02")
		dayCounts[dayKey]++
		ref := click.Referrer
		if ref == "" {
			ref = "Direct"
		}
		refCounts[ref]++
	}

	daily := make([]DailyClick, 0, days)
	for i := 0; i < days; i++ {
		day := startDay.AddDate(0, 0, i).Format("2006-01-02")
		daily = append(daily, DailyClick{
			Date:   day,
			Clicks: dayCounts[day],
		})
	}

	referrers := make([]ReferrerStat, 0, len(refCounts))
	for ref, count := range refCounts {
		referrers = append(referrers, ReferrerStat{Referrer: ref, Clicks: count})
	}
	// Sort referrers descending by clicks, then alphabetically
	for i := 0; i < len(referrers); i++ {
		for j := i + 1; j < len(referrers); j++ {
			if referrers[j].Clicks > referrers[i].Clicks ||
				(referrers[j].Clicks == referrers[i].Clicks && referrers[j].Referrer < referrers[i].Referrer) {
				referrers[i], referrers[j] = referrers[j], referrers[i]
			}
		}
	}
	if len(referrers) > 5 {
		referrers = referrers[:5]
	}

	return &URLAnalytics{
		URLID:        url.ID,
		ShortCode:    url.ShortCode,
		Days:         days,
		TotalClicks:  url.ClickCount,
		WindowClicks: int64(len(clicks)),
		Daily:        daily,
		Referrers:    referrers,
	}, nil
}

func (s *URLService) DeleteURL(ctx context.Context, id uint64, userID uint64) error {
	var url models.URL
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&url).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrURLNotFound
		}
		return err
	}

	if err := s.db.Where("url_id = ?", url.ID).Delete(&models.Click{}).Error; err != nil {
		log.Printf("Failed to delete clicks for url %d: %v", url.ID, err)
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
