package domain

import "time"

type ProxySession struct {
	ID            string     `json:"id"`
	NodeID        string     `json:"nodeId,omitempty"`
	NodeName      string     `json:"nodeName,omitempty"`
	NodePort      int        `json:"nodePort,omitempty"`
	RoutePort     int        `json:"routePort,omitempty"`
	NodeGroupID   int        `json:"nodeGroupId,omitempty"`
	NodeGroupName string     `json:"nodeGroupName,omitempty"`
	NodeGroupStrategy string  `json:"nodeGroupStrategy,omitempty"`
	ClientKey     string     `json:"clientKey,omitempty"`
	Protocol      string     `json:"protocol"`
	TargetHost    string     `json:"targetHost,omitempty"`
	TargetPort    int        `json:"targetPort,omitempty"`
	Method        string     `json:"method,omitempty"`
	Status        string     `json:"status"`
	StatusCode    *int       `json:"statusCode,omitempty"`
	DurationMS    int        `json:"durationMs"`
	RequestBytes  int64      `json:"requestBytes"`
	ResponseBytes int64      `json:"responseBytes"`
	TotalBytes    int64      `json:"totalBytes"`
	Error         string     `json:"error,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	EndedAt       *time.Time `json:"endedAt,omitempty"`
}

type NodeUsageStat struct {
	NodeID                 string     `json:"nodeId"`
	NodeName               string     `json:"nodeName"`
	NodePort               int        `json:"nodePort"`
	Protocol               string     `json:"protocol,omitempty"`
	SourceSubscriptionName string     `json:"sourceSubscriptionName,omitempty"`
	RequestCount           int        `json:"requestCount"`
	SuccessCount           int        `json:"successCount"`
	FailureCount           int        `json:"failureCount"`
	RequestBytes           int64      `json:"requestBytes"`
	ResponseBytes          int64      `json:"responseBytes"`
	TotalBytes             int64      `json:"totalBytes"`
	LastUsedAt             *time.Time `json:"lastUsedAt,omitempty"`
}
