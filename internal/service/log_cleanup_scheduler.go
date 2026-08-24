package service

import (
	"context"
	"strconv"
	"sync"
	"time"
)

type LogCleanupStore interface {
	DeleteActivityLogsBefore(ctx context.Context, before time.Time) (int, error)
	DeleteProxySessionsBefore(ctx context.Context, before time.Time) (int, error)
}

type LogCleanupScheduler struct {
	store      LogCleanupStore
	settings   *SettingsService
	activities *ActivityService

	stopCh  chan struct{}
	wakeCh  chan struct{}
	doneCh  chan struct{}
	started sync.Once
	stopped sync.Once

	runMu    sync.Mutex
	statusMu sync.RWMutex
	status   LogCleanupTaskStatus
}

func NewLogCleanupScheduler(store LogCleanupStore, settings *SettingsService, activities *ActivityService) *LogCleanupScheduler {
	return &LogCleanupScheduler{
		store:      store,
		settings:   settings,
		activities: activities,
		stopCh:     make(chan struct{}),
		wakeCh:     make(chan struct{}, 1),
		doneCh:     make(chan struct{}),
	}
}

func (s *LogCleanupScheduler) Start() {
	if s == nil {
		return
	}
	s.started.Do(func() {
		go s.loop()
	})
}

func (s *LogCleanupScheduler) Shutdown(context.Context) error {
	if s == nil {
		return nil
	}
	s.stopped.Do(func() {
		close(s.stopCh)
		<-s.doneCh
	})
	return nil
}

func (s *LogCleanupScheduler) NotifySettingsChanged() {
	if s == nil {
		return
	}
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *LogCleanupScheduler) Status() LogCleanupTaskStatus {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	return s.status
}

func (s *LogCleanupScheduler) loop() {
	defer close(s.doneCh)
	for {
		settings, err := s.settings.GetLogCleanupSettings(context.Background())
		if err != nil {
			s.updateStatus(func(status *LogCleanupTaskStatus) {
				status.LastError = err.Error()
			})
			settings = s.settings.logCleanupDefault
		}

		if !settings.Enabled {
			s.updateStatus(func(status *LogCleanupTaskStatus) {
				status.NextScheduledAt = nil
			})
			select {
			case <-s.stopCh:
				return
			case <-s.wakeCh:
				continue
			}
		}

		nextRunAt := time.Now().UTC()
		if s.Status().LastFinishedAt != nil {
			nextRunAt = time.Now().UTC().Add(24 * time.Hour)
		}
		s.updateStatus(func(status *LogCleanupTaskStatus) {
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
			s.updateStatus(func(status *LogCleanupTaskStatus) {
				status.NextScheduledAt = nil
			})
			_, _ = s.runOnce(context.Background(), settings)
		}
	}
}

func (s *LogCleanupScheduler) runOnce(ctx context.Context, settings LogCleanupSettings) (LogCleanupTaskStatus, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()

	startedAt := time.Now().UTC()
	s.updateStatus(func(status *LogCleanupTaskStatus) {
		status.Running = true
		status.LastStartedAt = &startedAt
		status.NextScheduledAt = nil
		status.LastError = ""
	})

	status := LogCleanupTaskStatus{
		Running:       true,
		LastStartedAt: &startedAt,
	}

	cutoff := startedAt.Add(-time.Duration(settings.RetentionDays) * 24 * time.Hour)
	deletedActivities, err := s.store.DeleteActivityLogsBefore(ctx, cutoff)
	if err != nil {
		return s.finishWithError(status, settings, err)
	}
	deletedSessions, err := s.store.DeleteProxySessionsBefore(ctx, cutoff)
	if err != nil {
		return s.finishWithError(status, settings, err)
	}

	finishedAt := time.Now().UTC()
	status.Running = false
	status.LastFinishedAt = &finishedAt
	nextRunAt := finishedAt.Add(24 * time.Hour)
	status.NextScheduledAt = &nextRunAt
	status.LastDeleted = deletedActivities + deletedSessions
	s.replaceStatus(status)

	if s.activities != nil {
		detail := "清理 " + strconv.Itoa(status.LastDeleted) + " 条过期日志，保留最近 " + strconv.Itoa(settings.RetentionDays) + " 天"
		_ = s.activities.Record(context.Background(), "自动清理日志", detail, "muted")
	}

	return status, nil
}

func (s *LogCleanupScheduler) finishWithError(status LogCleanupTaskStatus, settings LogCleanupSettings, err error) (LogCleanupTaskStatus, error) {
	finishedAt := time.Now().UTC()
	status.Running = false
	status.LastFinishedAt = &finishedAt
	nextRunAt := finishedAt.Add(24 * time.Hour)
	status.NextScheduledAt = &nextRunAt
	status.LastError = err.Error()
	s.replaceStatus(status)
	return status, err
}

func (s *LogCleanupScheduler) updateStatus(update func(*LogCleanupTaskStatus)) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	update(&s.status)
}

func (s *LogCleanupScheduler) replaceStatus(status LogCleanupTaskStatus) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	s.status = status
}
