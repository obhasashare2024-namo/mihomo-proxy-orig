package domain

import "time"

type NodeGroup struct {
	ID               int       `json:"id"`
	Name             string    `json:"name"`
	Type             string    `json:"type,omitempty"`
	Port             int       `json:"port"`
	Enabled          bool      `json:"enabled"`
	Strategy         string    `json:"strategy"`
	NodeCount        int       `json:"nodeCount"`
	EnabledNodeCount int       `json:"enabledNodeCount"`
	AliveNodeCount   int       `json:"aliveNodeCount"`
	RequestCount24h  int       `json:"requestCount24h"`
	SuccessCount24h  int       `json:"successCount24h"`
	FailureCount24h  int       `json:"failureCount24h"`
	LastUsedAt       *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type NodeGroupUsageSummary struct {
	RequestCount int        `json:"requestCount"`
	SuccessCount int        `json:"successCount"`
	FailureCount int        `json:"failureCount"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
}

type NodeGroupNodeUsageStat struct {
	NodeID       string     `json:"nodeId"`
	NodePort     int        `json:"nodePort"`
	RequestCount int        `json:"requestCount"`
	SuccessCount int        `json:"successCount"`
	FailureCount int        `json:"failureCount"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
}
