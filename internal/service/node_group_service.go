package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
)

const (
	NodeGroupTypeProxyPortGroup = "proxy_port_group"
	NodeGroupStrategyRandom     = "random"
	NodeGroupStrategyRoundRobin = "round_robin"
	NodeGroupStrategyFailover   = "failover"
	NodeGroupStrategySticky     = "sticky"
	NodeGroupAutoPortStart      = 56000
	NodeGroupAutoPortEnd        = 65000
)

var ErrNodeGroupNotFound = errors.New("node group not found")

type NodeGroupStore interface {
	ListNodeGroups(ctx context.Context) ([]domain.NodeGroup, error)
	GetNodeGroup(ctx context.Context, id int) (*domain.NodeGroup, error)
	CreateNodeGroup(ctx context.Context, group domain.NodeGroup) (*domain.NodeGroup, error)
	UpdateNodeGroup(ctx context.Context, group domain.NodeGroup) (*domain.NodeGroup, error)
	DeleteNodeGroup(ctx context.Context, id int) error
	ListNodeGroupNodeIDs(ctx context.Context, id int) ([]string, error)
	ReplaceNodeGroupNodes(ctx context.Context, id int, nodeIDs []string) error
	GetNodeGroupUsageSummary(ctx context.Context, id int, startAt time.Time) (domain.NodeGroupUsageSummary, error)
	ListNodeGroupNodeUsageStats(ctx context.Context, id int, startAt time.Time) ([]domain.NodeGroupNodeUsageStat, error)
	ListRecentNodeGroupRoutes(ctx context.Context, id int, limit int) ([]domain.ProxySession, error)
}

type NodeGroupNodeReader interface {
	List(ctx context.Context) ([]domain.Node, error)
}

type CreateNodeGroupRequest struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Enabled  bool   `json:"enabled"`
	Strategy string `json:"strategy"`
}

type UpdateNodeGroupRequest struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Enabled  bool   `json:"enabled"`
	Strategy string `json:"strategy"`
}

type UpdateNodeGroupNodesRequest struct {
	NodeIDs []string `json:"nodeIds"`
}

type NodeGroupDetail struct {
	Group     domain.NodeGroup                 `json:"group"`
	NodeIDs   []string                         `json:"nodeIds"`
	Nodes     []domain.Node                    `json:"nodes"`
	Stats24h  domain.NodeGroupUsageSummary     `json:"stats24h"`
	NodeStats []domain.NodeGroupNodeUsageStat  `json:"nodeStats"`
	RecentRoutes []domain.ProxySession         `json:"recentRoutes"`
}

type NodeGroupService struct {
	store      NodeGroupStore
	nodeReader NodeGroupNodeReader
}

func NewNodeGroupService(store NodeGroupStore, nodeReader NodeGroupNodeReader) *NodeGroupService {
	return &NodeGroupService{store: store, nodeReader: nodeReader}
}

func (s *NodeGroupService) List(ctx context.Context) ([]domain.NodeGroup, error) {
	groups, err := s.store.ListNodeGroups(ctx)
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().UTC().Add(-24 * time.Hour)
	for index := range groups {
		stats, err := s.store.GetNodeGroupUsageSummary(ctx, groups[index].ID, cutoff)
		if err != nil {
			return nil, err
		}
		groups[index].RequestCount24h = stats.RequestCount
		groups[index].SuccessCount24h = stats.SuccessCount
		groups[index].FailureCount24h = stats.FailureCount
		groups[index].LastUsedAt = stats.LastUsedAt
	}
	return groups, nil
}

func (s *NodeGroupService) GetDetail(ctx context.Context, id int) (*NodeGroupDetail, error) {
	group, err := s.store.GetNodeGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrNodeGroupNotFound
	}
	return s.buildDetail(ctx, *group)
}

func (s *NodeGroupService) Create(ctx context.Context, req CreateNodeGroupRequest) (*domain.NodeGroup, error) {
	port := req.Port
	if port == 0 {
		var err error
		port, err = s.allocatePort(ctx)
		if err != nil {
			return nil, err
		}
	}
	if err := s.validate(ctx, req.Name, port, req.Strategy, 0); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	group := domain.NodeGroup{
		Name:      strings.TrimSpace(req.Name),
		Type:      NodeGroupTypeProxyPortGroup,
		Port:      port,
		Enabled:   req.Enabled,
		Strategy:  normalizeNodeGroupStrategy(req.Strategy),
		CreatedAt: now,
		UpdatedAt: now,
	}
	return s.store.CreateNodeGroup(ctx, group)
}

func (s *NodeGroupService) Update(ctx context.Context, id int, req UpdateNodeGroupRequest) (*domain.NodeGroup, error) {
	group, err := s.store.GetNodeGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrNodeGroupNotFound
	}
	if err := s.validate(ctx, req.Name, req.Port, req.Strategy, id); err != nil {
		return nil, err
	}
	group.Name = strings.TrimSpace(req.Name)
	group.Port = req.Port
	group.Enabled = req.Enabled
	group.Strategy = normalizeNodeGroupStrategy(req.Strategy)
	group.UpdatedAt = time.Now().UTC()
	return s.store.UpdateNodeGroup(ctx, *group)
}

func (s *NodeGroupService) Delete(ctx context.Context, id int) error {
	group, err := s.store.GetNodeGroup(ctx, id)
	if err != nil {
		return err
	}
	if group == nil {
		return ErrNodeGroupNotFound
	}
	return s.store.DeleteNodeGroup(ctx, id)
}

