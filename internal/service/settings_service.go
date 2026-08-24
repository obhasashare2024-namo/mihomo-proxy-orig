package service

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	settingNodeCheckEnabled                  = "node_check_enabled"
	settingNodeCheckTargetURL                = "node_check_target_url"
	settingNodeCheckTimeoutSec               = "node_check_timeout_sec"
	settingNodeCheckIntervalMin              = "node_check_interval_min"
	settingNodeCheckBatchSize                = "node_check_batch_size"
	settingNodeCheckEnabledOnly              = "node_check_enabled_only"
	settingNodeCheckSkipDisabledSubscription = "node_check_skip_disabled_subscription"
	settingLogCleanupEnabled                 = "log_cleanup_enabled"
	settingLogCleanupRetentionDays           = "log_cleanup_retention_days"
)

type SettingsStore interface {
	GetSystemSettings(ctx context.Context, keys []string) (map[string]string, error)
	UpsertSystemSettings(ctx context.Context, values map[string]string) error
}

type NodeCheckSettings struct {
	Enabled                  bool   `json:"enabled"`
	TargetURL                string `json:"targetUrl"`
	TimeoutSec               int    `json:"timeoutSec"`
	IntervalMin              int    `json:"intervalMin"`
	BatchSize                int    `json:"batchSize"`
	EnabledOnly              bool   `json:"enabledOnly"`
	SkipDisabledSubscription bool   `json:"skipDisabledSubscription"`
}

type NodeCheckTaskStatus struct {
	Running        bool       `json:"running"`
	LastStartedAt  *time.Time `json:"lastStartedAt,omitempty"`
	LastFinishedAt *time.Time `json:"lastFinishedAt,omitempty"`
	NextScheduledAt *time.Time `json:"nextScheduledAt,omitempty"`
	LastChecked    int        `json:"lastChecked"`
	LastAlive      int        `json:"lastAlive"`
	LastFailed     int        `json:"lastFailed"`
	LastError      string     `json:"lastError,omitempty"`
}

type LogCleanupSettings struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retentionDays"`
}

type LogCleanupTaskStatus struct {
	Running         bool       `json:"running"`
	LastStartedAt   *time.Time `json:"lastStartedAt,omitempty"`
	LastFinishedAt  *time.Time `json:"lastFinishedAt,omitempty"`
	NextScheduledAt *time.Time `json:"nextScheduledAt,omitempty"`
	LastDeleted     int        `json:"lastDeleted"`
	LastError       string     `json:"lastError,omitempty"`
}

type LogCleanupSettingsView struct {
	LogCleanupSettings
	Status LogCleanupTaskStatus `json:"status"`
}

type NodeCheckSettingsView struct {
	NodeCheckSettings
	Status     NodeCheckTaskStatus    `json:"status"`
	LogCleanup LogCleanupSettingsView `json:"logCleanup"`
}

type SettingsService struct {
	store             SettingsStore
	checker           *NodeChecker
	defaults          NodeCheckSettings
	logCleanupDefault LogCleanupSettings
}

func NewSettingsService(store SettingsStore, checker *NodeChecker, defaults NodeCheckSettings) *SettingsService {
	defaults = normalizeNodeCheckSettings(defaults)
	return &SettingsService{
		store:             store,
		checker:           checker,
		defaults:          defaults,
		logCleanupDefault: DefaultLogCleanupSettings(),
	}
}

func DefaultNodeCheckSettings(targetURL string, timeoutSec int) NodeCheckSettings {
	return normalizeNodeCheckSettings(NodeCheckSettings{
		Enabled:                  false,
		TargetURL:                targetURL,
		TimeoutSec:               timeoutSec,
		IntervalMin:              10,
		BatchSize:                20,
		EnabledOnly:              true,
		SkipDisabledSubscription: true,
	})
}

func DefaultLogCleanupSettings() LogCleanupSettings {
	return normalizeLogCleanupSettings(LogCleanupSettings{
		Enabled:       true,
		RetentionDays: 2,
	})
}

func (s *SettingsService) GetNodeCheckSettings(ctx context.Context) (NodeCheckSettings, error) {
	values, err := s.store.GetSystemSettings(ctx, []string{
		settingNodeCheckEnabled,
		settingNodeCheckTargetURL,
		settingNodeCheckTimeoutSec,
		settingNodeCheckIntervalMin,
		settingNodeCheckBatchSize,
		settingNodeCheckEnabledOnly,
		settingNodeCheckSkipDisabledSubscription,
	})
	if err != nil {
		return NodeCheckSettings{}, err
	}

	settings := s.defaults
	settings.Enabled = parseBoolOrDefault(values[settingNodeCheckEnabled], settings.Enabled)
	settings.TargetURL = parseStringOrDefault(values[settingNodeCheckTargetURL], settings.TargetURL)
	settings.TimeoutSec = parseIntOrDefault(values[settingNodeCheckTimeoutSec], settings.TimeoutSec)
	settings.IntervalMin = parseIntOrDefault(values[settingNodeCheckIntervalMin], settings.IntervalMin)
	settings.BatchSize = parseIntOrDefault(values[settingNodeCheckBatchSize], settings.BatchSize)
	settings.EnabledOnly = parseBoolOrDefault(values[settingNodeCheckEnabledOnly], settings.EnabledOnly)
	settings.SkipDisabledSubscription = parseBoolOrDefault(values[settingNodeCheckSkipDisabledSubscription], settings.SkipDisabledSubscription)
	settings = normalizeNodeCheckSettings(settings)
	return settings, nil
}

