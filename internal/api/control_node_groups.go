package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"mihomo-proxy/internal/service"
)

func (h *ControlHandler) nodeGroupsCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items, err := h.nodeGroups.List(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
	case http.MethodPost:
		var req service.CreateNodeGroupRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		group, err := h.nodeGroups.Create(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "新增分组", fmt.Sprintf("%s 已创建，端口 %d", group.Name, group.Port), "warning")
		writeJSON(w, http.StatusCreated, group)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *ControlHandler) nodeGroupsItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/node-groups/")
	if path == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	if strings.HasSuffix(path, "/nodes") {
		id, err := parseNodeGroupID(strings.TrimSuffix(path, "/nodes"))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if r.Method != http.MethodPut {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req service.UpdateNodeGroupNodesRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		detail, err := h.nodeGroups.ReplaceNodes(r.Context(), id, req.NodeIDs)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrNodeGroupNotFound) {
				status = http.StatusNotFound
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "更新分组节点", fmt.Sprintf("%s 已选择 %d 个节点", detail.Group.Name, len(detail.NodeIDs)), "warning")
		writeJSON(w, http.StatusOK, detail)
		return
	}

	id, err := parseNodeGroupID(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	switch r.Method {
	case http.MethodGet:
		detail, err := h.nodeGroups.GetDetail(r.Context(), id)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, service.ErrNodeGroupNotFound) {
				status = http.StatusNotFound
			}
			writeErr(w, status, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, detail)
	case http.MethodPut:
		var req service.UpdateNodeGroupRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		group, err := h.nodeGroups.Update(r.Context(), id, req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrNodeGroupNotFound) {
				status = http.StatusNotFound
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "更新分组", fmt.Sprintf("%s 已保存", group.Name), "warning")
		writeJSON(w, http.StatusOK, group)
	case http.MethodDelete:
		detail, err := h.nodeGroups.GetDetail(r.Context(), id)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrNodeGroupNotFound) {
				status = http.StatusNotFound
			}
			writeErr(w, status, err.Error())
			return
		}
		if err := h.nodeGroups.Delete(r.Context(), id); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrNodeGroupNotFound) {
				status = http.StatusNotFound
			}
			writeErr(w, status, err.Error())
			return
		}
		_ = h.activities.Record(r.Context(), "删除分组", fmt.Sprintf("%s 已删除", detail.Group.Name), "muted")
		writeJSON(w, http.StatusOK, map[string]any{"success": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func parseNodeGroupID(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, errors.New("id is required")
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}