func (s *NodeGroupService) ReplaceNodes(ctx context.Context, id int, nodeIDs []string) (*NodeGroupDetail, error) {
	group, err := s.store.GetNodeGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrNodeGroupNotFound
	}

	availableNodes, err := s.nodeReader.List(ctx)
	if err != nil {
		return nil, err
	}
	valid := make(map[string]domain.Node, len(availableNodes))
	for _, node := range availableNodes {
		valid[node.ID] = node
	}

	normalized := make([]string, 0, len(nodeIDs))
	seen := make(map[string]struct{}, len(nodeIDs))
	for _, rawID := range nodeIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		if _, ok := valid[id]; !ok {
			return nil, errors.New("包含不存在的节点")
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}

	if err := s.store.ReplaceNodeGroupNodes(ctx, id, normalized); err != nil {
		return nil, err
	}
	group, err = s.store.GetNodeGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrNodeGroupNotFound
	}
	return s.buildDetail(ctx, *group)
}

func (s *NodeGroupService) buildDetail(ctx context.Context, group domain.NodeGroup) (*NodeGroupDetail, error) {
	nodeIDs, err := s.store.ListNodeGroupNodeIDs(ctx, group.ID)
	if err != nil {
		return nil, err
	}
	allNodes, err := s.nodeReader.List(ctx)
	if err != nil {
		return nil, err
	}
	selectedNodes := make([]domain.Node, 0, len(nodeIDs))
	order := make(map[string]int, len(nodeIDs))
	for index, id := range nodeIDs {
		order[id] = index
	}
	for _, node := range allNodes {
		if _, ok := order[node.ID]; ok {
			selectedNodes = append(selectedNodes, node)
		}
	}
	slices.SortFunc(selectedNodes, func(a, b domain.Node) int {
		return order[a.ID] - order[b.ID]
	})
	cutoff := time.Now().UTC().Add(-24 * time.Hour)
	stats, err := s.store.GetNodeGroupUsageSummary(ctx, group.ID, cutoff)
	if err != nil {
		return nil, err
	}
	nodeStats, err := s.store.ListNodeGroupNodeUsageStats(ctx, group.ID, cutoff)
	if err != nil {
		return nil, err
	}
	recentRoutes, err := s.store.ListRecentNodeGroupRoutes(ctx, group.ID, 8)
	if err != nil {
		return nil, err
	}
	group.RequestCount24h = stats.RequestCount
	group.SuccessCount24h = stats.SuccessCount
	group.FailureCount24h = stats.FailureCount
	group.LastUsedAt = stats.LastUsedAt
	return &NodeGroupDetail{
		Group:     group,
		NodeIDs:   nodeIDs,
		Nodes:     selectedNodes,
		Stats24h:  stats,
		NodeStats: nodeStats,
		RecentRoutes: recentRoutes,
	}, nil
}

func (s *NodeGroupService) validate(ctx context.Context, name string, port int, strategy string, currentID int) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("分组名称不能为空")
	}
	if port <= 0 || port > 65535 {
		return errors.New("分组端口必须在 1 到 65535 之间")
	}
	if !isSupportedNodeGroupStrategy(strategy) {
		return errors.New("分组策略无效")
	}

	groups, err := s.store.ListNodeGroups(ctx)
	if err != nil {
		return err
	}
	for _, group := range groups {
		if group.ID != currentID && strings.EqualFold(strings.TrimSpace(group.Name), name) {
			return errors.New("分组名称已存在")
		}
		if group.ID != currentID && group.Port == port {
			return errors.New("分组端口已存在")
		}
	}

	nodes, err := s.nodeReader.List(ctx)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if node.Port == port {
			return errors.New("分组端口不能与节点端口重复")
		}
	}
	return nil
}

func (s *NodeGroupService) allocatePort(ctx context.Context) (int, error) {
	groups, err := s.store.ListNodeGroups(ctx)
	if err != nil {
		return 0, err
	}
	nodes, err := s.nodeReader.List(ctx)
	if err != nil {
		return 0, err
	}
	if port, ok := nextAvailableNodeGroupPort(groups, nodes, NodeGroupAutoPortStart, NodeGroupAutoPortEnd); ok {
		return port, nil
	}
	return 0, errors.New("自动分配分组端口失败：56000-65000 范围已用尽")
}

func nextAvailableNodeGroupPort(groups []domain.NodeGroup, nodes []domain.Node, start, end int) (int, bool) {
	used := make(map[int]struct{}, len(groups)+len(nodes))
	for _, group := range groups {
		if group.Port > 0 {
			used[group.Port] = struct{}{}
		}
	}
	for _, node := range nodes {
		if node.Port > 0 {
			used[node.Port] = struct{}{}
		}
	}
	for port := start; port <= end; port++ {
		if _, ok := used[port]; !ok {
			return port, true
		}
	}
	return 0, false
}

func normalizeNodeGroupStrategy(strategy string) string {
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if strategy == "" {
		return NodeGroupStrategyRandom
	}
	return strategy
}

func isSupportedNodeGroupStrategy(strategy string) bool {
	switch normalizeNodeGroupStrategy(strategy) {
	case NodeGroupStrategyRandom, NodeGroupStrategyRoundRobin, NodeGroupStrategyFailover, NodeGroupStrategySticky:
		return true
	default:
		return false
	}
}
