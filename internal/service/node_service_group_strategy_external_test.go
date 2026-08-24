package service_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"mihomo-proxy/internal/domain"
	reposqlite "mihomo-proxy/internal/repo/sqlite"
	"mihomo-proxy/internal/service"
)

func TestNodeServiceByPortPrefersAliveGroupNodeForRandom(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)
	nodeSvc := service.NewNodeService(repo, nil)

	mustUpsertNodes(t, ctx, repo, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-alive",
				Name:     "node-alive",
				Port:     40021,
				Protocol: "trojan",
				Server:   "alive.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-alive","type":"trojan","server":"alive.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-offline",
				Name:     "node-offline",
				Port:     40022,
				Protocol: "trojan",
				Server:   "offline.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-offline","type":"trojan","server":"offline.example.com","port":443}`,
		},
	})
	mustUpdateRuntime(t, ctx, repo, "node-alive", true)
	mustUpdateRuntime(t, ctx, repo, "node-offline", false)

	group := mustCreateGroup(t, ctx, repo, "group-random", 45410, service.NodeGroupStrategyRandom)
	mustReplaceGroupNodes(t, ctx, repo, group.ID, []string{"node-alive", "node-offline"})

	node, err := nodeSvc.ByPort(ctx, 45410)
	if err != nil {
		t.Fatalf("resolve node by group port failed: %v", err)
	}
	if node == nil {
		t.Fatal("expected node for group port")
	}
	if node.ID != "node-alive" {
		t.Fatalf("expected alive node, got %q", node.ID)
	}
}

func TestNodeServiceByPortRoundRobinCyclesGroupNodes(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)
	nodeSvc := service.NewNodeService(repo, nil)

	mustUpsertNodes(t, ctx, repo, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-1",
				Name:     "node-1",
				Port:     40031,
				Protocol: "trojan",
				Server:   "node-1.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-1","type":"trojan","server":"node-1.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-2",
				Name:     "node-2",
				Port:     40032,
				Protocol: "trojan",
				Server:   "node-2.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-2","type":"trojan","server":"node-2.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-3",
				Name:     "node-3",
				Port:     40033,
				Protocol: "trojan",
				Server:   "node-3.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-3","type":"trojan","server":"node-3.example.com","port":443}`,
		},
	})

	group := mustCreateGroup(t, ctx, repo, "group-rr", 45411, service.NodeGroupStrategyRoundRobin)
	mustReplaceGroupNodes(t, ctx, repo, group.ID, []string{"node-1", "node-2", "node-3"})

	expectIDs := []string{"node-1", "node-2", "node-3", "node-1"}
	for index, expectedID := range expectIDs {
		node, err := nodeSvc.ByPort(ctx, 45411)
		if err != nil {
			t.Fatalf("round robin resolve #%d failed: %v", index+1, err)
		}
		if node == nil {
			t.Fatalf("round robin resolve #%d returned nil", index+1)
		}
		if node.ID != expectedID {
			t.Fatalf("round robin resolve #%d expected %q, got %q", index+1, expectedID, node.ID)
		}
	}
}

func TestNodeServiceByPortFailoverPicksFirstAliveNodeInOrder(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)
	nodeSvc := service.NewNodeService(repo, nil)

	mustUpsertNodes(t, ctx, repo, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-1",
				Name:     "node-1",
				Port:     40041,
				Protocol: "trojan",
				Server:   "node-1.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-1","type":"trojan","server":"node-1.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-2",
				Name:     "node-2",
				Port:     40042,
				Protocol: "trojan",
				Server:   "node-2.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-2","type":"trojan","server":"node-2.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-3",
				Name:     "node-3",
				Port:     40043,
				Protocol: "trojan",
				Server:   "node-3.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-3","type":"trojan","server":"node-3.example.com","port":443}`,
		},
	})
	mustUpdateRuntime(t, ctx, repo, "node-1", false)
	mustUpdateRuntime(t, ctx, repo, "node-2", true)
	mustUpdateRuntime(t, ctx, repo, "node-3", true)

	group := mustCreateGroup(t, ctx, repo, "group-failover", 45412, service.NodeGroupStrategyFailover)
	mustReplaceGroupNodes(t, ctx, repo, group.ID, []string{"node-1", "node-2", "node-3"})

	node, err := nodeSvc.ByPort(ctx, 45412)
	if err != nil {
		t.Fatalf("failover resolve failed: %v", err)
	}
	if node == nil {
		t.Fatal("expected node for failover group port")
	}
	if node.ID != "node-2" {
		t.Fatalf("expected failover to pick node-2, got %q", node.ID)
	}
}

func TestNodeServiceByPortFailoverFallsBackToFirstNodeWhenAllOffline(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)
	nodeSvc := service.NewNodeService(repo, nil)

	mustUpsertNodes(t, ctx, repo, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-a",
				Name:     "node-a",
				Port:     40051,
				Protocol: "trojan",
				Server:   "node-a.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-a","type":"trojan","server":"node-a.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-b",
				Name:     "node-b",
				Port:     40052,
				Protocol: "trojan",
				Server:   "node-b.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-b","type":"trojan","server":"node-b.example.com","port":443}`,
		},
	})
	mustUpdateRuntime(t, ctx, repo, "node-a", false)
	mustUpdateRuntime(t, ctx, repo, "node-b", false)

	group := mustCreateGroup(t, ctx, repo, "group-failover-offline", 45413, service.NodeGroupStrategyFailover)
	mustReplaceGroupNodes(t, ctx, repo, group.ID, []string{"node-a", "node-b"})

	node, err := nodeSvc.ByPort(ctx, 45413)
	if err != nil {
		t.Fatalf("failover resolve when all offline failed: %v", err)
	}
	if node == nil {
		t.Fatal("expected node for failover fallback")
	}
	if node.ID != "node-a" {
		t.Fatalf("expected failover fallback to first node, got %q", node.ID)
	}
}

