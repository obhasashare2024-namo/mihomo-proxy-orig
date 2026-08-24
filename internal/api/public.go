package api

import (
	"math/rand"
	"net/http"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
)

type publicProxyItem struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Port             int    `json:"port"`
	Protocol         string `json:"protocol"`
	Alive            bool   `json:"alive"`
	LatencyMS        *int   `json:"latencyMs,omitempty"`
	Location         string `json:"location,omitempty"`
	SubscriptionName string `json:"subscriptionName,omitempty"`
}

type publicProxyResolveResponse struct {
	RequestedID string          `json:"requestedId"`
	ResolvedID  string          `json:"resolvedId,omitempty"`
	Fallback    string          `json:"fallback"`
	Reason      string          `json:"reason,omitempty"`
	Proxy       publicProxyItem `json:"proxy"`
}

func (h *ControlHandler) publicProxiesCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	count, err := parsePositiveIntWithDefault(r.URL.Query().Get("count"), 1)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid count")
		return
	}
	strict, err := parseOptionalBool(r.URL.Query().Get("strict"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid strict filter")
		return
	}
	location := strings.TrimSpace(r.URL.Query().Get("location"))
	protocol := strings.TrimSpace(r.URL.Query().Get("protocol"))

	nodes, err := h.nodes.List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	available := filterAvailableNodes(nodes)
	filtered := filterPublicNodes(available, location, protocol)
	fallback := "exact"
	if location == "" && protocol == "" {
		fallback = "random"
	}
	if len(filtered) == 0 && (location != "" || protocol != "") && (strict == nil || !*strict) {
		filtered = available
		fallback = "random"
	}

	selected := sampleNodes(filtered, count)
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     toPublicProxyItems(selected),
		"total":     len(selected),
		"fallback":  fallbackOrNone(fallback, len(selected)),
		"requested": map[string]any{"location": location, "protocol": protocol, "count": count, "strict": strict != nil && *strict},
	})
}

func (h *ControlHandler) publicProxyResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "id is required")
		return
	}

	nodes, err := h.nodes.List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var requested *domain.Node
	for i := range nodes {
		if nodes[i].ID == id {
			requested = &nodes[i]
			break
		}
	}

	available := filterAvailableNodes(nodes)
	if requested == nil {
		pick := sampleNodes(available, 1)
		if len(pick) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"requestedId": id,
				"fallback":    "none",
				"reason":      "requested proxy not found and no available proxy",
			})
			return
		}
		writeJSON(w, http.StatusOK, publicProxyResolveResponse{
			RequestedID: id,
			ResolvedID:  pick[0].ID,
			Fallback:    "random",
			Reason:      "requested proxy not found",
			Proxy:       toPublicProxyItem(pick[0]),
		})
		return
	}

	if requested.Enabled && requested.Alive {
		writeJSON(w, http.StatusOK, publicProxyResolveResponse{
			RequestedID: id,
			ResolvedID:  requested.ID,
			Fallback:    "exact",
			Proxy:       toPublicProxyItem(*requested),
		})
		return
	}

	sameLocation := sameLocationCandidates(available, *requested)
	if len(sameLocation) > 0 {
		pick := sampleNodes(sameLocation, 1)[0]
		writeJSON(w, http.StatusOK, publicProxyResolveResponse{
			RequestedID: id,
			ResolvedID:  pick.ID,
			Fallback:    "same_location",
			Reason:      "requested proxy is unavailable",
			Proxy:       toPublicProxyItem(pick),
		})
		return
	}

	pick := sampleNodes(available, 1)
	if len(pick) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"requestedId": id,
			"fallback":    "none",
			"reason":      "requested proxy is unavailable and no available fallback",
		})
		return
	}
	writeJSON(w, http.StatusOK, publicProxyResolveResponse{
		RequestedID: id,
		ResolvedID:  pick[0].ID,
		Fallback:    "random",
		Reason:      "requested proxy is unavailable and no same-location proxy found",
		Proxy:       toPublicProxyItem(pick[0]),
	})
}

func filterAvailableNodes(nodes []domain.Node) []domain.Node {
	out := make([]domain.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Enabled && node.Alive {
			out = append(out, node)
		}
	}
	return out
}

func filterPublicNodes(nodes []domain.Node, location string, protocol string) []domain.Node {
	location = strings.ToLower(strings.TrimSpace(location))
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	out := make([]domain.Node, 0, len(nodes))
	for _, node := range nodes {
		if protocol != "" && strings.ToLower(strings.TrimSpace(node.Protocol)) != protocol {
			continue
		}
		if location != "" && !nodeMatchesLocation(node, location) {
			continue
		}
		out = append(out, node)
	}
	return out
}

func nodeMatchesLocation(node domain.Node, location string) bool {
	candidates := []string{node.CountryCode, node.CountryName, node.RegionName, node.City}
	for _, candidate := range candidates {
		if strings.Contains(strings.ToLower(strings.TrimSpace(candidate)), location) {
			return true
		}
	}
	return false
}

func sameLocationCandidates(nodes []domain.Node, requested domain.Node) []domain.Node {
	out := make([]domain.Node, 0)
	for _, node := range nodes {
		if node.ID == requested.ID {
			continue
		}
		if sameLocation(node, requested) {
			out = append(out, node)
		}
	}
	return out
}

func sameLocation(a domain.Node, b domain.Node) bool {
	aCountry := strings.TrimSpace(strings.ToLower(a.CountryName))
	bCountry := strings.TrimSpace(strings.ToLower(b.CountryName))
	if aCountry == "" || bCountry == "" || aCountry != bCountry {
		return false
	}
	aRegion := strings.TrimSpace(strings.ToLower(a.RegionName))
	bRegion := strings.TrimSpace(strings.ToLower(b.RegionName))
	if aRegion != "" && bRegion != "" {
		return aRegion == bRegion
	}
	return true
}

func sampleNodes(nodes []domain.Node, count int) []domain.Node {
	if count <= 0 || len(nodes) == 0 {
		return nil
	}
	if count >= len(nodes) {
		copied := append([]domain.Node(nil), nodes...)
		shuffleNodes(copied)
		return copied
	}
	copied := append([]domain.Node(nil), nodes...)
	shuffleNodes(copied)
	return copied[:count]
}

func shuffleNodes(nodes []domain.Node) {
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	r.Shuffle(len(nodes), func(i, j int) {
		nodes[i], nodes[j] = nodes[j], nodes[i]
	})
}

func toPublicProxyItems(nodes []domain.Node) []publicProxyItem {
	items := make([]publicProxyItem, 0, len(nodes))
	for _, node := range nodes {
		items = append(items, toPublicProxyItem(node))
	}
	return items
}

func toPublicProxyItem(node domain.Node) publicProxyItem {
	return publicProxyItem{
		ID:               node.ID,
		Name:             node.Name,
		Port:             node.Port,
		Protocol:         node.Protocol,
		Alive:            node.Alive,
		LatencyMS:        node.LatencyMS,
		Location:         publicNodeLocation(node),
		SubscriptionName: node.SourceSubscriptionName,
	}
}

func publicNodeLocation(node domain.Node) string {
	parts := make([]string, 0, 3)
	for _, item := range []string{node.CountryName, node.RegionName, node.City} {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if len(parts) > 0 && parts[len(parts)-1] == item {
			continue
		}
		parts = append(parts, item)
	}
	return strings.Join(parts, " / ")
}

func fallbackOrNone(fallback string, total int) string {
	if total == 0 {
		return "none"
	}
	return fallback
}
