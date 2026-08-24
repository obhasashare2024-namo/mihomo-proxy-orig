package service

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mihomo-proxy/internal/domain"
)

var ErrNodeLockedBySubscription = errors.New("subscription is disabled; node operations are unavailable")

type NodeStore interface {
	ListNodes(ctx context.Context) ([]domain.Node, error)
	ListNodesFiltered(ctx context.Context, filter NodeListFilter) ([]domain.Node, error)
	RandomEnabledNode(ctx context.Context) (*domain.Node, error)
	GetNodeByPort(ctx context.Context, port int) (*domain.Node, error)
	GetNodeGroupByPort(ctx context.Context, port int) (*domain.NodeGroup, error)
	ListRoutableNodesByGroupID(ctx context.Context, id int) ([]domain.Node, error)
	GetNode(ctx context.Context, id string) (*domain.Node, error)
	UpsertNodes(ctx context.Context, nodes []ImportedNodeRecord) error
	ListNodeProxyConfigs(ctx context.Context, ports []int) ([]StoredNodeProxyConfig, error)
	UpsertNodeProxyConfigs(ctx context.Context, configs []StoredNodeProxyConfig) error
	ListUsedPorts(ctx context.Context) ([]int, error)
	SetNodeEnabled(ctx context.Context, id string, enabled bool) error
	DeleteNode(ctx context.Context, id string) error
	UpdateNodeRuntime(ctx context.Context, id string, update NodeRuntimeUpdate) error
	UpdateNodeGeo(ctx context.Context, id string, update NodeGeoUpdate) error
}

type NodeService struct {
	store          NodeStore
	checker        *NodeChecker
	groupRouteMu   sync.Mutex
	groupRouteNext map[int]int
}

type ProxyRoute struct {
	RequestedPort int
	Node          domain.Node
	NodeGroup     *domain.NodeGroup
}

func NewNodeService(store NodeStore, checker *NodeChecker) *NodeService {
	return &NodeService{
		store:          store,
		checker:        checker,
		groupRouteNext: make(map[int]int),
	}
}

type NodeListFilter struct {
	Keyword        string
	Location       string
	Protocol       string
	SubscriptionID string
	Alive          *bool
}

type NodeRuntimeUpdate struct {
	Alive         bool
	LatencyMS     *int
	LastCheckedAt time.Time
	LastError     string
}

type NodeGeoUpdate struct {
	CountryCode string
	CountryName string
	RegionName  string
	City        string
	ASN         string
	Provider    string
	UpdatedAt   time.Time
}

type NodeCheckResult struct {
	Node      domain.Node `json:"node"`
	Alive     bool        `json:"alive"`
	LatencyMS *int        `json:"latencyMs,omitempty"`
	Error     string      `json:"error,omitempty"`
}

type ImportPreview struct {
	Format       string               `json:"format"`
	Count        int                  `json:"count"`
	ValidCount   int                  `json:"validCount"`
	InvalidCount int                  `json:"invalidCount"`
	Items        []ImportNode         `json:"items"`
	Issues       []ImportPreviewIssue `json:"issues,omitempty"`
}

type ImportPreviewIssue struct {
	Input  string `json:"input"`
	Reason string `json:"reason"`
}

func (s *NodeService) List(ctx context.Context) ([]domain.Node, error) {
	return s.store.ListNodes(ctx)
}

func (s *NodeService) ListFiltered(ctx context.Context, filter NodeListFilter) ([]domain.Node, error) {
	return s.store.ListNodesFiltered(ctx, filter)
}

func (s *NodeService) Random(ctx context.Context) (*domain.Node, error) {
	return s.store.RandomEnabledNode(ctx)
}

func (s *NodeService) ByPort(ctx context.Context, port int) (*domain.Node, error) {
	route, err := s.ResolveRouteByPort(ctx, port)
	if err != nil || route == nil {
		return nil, err
	}
	return &route.Node, nil
}

func (s *NodeService) ResolveRouteByPort(ctx context.Context, port int) (*ProxyRoute, error) {
	return s.ResolveRouteByPortForClient(ctx, port, "")
}

