package api

import (
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
)

type countingReadCloser struct {
	rc io.ReadCloser
	n  int64
}

func (c *countingReadCloser) Read(p []byte) (int, error) {
	n, err := c.rc.Read(p)
	c.n += int64(n)
	return n, err
}

func (c *countingReadCloser) Close() error {
	return c.rc.Close()
}

func (c *countingReadCloser) Count() int64 {
	return c.n
}

type copyResult struct {
	bytes int64
	err   error
}

func normalizeProxyTarget(rawHost, scheme string) (string, int) {
	host := strings.TrimSpace(rawHost)
	if host == "" {
		return "", 0
	}
	if strings.Contains(host, "://") {
		if reqURL, err := http.NewRequest(http.MethodGet, host, nil); err == nil && reqURL.URL != nil {
			host = reqURL.URL.Host
		}
	}

	hostname := host
	port := 0
	if parsedHost, parsedPort, err := net.SplitHostPort(host); err == nil {
		hostname = parsedHost
		if v, err := strconv.Atoi(parsedPort); err == nil {
			port = v
		}
	}
	if port == 0 {
		switch strings.ToLower(strings.TrimSpace(scheme)) {
		case "https":
			port = 443
		case "http":
			port = 80
		}
	}
	return strings.Trim(strings.TrimSpace(hostname), "[]"), port
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}
