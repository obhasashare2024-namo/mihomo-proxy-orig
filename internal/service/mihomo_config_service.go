package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"

	"gopkg.in/yaml.v3"
)

type MihomoConfigQuery struct {
	Page     int
	PageSize int
	Keyword  string
}

type MihomoConfigPage struct {
	Exists        bool               `json:"exists"`
	Path          string             `json:"path"`
	Page          int                `json:"page"`
	PageSize      int                `json:"pageSize"`
	Total         int                `json:"total"`
	ProxyTotal    int                `json:"proxyTotal"`
	ListenerTotal int                `json:"listenerTotal"`
	UpdatedAt     *time.Time         `json:"updatedAt,omitempty"`
	ListenerType  string             `json:"listenerType,omitempty"`
	ListenAddress string             `json:"listenAddress,omitempty"`
	Items         []MihomoConfigItem `json:"items"`
}

type MihomoConfigItem struct {
	ListenerName string `json:"listenerName"`
	ListenerType string `json:"listenerType"`
	Listen       string `json:"listen"`
	Port         int    `json:"port"`
	UDP          bool   `json:"udp"`
	Rule         string `json:"rule,omitempty"`
	ProxyName    string `json:"proxyName"`
	ProxyType    string `json:"proxyType"`
	ProxyServer  string `json:"proxyServer"`
	ProxyPort    int    `json:"proxyPort"`
}

type MihomoSyncResult struct {
	Path          string     `json:"path"`
	ProxyCount    int        `json:"proxyCount"`
	ListenerCount int        `json:"listenerCount"`
	Reloaded      bool       `json:"reloaded"`
	Warning       string     `json:"warning,omitempty"`
	UpdatedAt     *time.Time `json:"updatedAt,omitempty"`
}

type MihomoConfigService struct {
	store             NodeStore
	configPath        string
	controllerURL     string
	runtimeConfigPath string
}

type mihomoSyncEntry struct {
	Node  domain.Node
	Proxy map[string]any
}

func NewMihomoConfigService(store NodeStore, configPath, controllerURL, runtimeConfigPath string) *MihomoConfigService {
	return &MihomoConfigService{
		store:             store,
		configPath:        strings.TrimSpace(configPath),
		controllerURL:     strings.TrimRight(strings.TrimSpace(controllerURL), "/"),
		runtimeConfigPath: strings.TrimSpace(runtimeConfigPath),
	}
}

func (s *MihomoConfigService) List(_ context.Context, query MihomoConfigQuery) (*MihomoConfigPage, error) {
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}

	doc, updatedAt, exists, err := s.readConfigFile()
	if err != nil {
		return nil, err
	}
	if !exists {
		return &MihomoConfigPage{
			Exists:   false,
			Path:     s.configPath,
			Page:     page,
			PageSize: pageSize,
			Items:    []MihomoConfigItem{},
		}, nil
	}

	items, listenerType, listenAddress := flattenMihomoConfig(doc)
	keyword := strings.ToLower(strings.TrimSpace(query.Keyword))
	if keyword != "" {
		filtered := make([]MihomoConfigItem, 0, len(items))
		for _, item := range items {
			if strings.Contains(strings.ToLower(strings.Join([]string{
				item.ListenerName,
				item.ListenerType,
				item.Listen,
				strconv.Itoa(item.Port),
				item.ProxyName,
				item.ProxyType,
				item.ProxyServer,
				strconv.Itoa(item.ProxyPort),
				item.Rule,
			}, " ")), keyword) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}

	total := len(items)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	proxyTotal := len(asList(doc["proxies"]))
	listenerTotal := len(asList(doc["listeners"]))
	return &MihomoConfigPage{
		Exists:        true,
		Path:          s.configPath,
		Page:          page,
		PageSize:      pageSize,
		Total:         total,
		ProxyTotal:    proxyTotal,
		ListenerTotal: listenerTotal,
		UpdatedAt:     updatedAt,
		ListenerType:  listenerType,
		ListenAddress: listenAddress,
		Items:         items[start:end],
	}, nil
}