func (s *NodeService) ResolveRouteByPortForClient(ctx context.Context, port int, clientKey string) (*ProxyRoute, error) {
	node, err := s.store.GetNodeByPort(ctx, port)
	if err != nil {
		return nil, err
	}
	if node != nil {
		return &ProxyRoute{
			RequestedPort: port,
			Node:          *node,
		}, nil
	}

	group, err := s.store.GetNodeGroupByPort(ctx, port)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, nil
	}

	nodes, err := s.store.ListRoutableNodesByGroupID(ctx, group.ID)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, nil
	}

	selected := s.selectNodeGroupRoute(*group, nodes, clientKey)
	if selected == nil {
		return nil, nil
	}
	return &ProxyRoute{
		RequestedPort: port,
		Node:          *selected,
		NodeGroup:     group,
	}, nil
}

func (s *NodeService) selectNodeGroupRoute(group domain.NodeGroup, nodes []domain.Node, clientKey string) *domain.Node {
	switch normalizeNodeGroupStrategy(group.Strategy) {
	case NodeGroupStrategyFailover:
		return selectFailoverNode(nodes)
	case NodeGroupStrategySticky:
		return s.selectStickyNode(group.ID, clientKey, preferAliveNodes(nodes))
	case NodeGroupStrategyRoundRobin:
		return s.selectRoundRobinNode(group.ID, preferAliveNodes(nodes))
	default:
		return selectRandomNode(preferAliveNodes(nodes))
	}
}

func preferAliveNodes(nodes []domain.Node) []domain.Node {
	alive := make([]domain.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Alive {
			alive = append(alive, node)
		}
	}
	if len(alive) > 0 {
		return alive
	}
	return nodes
}

func selectRandomNode(nodes []domain.Node) *domain.Node {
	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) == 1 {
		node := nodes[0]
		return &node
	}
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	node := nodes[r.Intn(len(nodes))]
	return &node
}

func selectFailoverNode(nodes []domain.Node) *domain.Node {
	if len(nodes) == 0 {
		return nil
	}
	for _, node := range nodes {
		if node.Alive {
			selected := node
			return &selected
		}
	}
	selected := nodes[0]
	return &selected
}

func (s *NodeService) selectStickyNode(groupID int, clientKey string, nodes []domain.Node) *domain.Node {
	if len(nodes) == 0 {
		return nil
	}
	key := normalizeStickyClientKey(clientKey)
	if key == "" {
		key = fmt.Sprintf("group:%d", groupID)
	} else {
		key = fmt.Sprintf("group:%d|client:%s", groupID, key)
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	index := int(h.Sum32() % uint32(len(nodes)))
	selected := nodes[index]
	return &selected
}

func normalizeStickyClientKey(clientKey string) string {
	clientKey = strings.TrimSpace(strings.ToLower(clientKey))
	if clientKey == "" {
		return ""
	}
	ip := net.ParseIP(clientKey)
	if ip == nil {
		return clientKey
	}
	if ip.IsLoopback() {
		return "loopback"
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

func NormalizeProxyClientKey(clientKey string) string {
	return normalizeStickyClientKey(clientKey)
}

func (s *NodeService) selectRoundRobinNode(groupID int, nodes []domain.Node) *domain.Node {
	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) == 1 {
		node := nodes[0]
		return &node
	}

	s.groupRouteMu.Lock()
	index := s.groupRouteNext[groupID] % len(nodes)
	s.groupRouteNext[groupID] = (index + 1) % len(nodes)
	s.groupRouteMu.Unlock()

	node := nodes[index]
	return &node
}

func (s *NodeService) Get(ctx context.Context, id string) (*domain.Node, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("id is required")
	}
	return s.store.GetNode(ctx, id)
}

func (s *NodeService) PreviewImport(_ context.Context, req ImportRequest) (*ImportPreview, error) {
	preview, err := previewImportRequest(req)
	if err != nil {
		return nil, err
	}
	return preview, nil
}

func (s *NodeService) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("id is required")
	}
	node, err := s.store.GetNode(ctx, id)
	if err != nil {
		return err
	}
	if node == nil {
		return errors.New("node not found")
	}
	if node.SourceSubscriptionID != "" && !node.SourceSubscriptionEnabled {
		return ErrNodeLockedBySubscription
	}
	return s.store.SetNodeEnabled(ctx, id, enabled)
}

