package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"
)

type enabledRequest struct {
	Enabled bool `json:"enabled"`
}

type checkNodesRequest struct {
	IDs []string `json:"ids"`
}

func (h *ControlHandler) activitiesCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	limit := 8
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = n
	}

	items, err := h.activities.List(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (h *ControlHandler) dashboardSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	nodes, err := h.nodes.List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	subs, err := h.subscriptions.List(r.Context(), service.SubscriptionListFilter{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var nodeEnabled int
	var nodeAlive int
	for _, n := range nodes {
		if n.Enabled {
			nodeEnabled++
		}
		if n.Alive {
			nodeAlive++
		}
	}

	var subEnabled int
	var lastImportedAt *time.Time
	for _, sub := range subs {
		if sub.Enabled {
			subEnabled++
		}
		if sub.LastImportedAt != nil && (lastImportedAt == nil || sub.LastImportedAt.After(*lastImportedAt)) {
			lastImportedAt = sub.LastImportedAt
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"subscriptionTotal":   len(subs),
		"subscriptionEnabled": subEnabled,
		"nodeTotal":           len(nodes),
		"nodeEnabled":         nodeEnabled,
		"nodeAlive":           nodeAlive,
		"lastImportAt":        lastImportedAt,
	})
}

func (h *ControlHandler) nodesCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		filter, err := parseNodeFilter(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		page, err := parsePositiveIntWithDefault(r.URL.Query().Get("page"), 1)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid page")
			return
		}
		pageSize, err := parsePositiveIntWithDefault(r.URL.Query().Get("pageSize"), 20)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid pageSize")
			return
		}
		nodes, err := h.nodes.ListFiltered(r.Context(), filter)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		total := len(nodes)
		start := (page - 1) * pageSize
		if start > total {
			start = total
		}
		end := start + pageSize
		if end > total {
			end = total
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items":    nodes[start:end],
			"total":    total,
			"page":     page,
			"pageSize": pageSize,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *ControlHandler) nodesItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/nodes/")
	if path == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	if path == "check" {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req checkNodesRequest
		if r.ContentLength != 0 {
			if err := decodeJSONBody(r, &req); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		results, err := h.nodes.CheckBatch(r.Context(), req.IDs)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		var alive int
		for _, item := range results {
			if item.Alive {
				alive++
			}
		}
		_ = h.activities.Record(r.Context(), "批量检测节点", fmt.Sprintf("检测 %d 个节点，可用 %d 个", len(results), alive), "warning")
		writeJSON(w, http.StatusOK, map[string]any{
			"items":   results,
			"checked": len(results),
			"alive":   alive,
			"failed":  len(results) - alive,
		})
		return
	}

	if strings.HasSuffix(path, "/enabled") {
		id := strings.TrimSuffix(path, "/enabled")
		if r.Method != http.MethodPatch {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		node, err := h.nodes.Get(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		var req enabledRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := h.nodes.SetEnabled(r.Context(), id, req.Enabled); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrNodeLockedBySubscription) {
				status = http.StatusConflict
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "更新节点状态", fmt.Sprintf("%s 已%s", nodeLabel(node, id), enabledLabel(req.Enabled)), "warning")
		resp := map[string]any{"success": true}
		if warning := h.syncMihomoAfterMutation(r.Context(), "节点启停"); warning != "" {
			resp["warning"] = warning
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	if strings.HasSuffix(path, "/check") {
		id := strings.TrimSuffix(path, "/check")
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		result, err := h.nodes.Check(r.Context(), id)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrNodeLockedBySubscription) {
				status = http.StatusConflict
			}
			writeErr(w, status, err.Error())
			return
		}
		tone := "success"
		detail := fmt.Sprintf("%s 在线", nodeLabel(&result.Node, id))
		if geoLabel := nodeGeoLabel(result.Node); geoLabel != "" {
			detail += "，归属地：" + geoLabel
		}
		if !result.Alive {
			tone = "muted"
			detail = fmt.Sprintf("%s 离线", nodeLabel(&result.Node, id))
			if result.Error != "" {
				detail += "：" + result.Error
			}
		}
		_ = h.activities.Record(r.Context(), "检测节点可用性", detail, tone)
		writeJSON(w, http.StatusOK, result)
		return
	}

	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	node, err := h.nodes.Get(r.Context(), path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.nodes.Delete(r.Context(), path); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrNodeLockedBySubscription) {
			status = http.StatusConflict
		}
		writeErr(w, status, err.Error())
		return
	}
	_ = h.activities.Record(r.Context(), "删除节点", fmt.Sprintf("%s 已从节点池移除", nodeLabel(node, path)), "muted")
	resp := map[string]any{"success": true}
	if warning := h.syncMihomoAfterMutation(r.Context(), "删除节点"); warning != "" {
		resp["warning"] = warning
	}
	writeJSON(w, http.StatusOK, resp)
}

func nodeGeoLabel(node domain.Node) string {
	parts := make([]string, 0, 3)
	if strings.TrimSpace(node.CountryName) != "" {
		parts = append(parts, strings.TrimSpace(node.CountryName))
	}
	if strings.TrimSpace(node.RegionName) != "" && strings.TrimSpace(node.RegionName) != strings.TrimSpace(node.CountryName) {
		parts = append(parts, strings.TrimSpace(node.RegionName))
	}
	if strings.TrimSpace(node.City) != "" && strings.TrimSpace(node.City) != strings.TrimSpace(node.RegionName) {
		parts = append(parts, strings.TrimSpace(node.City))
	}
	return strings.Join(parts, " / ")
}

func (h *ControlHandler) subscriptionsCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		filter, err := parseSubscriptionFilter(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		subs, err := h.subscriptions.List(r.Context(), filter)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": subs, "total": len(subs)})
	case http.MethodPost:
		var req service.CreateSubscriptionRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		sub, err := h.subscriptions.Create(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "新增订阅", fmt.Sprintf("%s 已写入订阅列表", sub.Name), "warning")
		writeJSON(w, http.StatusCreated, sub)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *ControlHandler) subscriptionsItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/subscriptions/")
	if path == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	switch {
	case strings.HasSuffix(path, "/enabled"):
		id := strings.TrimSuffix(path, "/enabled")
		if r.Method != http.MethodPatch {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		sub, err := h.subscriptions.Get(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		var req enabledRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := h.subscriptions.SetEnabled(r.Context(), id, req.Enabled); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrSystemSubscription) {
				status = http.StatusConflict
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "更新订阅状态", fmt.Sprintf("%s 已%s", subscriptionLabel(sub, id), enabledLabel(req.Enabled)), "warning")
		resp := map[string]any{"success": true}
		if warning := h.syncMihomoAfterMutation(r.Context(), "订阅启停"); warning != "" {
			resp["warning"] = warning
		}
		writeJSON(w, http.StatusOK, resp)
	case strings.HasSuffix(path, "/import"):
		id := strings.TrimSuffix(path, "/import")
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		sub, err := h.subscriptions.Get(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		nodes, err := h.subscriptions.Import(r.Context(), id)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrSubscriptionNotFound) {
				status = http.StatusNotFound
			} else if errors.Is(err, service.ErrSystemSubscription) {
				status = http.StatusConflict
			}
			writeErr(w, status, err.Error())
			return
		}
		resp := map[string]any{
			"subscriptionId": id,
			"imported":       len(nodes),
			"items":          nodes,
		}
		if warning := h.syncMihomoAfterMutation(r.Context(), "订阅导入"); warning != "" {
			resp["warning"] = warning
		}
		writeJSON(w, http.StatusOK, resp)
		_ = h.activities.Record(r.Context(), "手动导入订阅", fmt.Sprintf("%s 导入 %d 条节点", subscriptionLabel(sub, id), len(nodes)), "success")
	case strings.HasSuffix(path, "/nodes"):
		id := strings.TrimSuffix(path, "/nodes")
		if r.Method != http.MethodDelete {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		sub, err := h.subscriptions.Get(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		deleted, err := h.subscriptions.DeleteImportedNodes(r.Context(), id)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrSubscriptionNotFound) {
				status = http.StatusNotFound
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "删除订阅节点", fmt.Sprintf("%s 删除 %d 条关联节点", subscriptionLabel(sub, id), deleted), "muted")
		resp := map[string]any{
			"subscriptionId": id,
			"deleted":        deleted,
		}
		if warning := h.syncMihomoAfterMutation(r.Context(), "删除订阅节点"); warning != "" {
			resp["warning"] = warning
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		if r.Method != http.MethodDelete {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		sub, err := h.subscriptions.Get(r.Context(), path)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := h.subscriptions.Delete(r.Context(), path); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrSystemSubscription) {
				status = http.StatusConflict
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "删除订阅", fmt.Sprintf("%s 已从订阅列表移除", subscriptionLabel(sub, path)), "muted")
		writeJSON(w, http.StatusOK, map[string]any{"success": true})
	}
}

func parseNodeFilter(r *http.Request) (service.NodeListFilter, error) {
	alive, err := parseOptionalBool(r.URL.Query().Get("alive"))
	if err != nil {
		return service.NodeListFilter{}, err
	}
	return service.NodeListFilter{
		Keyword:        strings.TrimSpace(r.URL.Query().Get("keyword")),
		Location:       strings.TrimSpace(r.URL.Query().Get("location")),
		Protocol:       strings.TrimSpace(r.URL.Query().Get("protocol")),
		SubscriptionID: strings.TrimSpace(r.URL.Query().Get("subscriptionId")),
		Alive:          alive,
	}, nil
}

func parseSubscriptionFilter(r *http.Request) (service.SubscriptionListFilter, error) {
	enabled, err := parseOptionalBool(r.URL.Query().Get("enabled"))
	if err != nil {
		return service.SubscriptionListFilter{}, err
	}
	return service.SubscriptionListFilter{
		Keyword: strings.TrimSpace(r.URL.Query().Get("keyword")),
		Enabled: enabled,
	}, nil
}

func parseOptionalBool(raw string) (*bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, errors.New("invalid enabled filter")
	}
	return &v, nil
}

func parsePositiveIntWithDefault(raw string, def int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, errors.New("invalid positive integer")
	}
	return v, nil
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		return errors.New("read body failed")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return errors.New("invalid json body")
	}
	return nil
}

func enabledLabel(enabled bool) string {
	if enabled {
		return "启用"
	}
	return "停用"
}

func nodeLabel(node *domain.Node, fallback string) string {
	if node != nil && strings.TrimSpace(node.Name) != "" {
		return node.Name
	}
	return fallback
}

func subscriptionLabel(sub *domain.Subscription, fallback string) string {
	if sub != nil && strings.TrimSpace(sub.Name) != "" {
		return sub.Name
	}
	return fallback
}
