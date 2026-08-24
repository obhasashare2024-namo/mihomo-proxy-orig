package service

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
)

var ErrSubscriptionNotFound = errors.New("subscription not found")
var ErrSystemSubscription = errors.New("system subscription is read-only")

type SubscriptionListFilter struct {
	Keyword string
	Enabled *bool
}

type SubscriptionStore interface {
	ListSubscriptions(ctx context.Context, filter SubscriptionListFilter) ([]domain.Subscription, error)
	CreateSubscription(ctx context.Context, sub domain.Subscription) error
	GetSubscription(ctx context.Context, id string) (*domain.Subscription, error)
	SetSubscriptionEnabled(ctx context.Context, id string, enabled bool) error
	DeleteSubscription(ctx context.Context, id string) error
	DeleteNodesBySubscription(ctx context.Context, id string) (int, error)
	MarkSubscriptionImported(ctx context.Context, id string, importedAt time.Time) error
}

type NodeImporter interface {
	Import(ctx context.Context, req ImportRequest) ([]domain.Node, error)
}

type SubscriptionService struct {
	store    SubscriptionStore
	importer NodeImporter
}

func NewSubscriptionService(store SubscriptionStore, importer NodeImporter) *SubscriptionService {
	return &SubscriptionService{store: store, importer: importer}
}

type CreateSubscriptionRequest struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	PortStart int    `json:"portStart"`
	PortEnd   int    `json:"portEnd"`
}

func (s *SubscriptionService) List(ctx context.Context, filter SubscriptionListFilter) ([]domain.Subscription, error) {
	return s.store.ListSubscriptions(ctx, filter)
}

func (s *SubscriptionService) Get(ctx context.Context, id string) (*domain.Subscription, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("id is required")
	}
	return s.store.GetSubscription(ctx, id)
}

func (s *SubscriptionService) Create(ctx context.Context, req CreateSubscriptionRequest) (*domain.Subscription, error) {
	name := strings.TrimSpace(req.Name)
	url := strings.TrimSpace(req.URL)
	if name == "" {
		return nil, errors.New("name is required")
	}
	if url == "" {
		return nil, errors.New("url is required")
	}

	portStart := req.PortStart
	portEnd := req.PortEnd
	if !(portStart == 0 && portEnd == 0) && portStart >= portEnd {
		return nil, errors.New("invalid port range")
	}

	now := time.Now().UTC()
	rawID := fmt.Sprintf("%s|%s|%s", name, url, now.Format(time.RFC3339Nano))
	h := sha1.Sum([]byte(rawID))

	sub := domain.Subscription{
		ID:        fmt.Sprintf("sub_%x", h[:8]),
		Name:      name,
		URL:       url,
		Enabled:   req.Enabled,
		PortStart: portStart,
		PortEnd:   portEnd,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateSubscription(ctx, sub); err != nil {
		return nil, err
	}
	return &sub, nil
}

func (s *SubscriptionService) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("id is required")
	}
	if id == ManualSubscriptionID {
		return ErrSystemSubscription
	}
	return s.store.SetSubscriptionEnabled(ctx, id, enabled)
}

func (s *SubscriptionService) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("id is required")
	}
	if id == ManualSubscriptionID {
		return ErrSystemSubscription
	}
	return s.store.DeleteSubscription(ctx, id)
}

func (s *SubscriptionService) DeleteImportedNodes(ctx context.Context, id string) (int, error) {
	if strings.TrimSpace(id) == "" {
		return 0, errors.New("id is required")
	}
	sub, err := s.store.GetSubscription(ctx, id)
	if err != nil {
		return 0, err
	}
	if sub == nil {
		return 0, ErrSubscriptionNotFound
	}
	return s.store.DeleteNodesBySubscription(ctx, id)
}

func (s *SubscriptionService) Import(ctx context.Context, id string) ([]domain.Node, error) {
	sub, err := s.store.GetSubscription(ctx, id)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return nil, ErrSubscriptionNotFound
	}
	if sub.ID == ManualSubscriptionID {
		return nil, ErrSystemSubscription
	}

	nodes, err := s.importer.Import(ctx, ImportRequest{
		SubscriptionURL: sub.URL,
		SourceSubscriptionID: sub.ID,
		PortStart:       sub.PortStart,
		PortEnd:         sub.PortEnd,
	})
	if err != nil {
		return nil, err
	}
	if err := s.store.MarkSubscriptionImported(ctx, id, time.Now().UTC()); err != nil {
		return nil, err
	}
	return nodes, nil
}
