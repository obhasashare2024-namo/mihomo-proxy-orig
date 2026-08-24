package api

import (
	"net/http"

	"mihomo-proxy/internal/service"
)

func (h *ControlHandler) nodeCheckSettingsItem(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := h.settings.GetNodeCheckSettings(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, service.NodeCheckSettingsView{
			NodeCheckSettings: settings,
			Status:            h.nodeChecks.Status(),
			LogCleanup: service.LogCleanupSettingsView{
				LogCleanupSettings: mustLogCleanupSettings(h.settings.GetLogCleanupSettings(r.Context())),
				Status:             h.logCleanup.Status(),
			},
		})
	case http.MethodPut:
		var req service.NodeCheckSettings
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		settings, err := h.settings.SaveNodeCheckSettings(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		h.nodeChecks.NotifySettingsChanged()
		_ = h.activities.Record(r.Context(), "更新检测配置", "节点自动检测配置已保存", "warning")
		writeJSON(w, http.StatusOK, service.NodeCheckSettingsView{
			NodeCheckSettings: settings,
			Status:            h.nodeChecks.Status(),
			LogCleanup: service.LogCleanupSettingsView{
				LogCleanupSettings: mustLogCleanupSettings(h.settings.GetLogCleanupSettings(r.Context())),
				Status:             h.logCleanup.Status(),
			},
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *ControlHandler) logCleanupSettingsItem(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := h.settings.GetLogCleanupSettings(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, service.LogCleanupSettingsView{
			LogCleanupSettings: settings,
			Status:             h.logCleanup.Status(),
		})
	case http.MethodPut:
		var req service.LogCleanupSettings
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		settings, err := h.settings.SaveLogCleanupSettings(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		h.logCleanup.NotifySettingsChanged()
		_ = h.activities.Record(r.Context(), "更新日志清理配置", "日志自动清理配置已保存", "warning")
		writeJSON(w, http.StatusOK, service.LogCleanupSettingsView{
			LogCleanupSettings: settings,
			Status:             h.logCleanup.Status(),
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func mustLogCleanupSettings(settings service.LogCleanupSettings, err error) service.LogCleanupSettings {
	if err != nil {
		return service.DefaultLogCleanupSettings()
	}
	return settings
}

func (h *ControlHandler) nodeCheckSettingsRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	status, err := h.nodeChecks.RunNow(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}
