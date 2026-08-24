package domain

import "time"

type Subscription struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	URL            string     `json:"url"`
	NodeCount      int        `json:"nodeCount"`
	Enabled        bool       `json:"enabled"`
	PortStart      int        `json:"portStart"`
	PortEnd        int        `json:"portEnd"`
	LastImportedAt *time.Time `json:"lastImportedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}
