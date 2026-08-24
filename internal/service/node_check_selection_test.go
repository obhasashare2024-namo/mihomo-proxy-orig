package service

import (
	"testing"

	"mihomo-proxy/internal/domain"
)

func TestSelectBatchCheckNodesOnlyReturnsEnabledAndOperableNodes(t *testing.T) {
	nodes := []domain.Node{
		{ID: "enabled-manual", Enabled: true},
		{ID: "disabled-node", Enabled: false},
		{ID: "enabled-sub", Enabled: true, SourceSubscriptionID: "sub-1", SourceSubscriptionEnabled: true},
		{ID: "disabled-sub", Enabled: true, SourceSubscriptionID: "sub-2", SourceSubscriptionEnabled: false},
	}

	selected := selectBatchCheckNodes(nodes)
	if len(selected) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(selected))
	}
	if selected[0].ID != "enabled-manual" || selected[1].ID != "enabled-sub" {
		t.Fatalf("unexpected selection order: %#v", selected)
	}
}

func TestSelectNodesForSchedulerRunNowIgnoresBatchSize(t *testing.T) {
	nodes := []domain.Node{
		{ID: "node-1", Enabled: true},
		{ID: "node-2", Enabled: true},
		{ID: "node-3", Enabled: true},
	}

	selected := selectNodesForScheduler(nodes, NodeCheckSettings{
		EnabledOnly: true,
		BatchSize:   1,
	}, false)

	if len(selected) != 3 {
		t.Fatalf("expected run-now to select all eligible nodes, got %d", len(selected))
	}
}

func TestSelectNodesForSchedulerAutomaticRespectsBatchSize(t *testing.T) {
	nodes := []domain.Node{
		{ID: "node-1", Enabled: true},
		{ID: "node-2", Enabled: true},
		{ID: "node-3", Enabled: true},
	}

	selected := selectNodesForScheduler(nodes, NodeCheckSettings{
		EnabledOnly: true,
		BatchSize:   2,
	}, true)

	if len(selected) != 2 {
		t.Fatalf("expected automatic run to respect batch size, got %d", len(selected))
	}
	if selected[0].ID != "node-1" || selected[1].ID != "node-2" {
		t.Fatalf("unexpected automatic selection: %#v", selected)
	}
}
