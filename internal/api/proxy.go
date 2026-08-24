package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mihomo-proxy/internal/service"
)

type ProxyHandler struct {
	nodes        *service.NodeService
	sessions     *service.ProxySessionService
	upstreamHost string
}

func NewProxyHandler(nodes *service.NodeService, sessions *service.ProxySessionService, upstreamHost string) *ProxyHandler {
	return &ProxyHandler{nodes: nodes, sessions: sessions, upstreamHost: upstreamHost}
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	port, err := service.ExtractPortFromProxyAuth(r)
	if err != nil {
		h.writeProxyAuthRequired(w)
		return
	}
	clientKey := service.NormalizeProxyClientKey(clientHostKey(r.RemoteAddr))

	route, err := h.nodes.ResolveRouteByPortForClient(r.Context(), port, clientKey)
	if err != nil {
		http.Error(w, "node lookup failed", http.StatusInternalServerError)
		return
	}
	if route == nil {
		http.Error(w, "port not found or disabled", http.StatusBadRequest)
		return
	}
	node := route.Node

	upstream := net.JoinHostPort(h.upstreamHost, strconv.Itoa(node.Port))
	if strings.EqualFold(r.Method, http.MethodConnect) {
		h.handleConnect(w, r, route, upstream, clientKey)
		return
	}
	h.handleHTTP(w, r, route, upstream, clientKey)
}

