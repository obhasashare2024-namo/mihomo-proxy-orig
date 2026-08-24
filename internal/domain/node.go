package domain

import "time"

type Node struct {
	ID                        string     `json:"id"`
	Name                      string     `json:"name"`
	Port                      int        `json:"port"`
	Protocol                  string     `json:"protocol"`
	Server                    string     `json:"server"`
	Enabled                   bool       `json:"enabled"`
	Alive                     bool       `json:"alive"`
	LatencyMS                 *int       `json:"latencyMs,omitempty"`
	LastCheckedAt             *time.Time `json:"lastCheckedAt,omitempty"`
	SourceSubscriptionID      string     `json:"sourceSubscriptionId,omitempty"`
	SourceSubscriptionName    string     `json:"sourceSubscriptionName,omitempty"`
	SourceSubscriptionEnabled bool       `json:"sourceSubscriptionEnabled"`
	CountryCode               string     `json:"countryCode,omitempty"`
	CountryName               string     `json:"countryName,omitempty"`
	RegionName                string     `json:"regionName,omitempty"`
	City                      string     `json:"city,omitempty"`
	ASN                       string     `json:"asn,omitempty"`
	Provider                  string     `json:"provider,omitempty"`
}