func (s *NodeService) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("id is required")
	}
	node, err := s.store.GetNode(ctx, id)
	if err != nil {
		return err
	}
	if node == nil {
		return errors.New("node not found")
	}
	if node.SourceSubscriptionID != "" && !node.SourceSubscriptionEnabled {
		return ErrNodeLockedBySubscription
	}
	return s.store.DeleteNode(ctx, id)
}

func (s *NodeService) Check(ctx context.Context, id string) (*NodeCheckResult, error) {
	node, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, errors.New("node not found")
	}
	if node.SourceSubscriptionID != "" && !node.SourceSubscriptionEnabled {
		return nil, ErrNodeLockedBySubscription
	}
	return s.checkNode(ctx, *node)
}

func (s *NodeService) CheckBatch(ctx context.Context, ids []string) ([]NodeCheckResult, error) {
	var nodes []domain.Node
	if len(ids) == 0 {
		items, err := s.List(ctx)
		if err != nil {
			return nil, err
		}
		nodes = selectBatchCheckNodes(items)
	} else {
		nodes = make([]domain.Node, 0, len(ids))
		for _, id := range ids {
			node, err := s.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			if node != nil {
				if node.SourceSubscriptionID != "" && !node.SourceSubscriptionEnabled {
					return nil, ErrNodeLockedBySubscription
				}
				nodes = append(nodes, *node)
			}
		}
	}

	results := make([]NodeCheckResult, 0, len(nodes))
	for _, node := range nodes {
		result, err := s.checkNode(ctx, node)
		if err != nil {
			return nil, err
		}
		results = append(results, *result)
	}
	return results, nil
}

func selectBatchCheckNodes(nodes []domain.Node) []domain.Node {
	out := make([]domain.Node, 0, len(nodes))
	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		if node.SourceSubscriptionID != "" && !node.SourceSubscriptionEnabled {
			continue
		}
		out = append(out, node)
	}
	return out
}

func (s *NodeService) checkNode(ctx context.Context, node domain.Node) (*NodeCheckResult, error) {
	if s.checker == nil {
		return nil, errors.New("node checker is not configured")
	}

	alive, latencyMS, geo, checkErr := s.checker.Check(ctx, node)
	update := NodeRuntimeUpdate{
		Alive:         alive,
		LatencyMS:     latencyMS,
		LastCheckedAt: time.Now().UTC(),
	}
	if checkErr != nil {
		update.LastError = checkErr.Error()
	}
	if err := s.store.UpdateNodeRuntime(ctx, node.ID, update); err != nil {
		return nil, err
	}
	if geo != nil {
		if err := s.store.UpdateNodeGeo(ctx, node.ID, NodeGeoUpdate{
			CountryCode: geo.CountryCode,
			CountryName: geo.CountryName,
			RegionName:  geo.RegionName,
			City:        geo.City,
			ASN:         geo.ASN,
			Provider:    geo.Provider,
			UpdatedAt:   time.Now().UTC(),
		}); err != nil {
			return nil, err
		}
		node.CountryCode = geo.CountryCode
		node.CountryName = geo.CountryName
		node.RegionName = geo.RegionName
		node.City = geo.City
		node.ASN = geo.ASN
		node.Provider = geo.Provider
	}

	node.Alive = alive
	node.LatencyMS = latencyMS
	node.LastCheckedAt = &update.LastCheckedAt
	result := &NodeCheckResult{
		Node:      node,
		Alive:     alive,
		LatencyMS: latencyMS,
	}
	if checkErr != nil {
		result.Error = checkErr.Error()
	}
	return result, nil
}

type ImportRequest struct {
	SubscriptionURL      string       `json:"subscriptionUrl"`
	SourceSubscriptionID string       `json:"sourceSubscriptionId,omitempty"`
	Raw                  string       `json:"raw,omitempty"`
	Nodes                []ImportNode `json:"nodes"`
	PortStart            int          `json:"portStart"`
	PortEnd              int          `json:"portEnd"`
}

type ImportNode struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Server   string         `json:"server"`
	RawPort  int            `json:"port"`
	Protocol string         `json:"protocol"`
	Raw      map[string]any `json:"-"`
}

