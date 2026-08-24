package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"mihomo-proxy/internal/domain"
)

type NodeChecker struct {
	proxyAddr string
	password  string
	mu        sync.RWMutex
	targetURL string
	timeout   time.Duration
}

type NodeGeoInfo struct {
	CountryCode string
	CountryName string
	RegionName  string
	City        string
	ASN         string
	Provider    string
}

func NewNodeChecker(proxyAddr, targetURL, password string, timeout time.Duration) *NodeChecker {
	return &NodeChecker{
		proxyAddr: proxyAddr,
		targetURL: targetURL,
		password:  password,
		timeout:   timeout,
	}
}

func (c *NodeChecker) UpdateConfig(targetURL string, timeout time.Duration) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(targetURL) != "" {
		c.targetURL = strings.TrimSpace(targetURL)
	}
	if timeout > 0 {
		c.timeout = timeout
	}
}

func (c *NodeChecker) Check(ctx context.Context, node domain.Node) (bool, *int, *NodeGeoInfo, error) {
	if c == nil || c.proxyAddr == "" {
		return false, nil, nil, fmt.Errorf("proxy gateway is not configured")
	}
	c.mu.RLock()
	targetURL := c.targetURL
	timeout := c.timeout
	password := c.password
	c.mu.RUnlock()
	proxyURL, err := url.Parse("http://" + c.proxyAddr)
	if err != nil {
		return false, nil, nil, fmt.Errorf("build proxy url failed: %w", err)
	}
	proxyURL.User = url.UserPassword(strconv.Itoa(node.Port), password)

	transport := &http.Transport{
		Proxy: http.ProxyURL(proxyURL),
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return false, nil, nil, fmt.Errorf("build request failed: %w", err)
	}
	req.Header.Set("User-Agent", "mihomo-proxy-check/1.0")

	startedAt := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return false, nil, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))

	latency := int(time.Since(startedAt).Milliseconds())
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return false, &latency, nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}
	return true, &latency, parseGeoInfo(body), nil
}

func parseGeoInfo(body []byte) *NodeGeoInfo {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil
	}
	info := &NodeGeoInfo{
		CountryCode: firstString(
			nestedString(raw, "sources", "cloudflare", "country_code"),
			nestedString(raw, "sources", "bilibili", "country_code"),
			countryCodeFromTopLevel(raw),
		),
		CountryName: firstString(
			nestedString(raw, "sources", "cloudflare", "country"),
			nestedString(raw, "sources", "bilibili", "country"),
			nestedString(raw, "sources", "meituan", "data", "rgeo", "country"),
			countryNameFromTopLevel(raw),
		),
		RegionName: firstString(
			nestedString(raw, "region"),
			nestedString(raw, "sources", "cloudflare", "region"),
			nestedString(raw, "sources", "bilibili", "province"),
			nestedString(raw, "sources", "meituan", "data", "rgeo", "province"),
		),
		City: firstString(
			nestedString(raw, "city"),
			nestedString(raw, "sources", "cloudflare", "city"),
			nestedString(raw, "sources", "bilibili", "city"),
			nestedString(raw, "sources", "meituan", "data", "rgeo", "city"),
		),
		ASN: firstString(
			nestedString(raw, "asn"),
			nestedNumberString(raw, "sources", "cloudflare", "asn"),
		),
		Provider: firstString(
			nestedString(raw, "org"),
			nestedString(raw, "sources", "cloudflare", "asOrganization"),
			nestedString(raw, "sources", "bilibili", "isp"),
		),
	}
	if info.CountryName == "" && info.CountryCode != "" {
		info.CountryName = localizeCountryCode(info.CountryCode)
	}
	if strings.EqualFold(info.CountryName, info.CountryCode) || len(strings.TrimSpace(info.CountryName)) <= 3 {
		info.CountryName = localizeCountryCode(firstString(info.CountryCode, info.CountryName))
	}
	if isEmptyGeo(info) {
		return nil
	}
	return info
}

func countryCodeFromTopLevel(raw map[string]any) string {
	value := strings.TrimSpace(nestedString(raw, "country"))
	if len(value) <= 3 {
		return value
	}
	return ""
}

func countryNameFromTopLevel(raw map[string]any) string {
	value := strings.TrimSpace(nestedString(raw, "country"))
	if len(value) > 3 {
		return value
	}
	return ""
}

func nestedString(data map[string]any, path ...string) string {
	value := nestedValue(data, path...)
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return ""
	}
}

func nestedNumberString(data map[string]any, path ...string) string {
	value := nestedValue(data, path...)
	switch v := value.(type) {
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

func nestedValue(data map[string]any, path ...string) any {
	var current any = data
	for _, key := range path {
		next, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = next[key]
	}
	return current
}

func firstString(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func isEmptyGeo(info *NodeGeoInfo) bool {
	return strings.TrimSpace(info.CountryCode) == "" &&
		strings.TrimSpace(info.CountryName) == "" &&
		strings.TrimSpace(info.RegionName) == "" &&
		strings.TrimSpace(info.City) == "" &&
		strings.TrimSpace(info.ASN) == "" &&
		strings.TrimSpace(info.Provider) == ""
}

func localizeCountryCode(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "US":
		return "美国"
	case "SG":
		return "新加坡"
	case "JP":
		return "日本"
	case "HK":
		return "香港"
	case "TW":
		return "台湾"
	case "KR":
		return "韩国"
	case "DE":
		return "德国"
	case "GB":
		return "英国"
	case "CA":
		return "加拿大"
	case "AU":
		return "澳大利亚"
	case "NL":
		return "荷兰"
	case "IN":
		return "印度"
	case "TR":
		return "土耳其"
	case "RU":
		return "俄罗斯"
	case "BR":
		return "巴西"
	case "VN":
		return "越南"
	case "PH":
		return "菲律宾"
	case "MX":
		return "墨西哥"
	case "MY":
		return "马来西亚"
	case "TH":
		return "泰国"
	case "ID":
		return "印度尼西亚"
	default:
		return code
	}
}
