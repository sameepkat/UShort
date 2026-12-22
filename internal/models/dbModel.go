package models

import (
	"time"
)

type URL struct {
	ID          uint64    `json:"id" gorm:"primaryKey"`
	ShortCode   string    `json:"short_code" gorm:"uniqueIndex;not null"`
	OriginalURL string    `json:"original_url" gorm:"not null"`
	UserID      *uint64   `json:"user_id" gorm:"index"`
	CreatedAt   time.Time `json:"created_at" gorm:"not null"`
	ExpiresAt   time.Time `json:"expires_at"`
	ClickCount  int64     `json:"click_count" gorm:"not null;default:0"`
}

type Click struct {
	ID        uint64    `json:"id" gorm:"primaryKey"`
	URLID     uint64    `json:"url_id" gorm:"index;not null"`
	ClickedAt time.Time `json:"clicked_at" gorm:"index;not null"`
	Referrer  string    `json:"referrer" gorm:"type:text"`
}