func (s *NodeService) Import(ctx context.Context, req ImportRequest) ([]domain.Node, error) {
	portStart := req.PortStart
	portEnd := req.PortEnd
	if portStart == 0 {
		portStart = 40000
	}
	if portEnd == 0 {
		portEnd = 55000
	}
	if portStart >= portEnd {
		return nil, errors.New("invalid port range")
	}

	resolvedNodes, _, err := resolveImportProxyConfigs(req)
	if err != nil {
		return nil, err
	}
	if len(resolvedNodes) == 0 {
		return nil, errors.New("no nodes to import")
	}

	used, err := s.store.ListUsedPorts(ctx)
	if err != nil {
		return nil, err
	}
	usedSet := make(map[int]bool, len(used))
	for _, p := range used {
		usedSet[p] = true
	}

	allocated := make([]int, 0, len(resolvedNodes))
	for p := portStart; p <= portEnd && len(allocated) < len(resolvedNodes); p++ {
		if !usedSet[p] {
			allocated = append(allocated, p)
			usedSet[p] = true
		}
	}
	if len(allocated) < len(resolvedNodes) {
		return nil, fmt.Errorf("insufficient available ports in range %d-%d", portStart, portEnd)
	}

	out := make([]domain.Node, 0, len(resolvedNodes))
	records := make([]ImportedNodeRecord, 0, len(resolvedNodes))
	sourceSubscriptionID := strings.TrimSpace(req.SourceSubscriptionID)
	if sourceSubscriptionID == "" && strings.TrimSpace(req.SubscriptionURL) == "" && len(req.Nodes) > 0 {
		sourceSubscriptionID = ManualSubscriptionID
	}
	for i, item := range resolvedNodes {
		n := item.Node
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = fmt.Sprintf("node-%d", i+1)
		}
		proto := strings.TrimSpace(n.Protocol)
		if proto == "" {
			proto = strings.TrimSpace(n.Type)
		}
		if proto == "" {
			proto = "unknown"
		}
		server := strings.TrimSpace(n.Server)
		if server == "" {
			server = "unknown"
		}
		localPort := allocated[i]
		h := sha1.Sum([]byte(fmt.Sprintf("%s|%d", name, localPort)))

		node := domain.Node{
			ID:                   fmt.Sprintf("%x", h[:]),
			Name:                 name,
			Port:                 localPort,
			Protocol:             proto,
			Server:               server,
			Enabled:              true,
			Alive:                false,
			SourceSubscriptionID: sourceSubscriptionID,
		}
		proxyConfig := cloneProxyConfig(item.Proxy)
		proxyConfig["name"] = name
		proxyConfig["server"] = server
		proxyConfig["type"] = proto
		proxyConfig["port"] = n.RawPort
		proxyJSON, err := marshalProxyConfigJSON(proxyConfig)
		if err != nil {
			return nil, err
		}
		out = append(out, node)
		records = append(records, ImportedNodeRecord{
			Node:            node,
			ProxyConfigJSON: proxyJSON,
		})
	}

	if err := s.store.UpsertNodes(ctx, records); err != nil {
		return nil, err
	}

	// Re-read imported nodes from storage so response fields reflect
	// subscription linkage and runtime-derived metadata consistently.
	hydrated := make([]domain.Node, 0, len(out))
	for _, node := range out {
		current, err := s.store.GetNode(ctx, node.ID)
		if err != nil {
			return nil, err
		}
		if current != nil {
			hydrated = append(hydrated, *current)
			continue
		}
		hydrated = append(hydrated, node)
	}
	return hydrated, nil
}

func resolveImportNodesWithFormat(req ImportRequest) ([]ImportNode, string, error) {
	if strings.TrimSpace(req.SubscriptionURL) != "" {
		nodes, err := loadNodesFromSubscription(req.SubscriptionURL)
		return nodes, "订阅链接", err
	}
	if strings.TrimSpace(req.Raw) != "" {
		return parseRawImportNodesWithFormat(req.Raw)
	}
	if len(req.Nodes) > 0 {
		return req.Nodes, "JSON 节点数组", nil
	}
	return nil, "", errors.New("subscriptionUrl、raw 或 nodes 至少需要一个")
}

func previewImportRequest(req ImportRequest) (*ImportPreview, error) {
	if strings.TrimSpace(req.SubscriptionURL) != "" {
		nodes, err := loadNodesFromSubscription(req.SubscriptionURL)
		if err != nil {
			return nil, err
		}
		return buildImportPreview("订阅链接", nodes, nil), nil
	}
	if strings.TrimSpace(req.Raw) != "" {
		return previewRawImportNodes(req.Raw)
	}
	if len(req.Nodes) > 0 {
		return buildImportPreview("JSON 节点数组", req.Nodes, nil), nil
	}
	return nil, errors.New("subscriptionUrl、raw 或 nodes 至少需要一个")
}

