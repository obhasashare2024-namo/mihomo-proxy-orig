package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"mihomo-proxy/internal/service"
)

type ControlHandler struct {
	nodes         *service.NodeService
	subscriptions *service.SubscriptionService
	nodeGroups    *service.NodeGroupService
	mihomoConfig  *service.MihomoConfigService
	activities    *service.ActivityService
	sessions      *service.ProxySessionService
	settings      *service.SettingsService
	nodeChecks    *service.NodeCheckScheduler
	logCleanup    *service.LogCleanupScheduler
	auth          *service.AdminAuthService
}

func NewControlHandler(
	nodes *service.NodeService,
	subscriptions *service.SubscriptionService,
	nodeGroups *service.NodeGroupService,
	mihomoConfig *service.MihomoConfigService,
	activities *service.ActivityService,
	sessions *service.ProxySessionService,
	settings *service.SettingsService,
	nodeChecks *service.NodeCheckScheduler,
	logCleanup *service.LogCleanupScheduler,
	auth *service.AdminAuthService,
) *ControlHandler {
	return &ControlHandler{
		nodes:         nodes,
		subscriptions: subscriptions,
		nodeGroups:    nodeGroups,
		mihomoConfig:  mihomoConfig,
		activities:    activities,
		sessions:      sessions,
		settings:      settings,
		nodeChecks:    nodeChecks,
		logCleanup:    logCleanup,
		auth:          auth,
	}
}

func (h *ControlHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", h.healthz)
	mux.HandleFunc("/api/v1/proxies", h.listProxies)
	mux.HandleFunc("/api/v1/public/proxies", h.publicProxiesCollection)
	mux.HandleFunc("/api/v1/public/proxies/resolve", h.publicProxyResolve)
	mux.HandleFunc("/api/v1/admin/auth/status", h.authStatus)
	mux.HandleFunc("/api/v1/admin/auth/login", h.authLogin)
	mux.HandleFunc("/api/v1/admin/auth/logout", h.authLogout)
	mux.HandleFunc("/api/v1/admin/dashboard/summary", h.dashboardSummary)
	mux.HandleFunc("/api/v1/admin/activities", h.activitiesCollection)
	mux.HandleFunc("/api/v1/admin/proxy-sessions", h.proxySessionsCollection)
	mux.HandleFunc("/api/v1/admin/import/preview", h.importNodesPreview)
	mux.HandleFunc("/api/v1/admin/import", h.importNodes)
	mux.HandleFunc("/api/v1/admin/mihomo-config", h.mihomoConfigCollection)
	mux.HandleFunc("/api/v1/admin/mihomo-config/sync", h.mihomoConfigSync)
	mux.HandleFunc("/api/v1/admin/node-groups", h.nodeGroupsCollection)
	mux.HandleFunc("/api/v1/admin/node-groups/", h.nodeGroupsItem)
	mux.HandleFunc("/api/v1/admin/nodes", h.nodesCollection)
	mux.HandleFunc("/api/v1/admin/nodes/", h.nodesItem)
	mux.HandleFunc("/api/v1/admin/nodes/usage", h.nodeUsageCollection)
	mux.HandleFunc("/api/v1/admin/settings/node-check", h.nodeCheckSettingsItem)
	mux.HandleFunc("/api/v1/admin/settings/log-cleanup", h.logCleanupSettingsItem)
	mux.HandleFunc("/api/v1/admin/settings/node-check/run", h.nodeCheckSettingsRun)
	mux.HandleFunc("/api/v1/admin/subscriptions", h.subscriptionsCollection)
	mux.HandleFunc("/api/v1/admin/subscriptions/", h.subscriptionsItem)
}

func (h *ControlHandler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *ControlHandler) listProxies(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.nodes.List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nodes, "total": len(nodes)})
}

func (h *ControlHandler) importNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	defer r.Body.Close()

	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body failed")
		return
	}
	var req service.ImportRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json body")
		return
	}

	nodes, err := h.nodes.Import(r.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, io.EOF) {
			status = http.StatusBadRequest
		}
		writeErr(w, status, err.Error())
		return
	}
	resp := map[string]any{
		"imported": len(nodes),
		"items":    nodes,
	}
	if warning := h.syncMihomoAfterMutation(r.Context(), "节点导入"); warning != "" {
		resp["warning"] = warning
	}
	writeJSON(w, http.StatusOK, resp)
	_ = h.activities.Record(r.Context(), importActivityTitle(req), importActivityDetail(req, len(nodes)), "success")
}

func (h *ControlHandler) importNodesPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	defer r.Body.Close()

	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body failed")
		return
	}
	var req service.ImportRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json body")
		return
	}

	preview, err := h.nodes.PreviewImport(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func importActivityTitle(req service.ImportRequest) string {
	if req.SubscriptionURL != "" {
		return "通过订阅导入"
	}
	if len(req.Nodes) == 1 {
		return "导入单个节点"
	}
	return "批量导入节点"
}

func importActivityDetail(req service.ImportRequest, imported int) string {
	if req.SubscriptionURL != "" {
		return req.SubscriptionURL + " 导入 " + strconv.Itoa(imported) + " 条节点"
	}
	if len(req.Nodes) == 1 {
		name := req.Nodes[0].Name
		if name == "" {
			name = req.Nodes[0].Server
		}
		if name == "" {
			name = "单个节点"
		}
		return name + " 已导入 " + strconv.Itoa(imported) + " 条"
	}
	return "本次写入 " + strconv.Itoa(imported) + " 条节点"
}
