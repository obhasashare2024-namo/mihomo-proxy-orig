package service

import (
	"testing"

	"mihomo-proxy/internal/domain"
)

func TestNextAvailableNodeGroupPortSkipsUsedNodeAndGroupPorts(t *testing.T) {
	groups := []domain.NodeGroup{
		{Port: 56000},
		{Port: 56002},
	}
	nodes := []domain.Node{
		{Port: 56001},
		{Port: 40001},
	}

	port, ok := nextAvailableNodeGroupPort(groups, nodes, 56000, 56005)
	if !ok {
		t.Fatal("expected available port")
	}
	if port != 56003 {
		t.Fatalf("expected 56003, got %d", port)
	}
}

func TestNextAvailableNodeGroupPortReturnsFalseWhenExhausted(t *testing.T) {
	groups := []domain.NodeGroup{
		{Port: 56000},
		{Port: 56001},
	}
	nodes := []domain.Node{
		{Port: 56002},
	}

	_, ok := nextAvailableNodeGroupPort(groups, nodes, 56000, 56002)
	if ok {
		t.Fatal("expected no available port")
	}
}