func loadNodesFromSubscription(url string) ([]ImportNode, error) {
	client := &http.Client{
		Timeout:   20 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := fetchSubscriptionWithRetry(client, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("subscription status: %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read subscription failed: %w", err)
	}

	nodes, _, err := parseRawImportNodesWithFormat(string(raw))
	if err == nil && len(nodes) > 0 {
		return nodes, nil
	}
	return nil, err
}

func fetchSubscriptionWithRetry(client *http.Client, url string) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		resp, err := client.Get(url)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
	}
	return nil, fmt.Errorf("fetch subscription failed: %w", lastErr)
}

func parseClashProxyNodes(raw string) ([]ImportNode, error) {
	nodes, _, err := parseClashProxyNodesWithIssues(raw)
	return nodes, err
}

func parseClashProxyNodesWithIssues(raw string) ([]ImportNode, []ImportPreviewIssue, error) {
	lines := strings.Split(raw, "\n")
	inProxies := false
	var curr *ImportNode
	parsed := make([]ImportNode, 0)
	issues := make([]ImportPreviewIssue, 0)

	for _, ln := range lines {
		line := strings.TrimRight(ln, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "proxies:") {
			inProxies = true
			continue
		}
		if !inProxies {
			continue
		}
		if !strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "\t") {
			break
		}

		item := strings.TrimSpace(line)
		if strings.HasPrefix(item, "- ") {
			if curr != nil {
				if issue, ok := validateImportNode(*curr); ok {
					issues = append(issues, issue)
				} else {
					parsed = append(parsed, *curr)
				}
			}
			curr = &ImportNode{}
			rest := strings.TrimSpace(strings.TrimPrefix(item, "- "))
			if rest != "" {
				parseKVIntoNode(curr, rest)
			}
			continue
		}
		if curr == nil {
			continue
		}
		parseKVIntoNode(curr, item)
	}
	if curr != nil {
		if issue, ok := validateImportNode(*curr); ok {
			issues = append(issues, issue)
		} else {
			parsed = append(parsed, *curr)
		}
	}
	if len(parsed) == 0 {
		return nil, issues, errors.New("no proxies found")
	}

	return normalizeImportNodes(parsed), issues, nil
}

func parseRawImportNodes(raw string) ([]ImportNode, error) {
	nodes, _, err := parseRawImportNodesWithFormat(raw)
	return nodes, err
}