func (s *MihomoConfigService) Sync(ctx context.Context) (*MihomoSyncResult, error) {
	if s == nil || strings.TrimSpace(s.configPath) == "" {
		return nil, errors.New("mihomo config path is not configured")
	}

	allNodes, err := s.store.ListNodesFiltered(ctx, NodeListFilter{})
	if err != nil {
		return nil, err
	}
	effectiveNodes := make([]domain.Node, 0, len(allNodes))
	ports := make([]int, 0, len(allNodes))
	for _, node := range allNodes {
		if !node.Enabled {
			continue
		}
		effectiveNodes = append(effectiveNodes, node)
		ports = append(ports, node.Port)
	}
	sort.Slice(effectiveNodes, func(i, j int) bool {
		return effectiveNodes[i].Port < effectiveNodes[j].Port
	})

	currentDoc, _, _, err := s.readConfigFile()
	if err != nil {
		return nil, err
	}
	currentByPort := extractCurrentProxyByPort(currentDoc)

	storedConfigs, err := s.store.ListNodeProxyConfigs(ctx, ports)
	if err != nil {
		return nil, err
	}
	storedByPort := make(map[int]map[string]any, len(storedConfigs))
	for _, item := range storedConfigs {
		var proxy map[string]any
		if err := json.Unmarshal([]byte(item.ProxyJSON), &proxy); err != nil {
			continue
		}
		storedByPort[item.Port] = cloneProxyConfig(proxy)
	}

	entries := make([]mihomoSyncEntry, 0, len(effectiveNodes))
	backfill := make([]StoredNodeProxyConfig, 0)
	unresolved := make([]string, 0)
	for _, node := range effectiveNodes {
		proxy := cloneProxyConfig(storedByPort[node.Port])
		if proxy == nil {
			proxy = cloneProxyConfig(currentByPort[node.Port])
		}
		if proxy == nil {
			unresolved = append(unresolved, fmt.Sprintf("%d %s (%s %s)", node.Port, node.Name, node.Protocol, node.Server))
			continue
		}
		proxy["name"] = node.Name
		if strings.TrimSpace(node.Server) != "" {
			proxy["server"] = node.Server
		}
		if strings.TrimSpace(node.Protocol) != "" {
			proxy["type"] = node.Protocol
		}
		entries = append(entries, mihomoSyncEntry{
			Node:  node,
			Proxy: proxy,
		})
		if storedByPort[node.Port] == nil {
			proxyJSON, err := marshalProxyConfigJSON(proxy)
			if err == nil {
				backfill = append(backfill, StoredNodeProxyConfig{
					Port:      node.Port,
					NodeID:    node.ID,
					ProxyJSON: proxyJSON,
				})
			}
		}
	}
	if len(unresolved) > 0 {
		return nil, fmt.Errorf("以下节点缺少完整 proxy 配置，无法同步到 mihomo: %s", strings.Join(unresolved, "; "))
	}

	proxies, proxyNames := ensureUniqueSyncProxyNames(entries)
	doc := buildSyncedMihomoConfig(currentDoc, proxies, effectiveNodes, proxyNames)
	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		return nil, fmt.Errorf("create config dir failed: %w", err)
	}
	content, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal mihomo config failed: %w", err)
	}
	if err := os.WriteFile(s.configPath, content, 0o644); err != nil {
		return nil, fmt.Errorf("write mihomo config failed: %w", err)
	}
	if err := backfillProxyConfigsFromCurrent(ctx, s.store, backfill); err != nil {
		return nil, err
	}
	now := time.Now()
	result := &MihomoSyncResult{
		Path:          s.configPath,
		ProxyCount:    len(proxies),
		ListenerCount: len(effectiveNodes),
		UpdatedAt:     &now,
	}
	if warning := s.reloadRuntimeConfig(ctx); warning != "" {
		result.Warning = warning
	} else {
		result.Reloaded = true
	}
	return result, nil
}

