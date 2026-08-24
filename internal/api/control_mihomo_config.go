package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"mihomo-proxy/internal/service"
)

func (h *ControlHandler) mihomoConfigCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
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
	data, err := h.mihomoConfig.List(r.Context(), service.MihomoConfigQuery{
		Page:     page,
		PageSize: pageSize,
		Keyword:  strings.TrimSpace(r.URL.Query().Get("keyword")),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (h *ControlHandler) mihomoConfigSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	result, err := h.mihomoConfig.Sync(r.Context())
	if err != nil {
		_ = h.activities.Record(r.Context(), "手动同步 mihomo 配置失败", err.Error(), "warning")
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	tone := "success"
	detail := fmt.Sprintf("已同步 %d 个监听节点", result.ListenerCount)
	if result.Warning != "" {
		tone = "warning"
		detail += "；" + result.Warning
	}
	_ = h.activities.Record(r.Context(), "手动同步 mihomo 配置", detail, tone)
	writeJSON(w, http.StatusOK, result)
}

func (h *ControlHandler) syncMihomoAfterMutation(ctx context.Context, action string) string {
	if h == nil || h.mihomoConfig == nil {
		return ""
	}
	result, err := h.mihomoConfig.Sync(ctx)
	if err != nil {
		message := fmt.Sprintf("mihomo 配置自动同步失败：%s", err.Error())
		_ = h.activities.Record(ctx, "mihomo 配置自动同步失败", fmt.Sprintf("%s；%s", action, err.Error()), "warning")
		return message
	}
	if result != nil && strings.TrimSpace(result.Warning) != "" {
		message := fmt.Sprintf("mihomo 配置自动同步成功，但 reload 失败：%s", result.Warning)
		_ = h.activities.Record(ctx, "mihomo 配置自动重载失败", fmt.Sprintf("%s；%s", action, result.Warning), "warning")
		return message
	}
	return ""
}