func parseRawImportNodesWithFormat(raw string) ([]ImportNode, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", errors.New("导入内容不能为空")
	}

	var wrapped struct {
		Nodes []ImportNode `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapped); err == nil && len(wrapped.Nodes) > 0 {
		return normalizeImportNodes(wrapped.Nodes), "JSON 节点数组", nil
	}

	var direct []ImportNode
	if err := json.Unmarshal([]byte(raw), &direct); err == nil && len(direct) > 0 {
		return normalizeImportNodes(direct), "JSON 节点数组", nil
	}

	nodes, err := parseClashProxyNodes(raw)
	if err == nil && len(nodes) > 0 {
		return nodes, "Clash YAML", nil
	}

	nodes, err = parseURIImportNodes(raw)
	if err == nil && len(nodes) > 0 {
		return nodes, "URI 节点列表", nil
	}

	compact := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || r == ' ' {
			return -1
		}
		return r
	}, raw)
	decoded, decErr := decodeBase64Any(compact)
	if decErr != nil {
		if err != nil {
			return nil, "", err
		}
		return nil, "", errors.New("未识别到可导入的节点")
	}

	if err := json.Unmarshal([]byte(decoded), &wrapped); err == nil && len(wrapped.Nodes) > 0 {
		return normalizeImportNodes(wrapped.Nodes), "Base64 JSON 节点数组", nil
	}
	if err := json.Unmarshal([]byte(decoded), &direct); err == nil && len(direct) > 0 {
		return normalizeImportNodes(direct), "Base64 JSON 节点数组", nil
	}

	nodes, err = parseClashProxyNodes(decoded)
	if err == nil && len(nodes) > 0 {
		return nodes, "Base64 Clash YAML", nil
	}

	nodes, err = parseURIImportNodes(decoded)
	if err == nil && len(nodes) > 0 {
		return nodes, "Base64 URI 节点列表", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("解析导入内容失败: %w", err)
	}
	return nil, "", errors.New("未识别到可导入的节点")
}

func normalizeImportNodes(parsed []ImportNode) []ImportNode {
	dedup := make(map[string]int)
	out := make([]ImportNode, 0, len(parsed))
	for i, n := range parsed {
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = fmt.Sprintf("node-%d", i+1)
		}
		key := name
		if cnt, ok := dedup[key]; ok {
			cnt++
			dedup[key] = cnt
			name = fmt.Sprintf("%s-%d", key, cnt)
		} else {
			dedup[key] = 1
		}
		n.Name = name
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func parseURIImportNodes(raw string) ([]ImportNode, error) {
	nodes, _, err := parseURIImportNodesWithIssues(raw)
	return nodes, err
}

func parseURIImportNodesWithIssues(raw string) ([]ImportNode, []ImportPreviewIssue, error) {
	lines := strings.Split(raw, "\n")
	parsed := make([]ImportNode, 0)
	issues := make([]ImportPreviewIssue, 0)
	for _, ln := range lines {
		line := strings.TrimSpace(strings.TrimRight(ln, "\r"))
		if line == "" {
			continue
		}
		node, err := parseURIImportNode(line)
		if err != nil {
			issues = append(issues, ImportPreviewIssue{
				Input:  trimPreviewInput(line),
				Reason: localizeImportIssueReason(err),
			})
			continue
		}
		parsed = append(parsed, node)
	}
	if len(parsed) == 0 {
		return nil, issues, errors.New("no proxies found")
	}
	return normalizeImportNodes(parsed), issues, nil
}

func previewRawImportNodes(raw string) (*ImportPreview, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("导入内容不能为空")
	}

	var wrapped struct {
		Nodes []ImportNode `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapped); err == nil && len(wrapped.Nodes) > 0 {
		return buildImportPreview("JSON 节点数组", wrapped.Nodes, nil), nil
	}

	var direct []ImportNode
	if err := json.Unmarshal([]byte(raw), &direct); err == nil && len(direct) > 0 {
		return buildImportPreview("JSON 节点数组", direct, nil), nil
	}

	if nodes, issues, err := parseClashProxyNodesWithIssues(raw); err == nil && len(nodes) > 0 {
		return buildImportPreview("Clash YAML", nodes, issues), nil
	}

	if nodes, issues, err := parseURIImportNodesWithIssues(raw); err == nil && len(nodes) > 0 {
		return buildImportPreview("URI 节点列表", nodes, issues), nil
	}

	compact := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || r == ' ' {
			return -1
		}
		return r
	}, raw)
	decoded, decErr := decodeBase64Any(compact)
	if decErr != nil {
		return nil, errors.New("未识别到可导入的节点")
	}

	if err := json.Unmarshal([]byte(decoded), &wrapped); err == nil && len(wrapped.Nodes) > 0 {
		return buildImportPreview("Base64 JSON 节点数组", wrapped.Nodes, nil), nil
	}
	if err := json.Unmarshal([]byte(decoded), &direct); err == nil && len(direct) > 0 {
		return buildImportPreview("Base64 JSON 节点数组", direct, nil), nil
	}
	if nodes, issues, err := parseClashProxyNodesWithIssues(decoded); err == nil && len(nodes) > 0 {
		return buildImportPreview("Base64 Clash YAML", nodes, issues), nil
	}
	if nodes, issues, err := parseURIImportNodesWithIssues(decoded); err == nil && len(nodes) > 0 {
		return buildImportPreview("Base64 URI 节点列表", nodes, issues), nil
	}
	return nil, errors.New("未识别到可导入的节点")
}

func buildImportPreview(format string, nodes []ImportNode, issues []ImportPreviewIssue) *ImportPreview {
	items := normalizeImportNodes(nodes)
	if len(items) > 8 {
		items = items[:8]
	}
	if len(issues) > 8 {
		issues = issues[:8]
	}
	return &ImportPreview{
		Format:       format,
		Count:        len(nodes) + len(issues),
		ValidCount:   len(nodes),
		InvalidCount: len(issues),
		Items:        items,
		Issues:       issues,
	}
}