func (s *SettingsService) SaveNodeCheckSettings(ctx context.Context, settings NodeCheckSettings) (NodeCheckSettings, error) {
	settings = normalizeNodeCheckSettings(settings)
	if err := validateNodeCheckSettings(settings); err != nil {
		return NodeCheckSettings{}, err
	}
	if err := s.store.UpsertSystemSettings(ctx, map[string]string{
		settingNodeCheckEnabled:                  strconv.FormatBool(settings.Enabled),
		settingNodeCheckTargetURL:                settings.TargetURL,
		settingNodeCheckTimeoutSec:               strconv.Itoa(settings.TimeoutSec),
		settingNodeCheckIntervalMin:              strconv.Itoa(settings.IntervalMin),
		settingNodeCheckBatchSize:                strconv.Itoa(settings.BatchSize),
		settingNodeCheckEnabledOnly:              strconv.FormatBool(settings.EnabledOnly),
		settingNodeCheckSkipDisabledSubscription: strconv.FormatBool(settings.SkipDisabledSubscription),
	}); err != nil {
		return NodeCheckSettings{}, err
	}
	s.applyToChecker(settings)
	return settings, nil
}

func (s *SettingsService) ApplyNodeCheckSettings(ctx context.Context) (NodeCheckSettings, error) {
	settings, err := s.GetNodeCheckSettings(ctx)
	if err != nil {
		return NodeCheckSettings{}, err
	}
	s.applyToChecker(settings)
	return settings, nil
}

func (s *SettingsService) GetLogCleanupSettings(ctx context.Context) (LogCleanupSettings, error) {
	values, err := s.store.GetSystemSettings(ctx, []string{
		settingLogCleanupEnabled,
		settingLogCleanupRetentionDays,
	})
	if err != nil {
		return LogCleanupSettings{}, err
	}

	settings := s.logCleanupDefault
	settings.Enabled = parseBoolOrDefault(values[settingLogCleanupEnabled], settings.Enabled)
	settings.RetentionDays = parseIntOrDefault(values[settingLogCleanupRetentionDays], settings.RetentionDays)
	return normalizeLogCleanupSettings(settings), nil
}

func (s *SettingsService) SaveLogCleanupSettings(ctx context.Context, settings LogCleanupSettings) (LogCleanupSettings, error) {
	settings = normalizeLogCleanupSettings(settings)
	if err := validateLogCleanupSettings(settings); err != nil {
		return LogCleanupSettings{}, err
	}
	if err := s.store.UpsertSystemSettings(ctx, map[string]string{
		settingLogCleanupEnabled:       strconv.FormatBool(settings.Enabled),
		settingLogCleanupRetentionDays: strconv.Itoa(settings.RetentionDays),
	}); err != nil {
		return LogCleanupSettings{}, err
	}
	return settings, nil
}

func (s *SettingsService) applyToChecker(settings NodeCheckSettings) {
	if s == nil || s.checker == nil {
		return
	}
	s.checker.UpdateConfig(settings.TargetURL, time.Duration(settings.TimeoutSec)*time.Second)
}

func normalizeNodeCheckSettings(settings NodeCheckSettings) NodeCheckSettings {
	settings.TargetURL = strings.TrimSpace(settings.TargetURL)
	if settings.TargetURL == "" {
		settings.TargetURL = "https://ip.123408.xyz/info"
	}
	if settings.TimeoutSec <= 0 {
		settings.TimeoutSec = 15
	}
	if settings.IntervalMin <= 0 {
		settings.IntervalMin = 10
	}
	if settings.BatchSize <= 0 {
		settings.BatchSize = 20
	}
	return settings
}

func normalizeLogCleanupSettings(settings LogCleanupSettings) LogCleanupSettings {
	if settings.RetentionDays <= 0 {
		settings.RetentionDays = 2
	}
	return settings
}

func validateNodeCheckSettings(settings NodeCheckSettings) error {
	if strings.TrimSpace(settings.TargetURL) == "" {
		return errors.New("检测目标地址不能为空")
	}
	parsed, err := url.ParseRequestURI(settings.TargetURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("检测目标地址无效")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("检测目标地址只支持 http 或 https")
	}
	if settings.TimeoutSec < 3 || settings.TimeoutSec > 120 {
		return errors.New("检测超时必须在 3 到 120 秒之间")
	}
	if settings.IntervalMin < 1 || settings.IntervalMin > 1440 {
		return errors.New("检测间隔必须在 1 到 1440 分钟之间")
	}
	if settings.BatchSize < 1 || settings.BatchSize > 500 {
		return errors.New("每轮检测数量必须在 1 到 500 之间")
	}
	return nil
}

func validateLogCleanupSettings(settings LogCleanupSettings) error {
	if settings.RetentionDays < 1 || settings.RetentionDays > 365 {
		return errors.New("日志保留天数必须在 1 到 365 天之间")
	}
	return nil
}

func parseBoolOrDefault(raw string, def bool) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return def
	}
	return value
}

func parseIntOrDefault(raw string, def int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return value
}

func parseStringOrDefault(raw string, def string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	return raw
}
