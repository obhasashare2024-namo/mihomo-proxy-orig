package service

import (
	"context"
	"strconv"
	"sync"
	"time"

	"mihomo-proxy/internal/domain"
)

type NodeCheckScheduler struct {
	nodes      *NodeService
	settings   *SettingsService
	activities *ActivityService

	stopCh  chan struct{}
	wakeCh  chan struct{}
	doneCh  chan struct{}
	started sync.Once
	stopped sync.Once

	runMu    sync.Mutex
	statusMu sync.RWMutex
	status   NodeCheckTaskStatus
}

func NewNodeCheckScheduler(nodes *NodeService, settings *SettingsService, activities *ActivityService) *NodeCheckScheduler {
	return &NodeCheckScheduler{
		nodes:      nodes,
		settings:   settings,
		activities: activities,
		stopCh:     make(chan struct{}),
		wakeCh:     make(chan struct{}, 1),
		doneCh:     make(chan struct{}),
	}
}

func (s *NodeCheckScheduler) Start() {
	if s == nil {
		return
	}
	s.started.Do(func() {
		go s.loop()
	})
}

func (s *NodeCheckScheduler) Shutdown(context.Context) error {
	if s == nil {
		return nil
	}
	s.stopped.Do(func() {
		close(s.stopCh)
		<-s.doneCh
	})
	return nil
}

func (s *NodeCheckScheduler) NotifySettingsChanged() {
	if s == nil {
		return
	}
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *NodeCheckScheduler) Status() NodeCheckTaskStatus {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	return s.status
}

func (s *NodeCheckScheduler) RunNow(ctx context.Context) (NodeCheckTaskStatus, error) {
	settings, err := s.settings.ApplyNodeCheckSettings(ctx)
	if err != nil {
		return NodeCheckTaskStatus{}, err
	}
	stats, err := s.runOnce(ctx, settings, false)
	if err != nil {
		return stats, err
	}
	return stats, nil
}

func (s *NodeCheckScheduler) loop() {
	defer close(s.doneCh)
	for {
		settings, err := s.settings.ApplyNodeCheckSettings(context.Background())
		if err != nil {
			s.updateStatus(func(status *NodeCheckTaskStatus) {
				status.LastError = err.Error()
			})
			settings = s.settings.defaults
		}

		if !settings.Enabled {
			s.updateStatus(func(status *NodeCheckTaskStatus) {
				status.NextScheduledAt = nil
			})
			select {
			case <-s.stopCh:
				return
			case <-s.wakeCh:
				continue
			}
		}

		nextRunAt := time.Now().UTC().Add(time.Duration(settings.IntervalMin) * time.Minute)
		s.updateStatus(func(status *NodeCheckTaskStatus) {
			status.NextScheduledAt = &nextRunAt
		})

		timer := time.NewTimer(time.Until(nextRunAt))
		select {
		case <-s.stopCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-s.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			continue
		case <-timer.C:
			s.updateStatus(func(status *NodeCheckTaskStatus) {
				status.NextScheduledAt = nil
			})
			_, _ = s.runOnce(context.Background(), settings, true)
		}
	}
}

func (s *NodeCheckScheduler) runOnce(ctx context.Context, settings NodeCheckSettings, automatic bool) (NodeCheckTaskStatus, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()

	startedAt := time.Now().UTC()
	s.updateStatus(func(status *NodeCheckTaskStatus) {
		status.Running = true
		status.LastStartedAt = &startedAt
		status.NextScheduledAt = nil
		status.LastError = ""
	})

	status := NodeCheckTaskStatus{
		Running:       true,
		LastStartedAt: &startedAt,
	}

	nodes, err := s.pickNodes(ctx, settings, automatic)
	if err != nil {
		finished := time.Now().UTC()
		status.Running = false
		status.LastFinishedAt = &finished
		if settings.Enabled {
			nextRunAt := finished.Add(time.Duration(settings.IntervalMin) * time.Minute)
			status.NextScheduledAt = &nextRunAt
		}
		status.LastError = err.Error()
		s.replaceStatus(status)
		return status, err
	}

	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}

	results, err := s.nodes.CheckBatch(ctx, ids)
	finished := time.Now().UTC()
	status.Running = false
	status.LastFinishedAt = &finished
	if settings.Enabled {
		nextRunAt := finished.Add(time.Duration(settings.IntervalMin) * time.Minute)
		status.NextScheduledAt = &nextRunAt
	}
	status.LastChecked = len(results)
	for _, item := range results {
		if item.Alive {
			status.LastAlive++
		}
	}
	status.LastFailed = status.LastChecked - status.LastAlive
	if err != nil {
		status.LastError = err.Error()
	}
	s.replaceStatus(status)

	if s.activities != nil {
		title := "手动执行节点检测"
		if automatic {
			title = "自动检测节点"
		}
		detail := "检测 " + strconv.Itoa(status.LastChecked) + " 个节点，可用 " + strconv.Itoa(status.LastAlive) + " 个"
		tone := "success"
		if status.LastFailed > 0 {
			tone = "warning"
		}
		if status.LastError != "" {
			detail += "，错误：" + status.LastError
			tone = "danger"
		}
		_ = s.activities.Record(context.Background(), title, detail, tone)
	}

	return status, err
}

func (s *NodeCheckScheduler) pickNodes(ctx context.Context, settings NodeCheckSettings, automatic bool) ([]domain.Node, error) {
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return nil, err
	}

	return selectNodesForScheduler(nodes, settings, automatic), nil
}

func selectNodesForScheduler(nodes []domain.Node, settings NodeCheckSettings, automatic bool) []domain.Node {
	out := make([]domain.Node, 0, len(nodes))
	for _, node := range nodes {
		if settings.EnabledOnly && !node.Enabled {
			continue
		}
		if settings.SkipDisabledSubscription && node.SourceSubscriptionID != "" && !node.SourceSubscriptionEnabled {
			continue
		}
		out = append(out, node)
		if automatic && settings.BatchSize > 0 && len(out) >= settings.BatchSize {
			break
		}
	}
	return out
}

func (s *NodeCheckScheduler) updateStatus(update func(*NodeCheckTaskStatus)) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	update(&s.status)
}

func (s *NodeCheckScheduler) replaceStatus(status NodeCheckTaskStatus) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	s.status = status
}