func validateImportNode(node ImportNode) (ImportPreviewIssue, bool) {
	input := strings.TrimSpace(node.Name)
	if input == "" {
		input = trimPreviewInput(node.Server)
	}
	if input == "" {
		input = "未命名节点"
	}
	if strings.TrimSpace(node.Server) == "" {
		return ImportPreviewIssue{Input: input, Reason: "缺少服务地址"}, true
	}
	if node.RawPort <= 0 {
		return ImportPreviewIssue{Input: input, Reason: "缺少远程端口"}, true
	}
	protocol := strings.TrimSpace(node.Protocol)
	if protocol == "" {
		protocol = strings.TrimSpace(node.Type)
	}
	if protocol == "" {
		return ImportPreviewIssue{Input: input, Reason: "缺少节点协议"}, true
	}
	return ImportPreviewIssue{}, false
}

func trimPreviewInput(value string) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= 48 {
		return value
	}
	return string(runes[:48]) + "..."
}

func parseURIImportNode(line string) (ImportNode, error) {
	switch {
	case strings.HasPrefix(line, "vmess://"):
		return parseVMESSNode(line)
	default:
		u, err := url.Parse(line)
		if err != nil {
			return ImportNode{}, errors.New("节点链接格式不正确")
		}
		switch u.Scheme {
		case "trojan", "vless", "ss":
			return parseStandardURINode(u)
		default:
			return ImportNode{}, errors.New("暂不支持的节点协议")
		}
	}
}

func parseStandardURINode(u *url.URL) (ImportNode, error) {
	name, _ := url.QueryUnescape(u.Fragment)
	host := u.Hostname()
	portStr := u.Port()

	if u.Scheme == "ss" && host == "" && u.Opaque != "" {
		decoded, err := decodeBase64Any(strings.Split(u.Opaque, "?")[0])
		if err == nil && strings.Contains(decoded, "@") {
			ssURL, parseErr := url.Parse("ss://" + decoded)
			if parseErr == nil {
				host = ssURL.Hostname()
				portStr = ssURL.Port()
			}
		}
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || host == "" {
		return ImportNode{}, errors.New("节点链接缺少服务地址或端口")
	}

	return ImportNode{
		Name:     name,
		Type:     u.Scheme,
		Server:   host,
		RawPort:  port,
		Protocol: u.Scheme,
	}, nil
}

func parseVMESSNode(line string) (ImportNode, error) {
	payload, err := decodeBase64Any(strings.TrimPrefix(line, "vmess://"))
	if err != nil {
		return ImportNode{}, errors.New("vmess 节点内容不是有效的 Base64")
	}
	var raw struct {
		Name string `json:"ps"`
		Host string `json:"add"`
		Port string `json:"port"`
	}
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return ImportNode{}, errors.New("vmess 节点内容不是有效的 JSON")
	}
	port, err := strconv.Atoi(strings.TrimSpace(raw.Port))
	if err != nil || strings.TrimSpace(raw.Host) == "" {
		return ImportNode{}, errors.New("vmess 节点缺少服务地址或端口")
	}
	return ImportNode{
		Name:     strings.TrimSpace(raw.Name),
		Type:     "vmess",
		Server:   strings.TrimSpace(raw.Host),
		RawPort:  port,
		Protocol: "vmess",
	}, nil
}

func decodeBase64Any(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, "=") + strings.Repeat("=", (4-len(raw)%4)%4)
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		decoded, err := enc.DecodeString(raw)
		if err == nil {
			return string(decoded), nil
		}
	}
	return "", errors.New("不是有效的 Base64 内容")
}

func localizeImportIssueReason(err error) string {
	if err == nil {
		return "解析失败"
	}
	return err.Error()
}

func parseKVIntoNode(n *ImportNode, kv string) {
	idx := strings.Index(kv, ":")
	if idx <= 0 {
		return
	}
	key := strings.TrimSpace(kv[:idx])
	val := strings.TrimSpace(kv[idx+1:])
	val = strings.Trim(val, `"'`)

	switch key {
	case "name":
		n.Name = val
	case "type":
		n.Type = val
	case "protocol":
		n.Protocol = val
	case "server":
		n.Server = val
	case "port":
		if p, err := strconv.Atoi(val); err == nil {
			n.RawPort = p
		}
	}
}