func TestNodeServiceStickyKeepsSameNodeForSameClient(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)
	nodeSvc := service.NewNodeService(repo, nil)

	mustUpsertNodes(t, ctx, repo, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-s1",
				Name:     "node-s1",
				Port:     40061,
				Protocol: "trojan",
				Server:   "node-s1.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-s1","type":"trojan","server":"node-s1.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-s2",
				Name:     "node-s2",
				Port:     40062,
				Protocol: "trojan",
				Server:   "node-s2.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-s2","type":"trojan","server":"node-s2.example.com","port":443}`,
		},
	})
	mustUpdateRuntime(t, ctx, repo, "node-s1", true)
	mustUpdateRuntime(t, ctx, repo, "node-s2", true)

	group := mustCreateGroup(t, ctx, repo, "group-sticky", 45414, service.NodeGroupStrategySticky)
	mustReplaceGroupNodes(t, ctx, repo, group.ID, []string{"node-s1", "node-s2"})

	first, err := nodeSvc.ResolveRouteByPortForClient(ctx, 45414, "127.0.0.1")
	if err != nil {
		t.Fatalf("sticky first resolve failed: %v", err)
	}
	if first == nil {
		t.Fatal("expected sticky route")
	}
	second, err := nodeSvc.ResolveRouteByPortForClient(ctx, 45414, "127.0.0.1")
	if err != nil {
		t.Fatalf("sticky second resolve failed: %v", err)
	}
	if second == nil {
		t.Fatal("expected sticky route on second resolve")
	}
	if first.Node.ID != second.Node.ID {
		t.Fatalf("expected sticky to keep same node, got %q then %q", first.Node.ID, second.Node.ID)
	}
}

func TestNodeServiceStickyReassignsWhenStickyNodeBecomesUnavailable(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)
	nodeSvc := service.NewNodeService(repo, nil)

	mustUpsertNodes(t, ctx, repo, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-sticky-a",
				Name:     "node-sticky-a",
				Port:     40071,
				Protocol: "trojan",
				Server:   "node-sticky-a.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-sticky-a","type":"trojan","server":"node-sticky-a.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-sticky-b",
				Name:     "node-sticky-b",
				Port:     40072,
				Protocol: "trojan",
				Server:   "node-sticky-b.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-sticky-b","type":"trojan","server":"node-sticky-b.example.com","port":443}`,
		},
	})
	mustUpdateRuntime(t, ctx, repo, "node-sticky-a", true)
	mustUpdateRuntime(t, ctx, repo, "node-sticky-b", true)

	group := mustCreateGroup(t, ctx, repo, "group-sticky-reassign", 45415, service.NodeGroupStrategySticky)
	mustReplaceGroupNodes(t, ctx, repo, group.ID, []string{"node-sticky-a", "node-sticky-b"})

	first, err := nodeSvc.ResolveRouteByPortForClient(ctx, 45415, "127.0.0.2")
	if err != nil {
		t.Fatalf("sticky initial resolve failed: %v", err)
	}
	if first == nil {
		t.Fatal("expected sticky route")
	}

	mustUpdateRuntime(t, ctx, repo, first.Node.ID, false)
	second, err := nodeSvc.ResolveRouteByPortForClient(ctx, 45415, "127.0.0.2")
	if err != nil {
		t.Fatalf("sticky reassignment resolve failed: %v", err)
	}
	if second == nil {
		t.Fatal("expected sticky route after reassignment")
	}
	if second.Node.ID == first.Node.ID {
		t.Fatalf("expected sticky to reassign away from unavailable node %q", first.Node.ID)
	}
}

func newTestNodeRepository(t *testing.T) *reposqlite.NodeRepository {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "proxy.db")
	repo, err := reposqlite.NewNodeRepository(dbPath)
	if err != nil {
		t.Fatalf("new node repository failed: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.Close()
	})
	return repo
}

func mustUpsertNodes(t *testing.T, ctx context.Context, repo *reposqlite.NodeRepository, records []service.ImportedNodeRecord) {
	t.Helper()
	if err := repo.UpsertNodes(ctx, records); err != nil {
		t.Fatalf("upsert nodes failed: %v", err)
	}
}

func mustUpdateRuntime(t *testing.T, ctx context.Context, repo *reposqlite.NodeRepository, nodeID string, alive bool) {
	t.Helper()
	now := time.Now().UTC()
	if err := repo.UpdateNodeRuntime(ctx, nodeID, service.NodeRuntimeUpdate{
		Alive:         alive,
		LastCheckedAt: now,
	}); err != nil {
		t.Fatalf("update node runtime failed: %v", err)
	}
}

func mustCreateGroup(t *testing.T, ctx context.Context, repo *reposqlite.NodeRepository, name string, port int, strategy string) *domain.NodeGroup {
	t.Helper()
	now := time.Now().UTC()
	group, err := repo.CreateNodeGroup(ctx, domain.NodeGroup{
		Name:      name,
		Type:      service.NodeGroupTypeProxyPortGroup,
		Port:      port,
		Enabled:   true,
		Strategy:  strategy,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create node group failed: %v", err)
	}
	return group
}

func mustReplaceGroupNodes(t *testing.T, ctx context.Context, repo *reposqlite.NodeRepository, groupID int, nodeIDs []string) {
	t.Helper()
	if err := repo.ReplaceNodeGroupNodes(ctx, groupID, nodeIDs); err != nil {
		t.Fatalf("replace node group nodes failed: %v", err)
	}
}
