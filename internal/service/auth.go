package service

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

var ErrMissingProxyAuth = errors.New("missing proxy authorization")

func ExtractPortFromUsername(username string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(username))
	if err != nil || port <= 0 || port > 65535 {
		return 0, errors.New("invalid port in username")
	}
	return port, nil
}

func ExtractPortFromProxyAuth(r *http.Request) (int, error) {
	header := r.Header.Get("Proxy-Authorization")
	if header == "" {
		return 0, ErrMissingProxyAuth
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Basic") {
		return 0, errors.New("unsupported proxy authorization type")
	}
	raw, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, errors.New("invalid proxy authorization encoding")
	}
	creds := string(raw)
	user := creds
	if i := strings.IndexByte(creds, ':'); i >= 0 {
		user = creds[:i]
	}

	port, err := ExtractPortFromUsername(user)
	if err != nil {
		return 0, errors.New("invalid port in proxy authorization username")
	}
	return port, nil
}
