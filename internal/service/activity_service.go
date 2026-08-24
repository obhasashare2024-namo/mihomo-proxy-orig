package service

import (
	"context"
	"crypto/sha1"
	"fmt"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
)

type ActivityStore interface {
	ListActivityLogs(ctx context.Context, limit int) ([]domain.ActivityLog, error)
	CreateActivityLog(ctx context.Context, item domain.ActivityLog) error
}

type ActivityService struct {
	store ActivityStore
}

func NewActivityService(store ActivityStore) *ActivityService {
	return &ActivityService{store: store}
}

func (s *ActivityService) List(ctx context.Context, limit int) ([]domain.ActivityLog, error) {
	if limit <= 0 {
		limit = 8
	}
	if limit > 50 {
		limit = 50
	}
	return s.store.ListActivityLogs(ctx, limit)
}

func (s *ActivityService) Record(ctx context.Context, title, detail, tone string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}

	detail = strings.TrimSpace(detail)
	tone = strings.TrimSpace(tone)
	if tone == "" {
		tone = "muted"
	}

	now := time.Now().UTC()
	rawID := fmt.Sprintf("%s|%s|%s|%s", title, detail, tone, now.Format(time.RFC3339Nano))
	sum := sha1.Sum([]byte(rawID))

	return s.store.CreateActivityLog(ctx, domain.ActivityLog{
		ID:        fmt.Sprintf("act_%x", sum[:8]),
		Title:     title,
		Detail:    detail,
		Tone:      tone,
		CreatedAt: now,
	})
}
