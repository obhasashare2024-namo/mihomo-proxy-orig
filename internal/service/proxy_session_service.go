package service

import (
	"context"
	"crypto/sha1"
	"fmt"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
)

type ProxySessionStore interface {
	CreateProxySession(ctx context.Context, item domain.ProxySession) error
	ListProxySessions(ctx context.Context, filter ProxySessionListFilter) ([]domain.ProxySession, int, error)
	ListNodeUsageStats(ctx context.Context, filter NodeUsageFilter) ([]domain.NodeUsageStat, int, error)
}

type ProxySessionService struct {
	store ProxySessionStore
}

func NewProxySessionService(store ProxySessionStore) *ProxySessionService {
	return &ProxySessionService{store: store}
}

type ProxySessionRecord struct {
	NodeID        string
	NodeName      string
	NodePort      int
	RoutePort     int
	NodeGroupID   int
	NodeGroupName string
	NodeGroupStrategy string
	ClientKey     string
	Protocol      string
	TargetHost    string
	TargetPort    int
	Method        string
	Status        string
	StatusCode    *int
	DurationMS    int
	RequestBytes  int64
	ResponseBytes int64
	TotalBytes    int64
	Error         string
	CreatedAt     time.Time
	EndedAt       time.Time
}

type ProxySessionListFilter struct {
	NodeID   string
	Protocol string
	Status   string
	Target   string
	StartAt  *time.Time
	EndAt    *time.Time
	Page     int
	PageSize int
}

type NodeUsageFilter struct {
	Keyword        string
	SubscriptionID string
	Days           int
	StartAt        *time.Time
	EndAt          *time.Time
	Page           int
	PageSize       int
}

func (s *ProxySessionService) Record(ctx context.Context, record ProxySessionRecord) error {
	if s == nil || s.store == nil {
		return nil
	}

	record.Protocol = strings.TrimSpace(record.Protocol)
	if record.Protocol == "" {
		record.Protocol = "unknown"
	}
	record.Status = strings.TrimSpace(record.Status)
	if record.Status == "" {
		record.Status = "unknown"
	}
	record.TargetHost = strings.TrimSpace(record.TargetHost)
	record.Method = strings.TrimSpace(record.Method)
	record.Error = strings.TrimSpace(record.Error)
	if record.TotalBytes == 0 {
		record.TotalBytes = record.RequestBytes + record.ResponseBytes
	}

	createdAt := record.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	endedAt := record.EndedAt.UTC()
	if endedAt.IsZero() {
		endedAt = createdAt
	}

	rawID := fmt.Sprintf(
		"%s|%s|%d|%s|%s|%s",
		record.NodeID,
		record.Protocol,
		record.NodePort,
		record.TargetHost,
		record.Method,
		createdAt.Format(time.RFC3339Nano),
	)
	sum := sha1.Sum([]byte(rawID))

	return s.store.CreateProxySession(ctx, domain.ProxySession{
		ID:            fmt.Sprintf("ps_%x", sum[:8]),
		NodeID:        record.NodeID,
		NodeName:      record.NodeName,
		NodePort:      record.NodePort,
		RoutePort:     record.RoutePort,
		NodeGroupID:   record.NodeGroupID,
		NodeGroupName: record.NodeGroupName,
		NodeGroupStrategy: record.NodeGroupStrategy,
		ClientKey:     record.ClientKey,
		Protocol:      record.Protocol,
		TargetHost:    record.TargetHost,
		TargetPort:    record.TargetPort,
		Method:        record.Method,
		Status:        record.Status,
		StatusCode:    record.StatusCode,
		DurationMS:    record.DurationMS,
		RequestBytes:  record.RequestBytes,
		ResponseBytes: record.ResponseBytes,
		TotalBytes:    record.TotalBytes,
		Error:         record.Error,
		CreatedAt:     createdAt,
		EndedAt:       &endedAt,
	})
}

func (s *ProxySessionService) List(ctx context.Context, filter ProxySessionListFilter) ([]domain.ProxySession, int, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 200 {
		filter.PageSize = 200
	}
	if filter.StartAt != nil && filter.EndAt != nil && filter.StartAt.After(*filter.EndAt) {
		filter.StartAt, filter.EndAt = filter.EndAt, filter.StartAt
	}
	return s.store.ListProxySessions(ctx, filter)
}

func (s *ProxySessionService) Usage(ctx context.Context, filter NodeUsageFilter) ([]domain.NodeUsageStat, int, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 200 {
		filter.PageSize = 200
	}
	if filter.Days < 0 {
		filter.Days = 0
	}
	if filter.StartAt != nil && filter.EndAt != nil && filter.StartAt.After(*filter.EndAt) {
		filter.StartAt, filter.EndAt = filter.EndAt, filter.StartAt
	}
	return s.store.ListNodeUsageStats(ctx, filter)
}
