package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"
)

func TestGetNodeGroupByPortReturnsEnabledGroup(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)

	if err := repo.UpsertNodes(ctx, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-enabled",
				Name:     "node-enabled",
				Port:     40001,
				Protocol: "trojan",
				Server:   "enabled.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-enabled","type":"trojan","server":"enabled.example.com","port":443}`,
		},
		{
			Node: domain.Node{
				ID:       "node-disabled",
				Name:     "node-disabled",
				Port:     40002,
				Protocol: "trojan",
				Server:   "disabled.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-disabled","type":"trojan","server":"disabled.example.com","port":443}`,
		},
	}); err != nil {
		t.Fatalf("upsert nodes failed: %v", err)
	}
	if err := repo.SetNodeEnabled(ctx, "node-disabled", false); err != nil {
		t.Fatalf("disable node failed: %v", err)
	}

	now := time.Now().UTC()
	group, err := repo.CreateNodeGroup(ctx, domain.NodeGroup{
		Name:      "group-a",
		Type:      service.NodeGroupTypeProxyPortGroup,
		Port:      45400,
		Enabled:   true,
		Strategy:  service.NodeGroupStrategyRandom,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create node group failed: %v", err)
	}
	if err := repo.ReplaceNodeGroupNodes(ctx, group.ID, []string{"node-enabled", "node-disabled"}); err != nil {
		t.Fatalf("replace node group nodes failed: %v", err)
	}

	resolvedGroup, err := repo.GetNodeGroupByPort(ctx, 45400)
	if err != nil {
		t.Fatalf("get node group by port failed: %v", err)
	}
	if resolvedGroup == nil {
		t.Fatal("expected group for group port")
	}
	if resolvedGroup.ID != group.ID {
		t.Fatalf("expected group id %d, got %d", group.ID, resolvedGroup.ID)
	}
}

func TestListRoutableNodesByGroupIDSkipsDisabledNodes(t *testing.T) {
	ctx := context.Background()
	repo := newTestNodeRepository(t)

	if err := repo.UpsertNodes(ctx, []service.ImportedNodeRecord{
		{
			Node: domain.Node{
				ID:       "node-a",
				Name:     "node-a",
				Port:     40011,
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
				Port:     40012,
				Protocol: "trojan",
				Server:   "node-b.example.com",
				Enabled:  true,
			},
			ProxyConfigJSON: `{"name":"node-b","type":"trojan","server":"node-b.example.com","port":443}`,
		},
	}); err != nil {
		t.Fatalf("upsert nodes failed: %v", err)
	}
	if err := repo.SetNodeEnabled(ctx, "node-b", false); err != nil {
		t.Fatalf("disable node failed: %v", err)
	}

	now := time.Now().UTC()
	group, err := repo.CreateNodeGroup(ctx, domain.NodeGroup{
		Name:      "group-disabled",
		Type:      service.NodeGroupTypeProxyPortGroup,
		Port:      45401,
		Enabled:   true,
		Strategy:  service.NodeGroupStrategyRandom,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create node group failed: %v", err)
	}
	if err := repo.ReplaceNodeGroupNodes(ctx, group.ID, []string{"node-a", "node-b"}); err != nil {
		t.Fatalf("replace node group nodes failed: %v", err)
	}

	nodes, err := repo.ListRoutableNodesByGroupID(ctx, group.ID)
	if err != nil {
		t.Fatalf("list routable nodes by group id failed: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 routable node, got %d", len(nodes))
	}
	if nodes[0].ID != "node-a" {
		t.Fatalf("expected node-a, got %q", nodes[0].ID)
	}
}

func newTestNodeRepository(t *testing.T) *NodeRepository {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "proxy.db")
	repo, err := NewNodeRepository(dbPath)
	if err != nil {
		t.Fatalf("new node repository failed: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.Close()
	})
	return repo
}
