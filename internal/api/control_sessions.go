package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mihomo-proxy/internal/service"
)

func (h *ControlHandler) proxySessionsCollection(w http.ResponseWriter, r *http.Request) {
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
	startAt, endAt, err := parseTimeRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	items, total, err := h.sessions.List(r.Context(), service.ProxySessionListFilter{
		NodeID:   strings.TrimSpace(r.URL.Query().Get("nodeId")),
		Protocol: strings.TrimSpace(r.URL.Query().Get("protocol")),
		Status:   strings.TrimSpace(r.URL.Query().Get("status")),
		Target:   strings.TrimSpace(r.URL.Query().Get("target")),
		StartAt:  startAt,
		EndAt:    endAt,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (h *ControlHandler) nodeUsageCollection(w http.ResponseWriter, r *http.Request) {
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
	days, err := parseNonNegativeIntWithDefault(r.URL.Query().Get("days"), 0)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid days")
		return
	}
	startAt, endAt, err := parseTimeRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	items, total, err := h.sessions.Usage(r.Context(), service.NodeUsageFilter{
		Keyword:        strings.TrimSpace(r.URL.Query().Get("keyword")),
		SubscriptionID: strings.TrimSpace(r.URL.Query().Get("subscriptionId")),
		Days:           days,
		StartAt:        startAt,
		EndAt:          endAt,
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func parseNonNegativeIntWithDefault(raw string, def int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, strconv.ErrSyntax
	}
	return v, nil
}

func parseTimeRange(r *http.Request) (*time.Time, *time.Time, error) {
	startAt, err := parseOptionalTime(r.URL.Query().Get("startAt"))
	if err != nil {
		return nil, nil, errors.New("invalid startAt")
	}
	endAt, err := parseOptionalTime(r.URL.Query().Get("endAt"))
	if err != nil {
		return nil, nil, errors.New("invalid endAt")
	}
	return startAt, endAt, nil
}

func parseOptionalTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		var (
			t   time.Time
			err error
		)
		if layout == time.RFC3339 {
			t, err = time.Parse(layout, raw)
		} else {
			t, err = time.ParseInLocation(layout, raw, time.Local)
		}
		if err == nil {
			value := t.UTC()
			return &value, nil
		}
	}
	return nil, errors.New("invalid time")
}