func (s *MihomoConfigService) reloadRuntimeConfig(ctx context.Context) string {
	if strings.TrimSpace(s.controllerURL) == "" || strings.TrimSpace(s.runtimeConfigPath) == "" {
		return ""
	}
	body, err := json.Marshal(map[string]string{
		"path": s.runtimeConfigPath,
	})
	if err != nil {
		return fmt.Sprintf("mihomo reload payload build failed: %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.controllerURL+"/configs", bytes.NewReader(body))
	if err != nil {
		return fmt.Sprintf("mihomo reload request build failed: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Sprintf("mihomo reload failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return ""
	}
	message := fmt.Sprintf("mihomo reload failed with status %d", resp.StatusCode)
	raw, _ := ioReadAllLimit(resp.Body, 8*1024)
	if text := strings.TrimSpace(string(raw)); text != "" {
		message += ": " + text
	}
	return message
}

func (s *MihomoConfigService) readConfigFile() (map[string]any, *time.Time, bool, error) {
	if strings.TrimSpace(s.configPath) == "" {
		return nil, nil, false, errors.New("mihomo config path is not configured")
	}
	info, err := os.Stat(s.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, false, nil
		}
		return nil, nil, false, fmt.Errorf("stat mihomo config failed: %w", err)
	}
	raw, err := os.ReadFile(s.configPath)
	if err != nil {
		return nil, nil, false, fmt.Errorf("read mihomo config failed: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, false, fmt.Errorf("parse mihomo config failed: %w", err)
	}
	normalized, _ := normalizeGenericValue(doc).(map[string]any)
	modifiedAt := info.ModTime()
	return normalized, &modifiedAt, true, nil
}

func flattenMihomoConfig(doc map[string]any) ([]MihomoConfigItem, string, string) {
	proxyMap := make(map[string]map[string]any)
	for _, item := range asList(doc["proxies"]) {
		proxy := asMap(item)
		name := strings.TrimSpace(stringValue(proxy["name"]))
		if name != "" {
			proxyMap[name] = proxy
		}
	}
	items := make([]MihomoConfigItem, 0)
	listenerType := ""
	listenAddress := ""
	for _, item := range asList(doc["listeners"]) {
		listener := asMap(item)
		if listenerType == "" {
			listenerType = strings.TrimSpace(stringValue(listener["type"]))
		}
		if listenAddress == "" {
			listenAddress = strings.TrimSpace(stringValue(listener["listen"]))
		}
		proxyName := strings.TrimSpace(stringValue(listener["proxy"]))
		proxy := proxyMap[proxyName]
		items = append(items, MihomoConfigItem{
			ListenerName: strings.TrimSpace(stringValue(listener["name"])),
			ListenerType: strings.TrimSpace(stringValue(listener["type"])),
			Listen:       strings.TrimSpace(stringValue(listener["listen"])),
			Port:         intValue(listener["port"]),
			UDP:          boolValue(listener["udp"]),
			Rule:         strings.TrimSpace(stringValue(listener["rule"])),
			ProxyName:    proxyName,
			ProxyType:    strings.TrimSpace(stringValue(proxy["type"])),
			ProxyServer:  strings.TrimSpace(stringValue(proxy["server"])),
			ProxyPort:    intValue(proxy["port"]),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Port < items[j].Port
	})
	return items, listenerType, listenAddress
}

func extractCurrentProxyByPort(doc map[string]any) map[int]map[string]any {
	result := make(map[int]map[string]any)
	if len(doc) == 0 {
		return result
	}
	proxyMap := make(map[string]map[string]any)
	for _, item := range asList(doc["proxies"]) {
		proxy := asMap(item)
		name := strings.TrimSpace(stringValue(proxy["name"]))
		if name != "" {
			proxyMap[name] = proxy
		}
	}
	for _, item := range asList(doc["listeners"]) {
		listener := asMap(item)
		port := intValue(listener["port"])
		proxyName := strings.TrimSpace(stringValue(listener["proxy"]))
		if port <= 0 || proxyName == "" {
			continue
		}
		if proxy := proxyMap[proxyName]; proxy != nil {
			result[port] = cloneProxyConfig(proxy)
		}
	}
	return result
}

func ensureUniqueSyncProxyNames(entries []mihomoSyncEntry) ([]map[string]any, []string) {
	used := make(map[string]int)
	proxies := make([]map[string]any, 0, len(entries))
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		proxy := cloneProxyConfig(entry.Proxy)
		name := strings.TrimSpace(stringValue(proxy["name"]))
		if name == "" {
			name = strings.TrimSpace(entry.Node.Name)
		}
		if name == "" {
			name = fmt.Sprintf("node-%d", entry.Node.Port)
		}
		baseName := name
		if count := used[baseName]; count > 0 {
			name = fmt.Sprintf("%s-%d", baseName, count+1)
		}
		used[baseName]++
		proxy["name"] = name
		proxies = append(proxies, proxy)
		names = append(names, name)
	}
	return proxies, names
}

func buildSyncedMihomoConfig(current map[string]any, proxies []map[string]any, nodes []domain.Node, proxyNames []string) map[string]any {
	cfg := cloneProxyConfig(current)
	if cfg == nil {
		cfg = map[string]any{
			"mode":      "rule",
			"log-level": "info",
			"ipv6":      false,
		}
	}

	listenerType := "socks"
	listenAddress := "0.0.0.0"
	listenerRule := ""
	if listeners := asList(cfg["listeners"]); len(listeners) > 0 {
		first := asMap(listeners[0])
		if value := strings.TrimSpace(stringValue(first["type"])); value != "" {
			listenerType = value
		}
		if value := strings.TrimSpace(stringValue(first["listen"])); value != "" {
			listenAddress = value
		}
		listenerRule = strings.TrimSpace(stringValue(first["rule"]))
	}

	controllerListen := strings.TrimSpace(stringValue(cfg["external-controller"]))
	if controllerListen == "" {
		if listenAddress == "0.0.0.0" {
			controllerListen = "0.0.0.0:9090"
		} else {
			controllerListen = "127.0.0.1:9090"
		}
	}

	listeners := make([]any, 0, len(nodes))
	for idx, node := range nodes {
		listener := map[string]any{
			"name":   fmt.Sprintf("socks-%d", idx+1),
			"type":   listenerType,
			"listen": listenAddress,
			"port":   node.Port,
			"proxy":  proxyNames[idx],
		}
		if listenerType != "http" {
			listener["udp"] = true
		}
		if listenerRule != "" {
			listener["rule"] = listenerRule
		}
		listeners = append(listeners, listener)
	}

	cfg["allow-lan"] = listenAddress != "127.0.0.1"
	if listenAddress == "0.0.0.0" {
		cfg["bind-address"] = "*"
	} else {
		cfg["bind-address"] = listenAddress
	}
	cfg["external-controller"] = controllerListen
	cfg["proxies"] = mapsFromProxyList(proxies)
	cfg["listeners"] = listeners
	cfg["proxy-groups"] = []any{
		map[string]any{
			"name":    "DEFAULT",
			"type":    "select",
			"proxies": stringSliceToAny(proxyNames),
		},
	}
	cfg["rules"] = []any{"MATCH,DEFAULT"}
	return cfg
}

func mapsFromProxyList(proxies []map[string]any) []any {
	items := make([]any, 0, len(proxies))
	for _, proxy := range proxies {
		items = append(items, proxy)
	}
	return items
}

func stringSliceToAny(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func asList(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	default:
		return nil
	}
}

func asMap(value any) map[string]any {
	typed, _ := normalizeGenericValue(value).(map[string]any)
	return typed
}

func boolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}