func (h *ProxyHandler) handleHTTP(w http.ResponseWriter, r *http.Request, route *service.ProxyRoute, upstream string, clientKey string) {
	startedAt := time.Now().UTC()
	targetHost, targetPort := normalizeProxyTarget(firstNonEmpty(r.URL.Host, r.Host), r.URL.Scheme)
	node := route.Node

	dialer := service.SOCKS5Dialer{ProxyAddr: upstream}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2: false,
	}
	defer transport.CloseIdleConnections()

	outReq := r.Clone(r.Context())
	outReq.RequestURI = ""
	outReq.Header = r.Header.Clone()
	outReq.Header.Del("Proxy-Authorization")
	var requestCounter *countingReadCloser
	if outReq.Body != nil && outReq.Body != http.NoBody {
		requestCounter = &countingReadCloser{rc: outReq.Body}
		outReq.Body = requestCounter
	}

	resp, err := transport.RoundTrip(outReq)
	if err != nil {
		h.recordSession(r.Context(), service.ProxySessionRecord{
			NodeID:        node.ID,
			NodeName:      node.Name,
			NodePort:      node.Port,
			RoutePort:     route.RequestedPort,
			NodeGroupID:   routeGroupID(route),
			NodeGroupName: routeGroupName(route),
			NodeGroupStrategy: routeGroupStrategy(route),
			ClientKey:     clientKey,
			Protocol:      "http",
			TargetHost:    targetHost,
			TargetPort:    targetPort,
			Method:        r.Method,
			Status:        "upstream_error",
			DurationMS:    int(time.Since(startedAt).Milliseconds()),
			RequestBytes:  counterValue(requestCounter),
			ResponseBytes: 0,
			Error:         err.Error(),
			CreatedAt:     startedAt,
			EndedAt:       time.Now().UTC(),
		})
		http.Error(w, "proxy upstream request failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	copyHeader(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	responseBytes, copyErr := io.Copy(w, resp.Body)
	statusCode := resp.StatusCode
	record := service.ProxySessionRecord{
		NodeID:        node.ID,
		NodeName:      node.Name,
		NodePort:      node.Port,
		RoutePort:     route.RequestedPort,
		NodeGroupID:   routeGroupID(route),
		NodeGroupName: routeGroupName(route),
		NodeGroupStrategy: routeGroupStrategy(route),
		ClientKey:     clientKey,
		Protocol:      "http",
		TargetHost:    targetHost,
		TargetPort:    targetPort,
		Method:        r.Method,
		Status:        "success",
		StatusCode:    &statusCode,
		DurationMS:    int(time.Since(startedAt).Milliseconds()),
		RequestBytes:  counterValue(requestCounter),
		ResponseBytes: responseBytes,
		CreatedAt:     startedAt,
		EndedAt:       time.Now().UTC(),
	}
	if copyErr != nil {
		record.Status = "stream_error"
		record.Error = copyErr.Error()
	}
	h.recordSession(r.Context(), record)
}

func (h *ProxyHandler) handleConnect(w http.ResponseWriter, r *http.Request, route *service.ProxyRoute, upstream string, clientKey string) {
	startedAt := time.Now().UTC()
	targetHost, targetPort := normalizeProxyTarget(r.Host, "")
	node := route.Node
	dialer := service.SOCKS5Dialer{ProxyAddr: upstream}
	targetConn, err := dialer.DialContext(r.Context(), "tcp", r.Host)
	if err != nil {
		h.recordSession(r.Context(), service.ProxySessionRecord{
			NodeID:        node.ID,
			NodeName:      node.Name,
			NodePort:      node.Port,
			RoutePort:     route.RequestedPort,
			NodeGroupID:   routeGroupID(route),
			NodeGroupName: routeGroupName(route),
			NodeGroupStrategy: routeGroupStrategy(route),
			ClientKey:     clientKey,
			Protocol:      "connect",
			TargetHost:    targetHost,
			TargetPort:    targetPort,
			Method:        r.Method,
			Status:        "upstream_connect_failed",
			DurationMS:    int(time.Since(startedAt).Milliseconds()),
			Error:         err.Error(),
			CreatedAt:     startedAt,
			EndedAt:       time.Now().UTC(),
		})
		http.Error(w, "connect upstream failed", http.StatusBadGateway)
		return
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		targetConn.Close()
		http.Error(w, "hijack not supported", http.StatusInternalServerError)
		return
	}
	clientConn, rw, err := hj.Hijack()
	if err != nil {
		targetConn.Close()
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer clientConn.Close()
	defer targetConn.Close()

	_, _ = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
	_ = rw.Flush()

	clientToTargetDone := make(chan copyResult, 1)
	targetToClientDone := make(chan copyResult, 1)
	go func() {
		n, err := io.Copy(targetConn, clientConn)
		clientToTargetDone <- copyResult{bytes: n, err: err}
	}()
	go func() {
		n, err := io.Copy(clientConn, targetConn)
		targetToClientDone <- copyResult{bytes: n, err: err}
	}()
	upstreamResult := <-clientToTargetDone
	downstreamResult := <-targetToClientDone
	record := service.ProxySessionRecord{
		NodeID:        node.ID,
		NodeName:      node.Name,
		NodePort:      node.Port,
		RoutePort:     route.RequestedPort,
		NodeGroupID:   routeGroupID(route),
		NodeGroupName: routeGroupName(route),
		NodeGroupStrategy: routeGroupStrategy(route),
		ClientKey:     clientKey,
		Protocol:      "connect",
		TargetHost:    targetHost,
		TargetPort:    targetPort,
		Method:        r.Method,
		Status:        "success",
		DurationMS:    int(time.Since(startedAt).Milliseconds()),
		RequestBytes:  upstreamResult.bytes,
		ResponseBytes: downstreamResult.bytes,
		CreatedAt:     startedAt,
		EndedAt:       time.Now().UTC(),
	}
	if upstreamResult.err != nil && !errors.Is(upstreamResult.err, net.ErrClosed) && !errors.Is(upstreamResult.err, io.EOF) {
		record.Status = "stream_error"
		record.Error = upstreamResult.err.Error()
	}
	if record.Error == "" && downstreamResult.err != nil && !errors.Is(downstreamResult.err, net.ErrClosed) && !errors.Is(downstreamResult.err, io.EOF) {
		record.Status = "stream_error"
		record.Error = downstreamResult.err.Error()
	}
	record.TotalBytes = record.RequestBytes + record.ResponseBytes
	h.recordSession(r.Context(), record)
}

func routeGroupID(route *service.ProxyRoute) int {
	if route == nil || route.NodeGroup == nil {
		return 0
	}
	return route.NodeGroup.ID
}

func routeGroupName(route *service.ProxyRoute) string {
	if route == nil || route.NodeGroup == nil {
		return ""
	}
	return route.NodeGroup.Name
}

func routeGroupStrategy(route *service.ProxyRoute) string {
	if route == nil || route.NodeGroup == nil {
		return ""
	}
	return route.NodeGroup.Strategy
}

func clientHostKey(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(addr)
	if err == nil {
		return strings.TrimSpace(host)
	}
	return addr
}

func (h *ProxyHandler) recordSession(ctx context.Context, record service.ProxySessionRecord) {
	if h.sessions == nil {
		return
	}
	if err := h.sessions.Record(ctx, record); err != nil {
		log.Printf("record proxy session failed: %v", err)
	}
}

func counterValue(counter *countingReadCloser) int64 {
	if counter == nil {
		return 0
	}
	return counter.Count()
}

func (h *ProxyHandler) writeProxyAuthRequired(w http.ResponseWriter) {
	w.Header().Set("Proxy-Authenticate", `Basic realm="proxy-port", charset="UTF-8"`)
	http.Error(w, "proxy auth required, username must be target port", http.StatusProxyAuthRequired)
}

func copyHeader(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

type loggingMiddleware struct {
	next http.Handler
}

func NewLoggingMiddleware(next http.Handler) http.Handler {
	return &loggingMiddleware{next: next}
}

func (m *loggingMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	lrw := &logRespWriter{ResponseWriter: w, statusCode: http.StatusOK}
	m.next.ServeHTTP(lrw, r)
	log.Printf("%s %s %d %s", r.Method, r.URL.String(), lrw.statusCode, time.Since(start))
}

type logRespWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *logRespWriter) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *logRespWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijack not supported")
	}
	return hj.Hijack()
}

func (w *logRespWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
