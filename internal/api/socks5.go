package api

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"mihomo-proxy/internal/service"
)

const (
	socks5AuthUserPass = "userpass"
	socks5AuthNone     = "none"
)

type SOCKS5ServerOptions struct {
	AuthMode    string
	DefaultPort int
}

type SOCKS5ProxyServer struct {
	addr         string
	nodes        *service.NodeService
	sessions     *service.ProxySessionService
	upstreamHost string
	authMode     string
	defaultPort  int
	ln           net.Listener
}

func NewSOCKS5ProxyServer(addr string, nodes *service.NodeService, sessions *service.ProxySessionService, upstreamHost string, opts SOCKS5ServerOptions) *SOCKS5ProxyServer {
	mode := strings.ToLower(strings.TrimSpace(opts.AuthMode))
	if mode != socks5AuthNone && mode != socks5AuthUserPass {
		mode = socks5AuthUserPass
	}
	return &SOCKS5ProxyServer{
		addr:         addr,
		nodes:        nodes,
		sessions:     sessions,
		upstreamHost: upstreamHost,
		authMode:     mode,
		defaultPort:  opts.DefaultPort,
	}
}

func (s *SOCKS5ProxyServer) ListenAndServe() error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	s.ln = ln
	log.Printf("socks5 server listening at %s (auth=%s defaultPort=%d)", s.addr, s.authMode, s.defaultPort)

	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				continue
			}
			return err
		}
		go s.handleConn(conn)
	}
}

func (s *SOCKS5ProxyServer) Shutdown(_ context.Context) error {
	if s.ln == nil {
		return nil
	}
	return s.ln.Close()
}

func (s *SOCKS5ProxyServer) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	port, err := s.authenticateSOCKS5(conn)
	if err != nil {
		return
	}

	cmd, target, err := readSOCKS5Request(conn)
	if err != nil {
		_ = writeSOCKS5Reply(conn, 0x01)
		return
	}

	switch cmd {
	case 0x01: // CONNECT
		s.handleConnect(conn, port, target)
	case 0x03: // UDP ASSOCIATE
		s.handleUDPAssociate(conn, port, target)
	default:
		_ = writeSOCKS5Reply(conn, 0x07)
	}
}

func (s *SOCKS5ProxyServer) authenticateSOCKS5(conn net.Conn) (int, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(conn, head); err != nil {
		return 0, err
	}
	if head[0] != 0x05 {
		return 0, errors.New("invalid socks version")
	}

	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return 0, err
	}

	if s.authMode == socks5AuthNone {
		if !hasMethod(methods, 0x00) {
			_, _ = conn.Write([]byte{0x05, 0xFF})
			return 0, errors.New("no supported auth method")
		}
		if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
			return 0, err
		}
		return 0, nil
	}

	if !hasMethod(methods, 0x02) {
		_, _ = conn.Write([]byte{0x05, 0xFF})
		return 0, errors.New("no user/pass auth method")
	}
	if _, err := conn.Write([]byte{0x05, 0x02}); err != nil {
		return 0, err
	}

	authHead := make([]byte, 2)
	if _, err := io.ReadFull(conn, authHead); err != nil {
		return 0, err
	}
	if authHead[0] != 0x01 {
		_, _ = conn.Write([]byte{0x01, 0x01})
		return 0, errors.New("invalid auth version")
	}
	ulen := int(authHead[1])
	uname := make([]byte, ulen)
	if _, err := io.ReadFull(conn, uname); err != nil {
		return 0, err
	}
	plen := make([]byte, 1)
	if _, err := io.ReadFull(conn, plen); err != nil {
		return 0, err
	}
	pass := make([]byte, int(plen[0]))
	if _, err := io.ReadFull(conn, pass); err != nil {
		return 0, err
	}

	port, err := service.ExtractPortFromUsername(string(uname))
	if err != nil {
		_, _ = conn.Write([]byte{0x01, 0x01})
		return 0, err
	}
	if _, err := conn.Write([]byte{0x01, 0x00}); err != nil {
		return 0, err
	}
	return port, nil
}

func (s *SOCKS5ProxyServer) resolveNode(ctx context.Context, authPort int) (*service.ProxyRoute, error) {
	if s.authMode == socks5AuthUserPass {
		return s.nodes.ResolveRouteByPortForClient(ctx, authPort, "")
	}
	if s.defaultPort > 0 {
		return s.nodes.ResolveRouteByPortForClient(ctx, s.defaultPort, "")
	}
	node, err := s.nodes.Random(ctx)
	if err != nil || node == nil {
		return nil, err
	}
	return &service.ProxyRoute{
		RequestedPort: s.defaultPort,
		Node:          *node,
	}, nil
}

func (s *SOCKS5ProxyServer) handleConnect(clientConn net.Conn, authPort int, target string) {
	startedAt := time.Now().UTC()
	clientKey := service.NormalizeProxyClientKey(clientHostKey(clientConn.RemoteAddr().String()))
	route, err := s.nodes.ResolveRouteByPortForClient(context.Background(), authPort, clientKey)
	if s.authMode != socks5AuthUserPass {
		route, err = s.resolveNode(context.Background(), authPort)
	}
	if err != nil || route == nil {
		_ = writeSOCKS5Reply(clientConn, 0x04)
		return
	}
	node := route.Node
	targetHost, targetPort := normalizeProxyTarget(target, "")

	upstream := net.JoinHostPort(s.upstreamHost, strconv.Itoa(node.Port))
	dialer := service.SOCKS5Dialer{ProxyAddr: upstream}
	targetConn, err := dialer.DialContext(context.Background(), "tcp", target)
	if err != nil {
		s.recordSession(context.Background(), service.ProxySessionRecord{
			NodeID:        node.ID,
			NodeName:      node.Name,
			NodePort:      node.Port,
			RoutePort:     route.RequestedPort,
			NodeGroupID:   routeGroupID(route),
			NodeGroupName: routeGroupName(route),
			NodeGroupStrategy: routeGroupStrategy(route),
			ClientKey:     clientKey,
			Protocol:      "socks5-connect",
			TargetHost:    targetHost,
			TargetPort:    targetPort,
			Method:        "CONNECT",
			Status:        "upstream_connect_failed",
			DurationMS:    int(time.Since(startedAt).Milliseconds()),
			Error:         err.Error(),
			CreatedAt:     startedAt,
			EndedAt:       time.Now().UTC(),
		})
		_ = writeSOCKS5Reply(clientConn, 0x05)
		return
	}
	defer targetConn.Close()

	if err := writeSOCKS5Reply(clientConn, 0x00); err != nil {
		return
	}

	_ = clientConn.SetDeadline(time.Time{})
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
		Protocol:      "socks5-connect",
		TargetHost:    targetHost,
		TargetPort:    targetPort,
		Method:        "CONNECT",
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
	s.recordSession(context.Background(), record)
}

func (s *SOCKS5ProxyServer) handleUDPAssociate(clientConn net.Conn, authPort int, _ string) {
	clientKey := service.NormalizeProxyClientKey(clientHostKey(clientConn.RemoteAddr().String()))
	route, err := s.nodes.ResolveRouteByPortForClient(context.Background(), authPort, clientKey)
	if s.authMode != socks5AuthUserPass {
		route, err = s.resolveNode(context.Background(), authPort)
	}
	if err != nil || route == nil {
		_ = writeSOCKS5Reply(clientConn, 0x04)
		return
	}

	upstream := net.JoinHostPort(s.upstreamHost, strconv.Itoa(route.Node.Port))
	dialer := service.SOCKS5Dialer{ProxyAddr: upstream}
	upAssoc, err := dialer.AssociateUDPContext(context.Background())
	if err != nil {
		_ = writeSOCKS5Reply(clientConn, 0x05)
		return
	}
	defer upAssoc.ControlConn.Close()

	clientUDP, err := net.ListenUDP("udp", nil)
	if err != nil {
		_ = writeSOCKS5Reply(clientConn, 0x01)
		return
	}
	defer clientUDP.Close()

	upstreamUDP, err := net.ListenUDP("udp", nil)
	if err != nil {
		_ = writeSOCKS5Reply(clientConn, 0x01)
		return
	}
	defer upstreamUDP.Close()

	bindIP := net.ParseIP("0.0.0.0")
	if ta, ok := clientConn.LocalAddr().(*net.TCPAddr); ok && ta.IP != nil && !ta.IP.IsUnspecified() {
		bindIP = ta.IP
	}
	bindAddr := &net.UDPAddr{IP: bindIP, Port: clientUDP.LocalAddr().(*net.UDPAddr).Port}
	if err := writeSOCKS5ReplyWithAddr(clientConn, 0x00, bindAddr); err != nil {
		return
	}

	_ = clientConn.SetDeadline(time.Time{})

	done := make(chan struct{}, 3)
	var clientPeer *net.UDPAddr
	var mu sync.RWMutex

	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, addr, err := clientUDP.ReadFromUDP(buf)
			if err != nil {
				done <- struct{}{}
				return
			}
			if n < 3 || buf[2] != 0x00 {
				continue
			}

			mu.Lock()
			clientPeer = addr
			mu.Unlock()

			_, err = upstreamUDP.WriteToUDP(buf[:n], upAssoc.RelayAddr)
			if err != nil {
				done <- struct{}{}
				return
			}
		}
	}()

	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, _, err := upstreamUDP.ReadFromUDP(buf)
			if err != nil {
				done <- struct{}{}
				return
			}

			mu.RLock()
			peer := clientPeer
			mu.RUnlock()
			if peer == nil {
				continue
			}
			_, err = clientUDP.WriteToUDP(buf[:n], peer)
			if err != nil {
				done <- struct{}{}
				return
			}
		}
	}()

	go func() {
		_, _ = io.Copy(io.Discard, clientConn)
		done <- struct{}{}
	}()

	<-done
}

func hasMethod(methods []byte, m byte) bool {
	for _, x := range methods {
		if x == m {
			return true
		}
	}
	return false
}

func (s *SOCKS5ProxyServer) recordSession(ctx context.Context, record service.ProxySessionRecord) {
	if s.sessions == nil {
		return
	}
	if err := s.sessions.Record(ctx, record); err != nil {
		log.Printf("record socks5 session failed: %v", err)
	}
}

func readSOCKS5Request(conn net.Conn) (byte, string, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return 0, "", err
	}
	if head[0] != 0x05 {
		return 0, "", errors.New("invalid request version")
	}
	cmd := head[1]
	atyp := head[3]

	host, err := readAddrByAtyp(conn, atyp)
	if err != nil {
		return 0, "", err
	}

	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(conn, portBytes); err != nil {
		return 0, "", err
	}
	port := int(binary.BigEndian.Uint16(portBytes))
	target := net.JoinHostPort(host, strconv.Itoa(port))
	return cmd, target, nil
}

func readAddrByAtyp(r io.Reader, atyp byte) (string, error) {
	switch atyp {
	case 0x01: // IPv4
		addr := make([]byte, 4)
		if _, err := io.ReadFull(r, addr); err != nil {
			return "", err
		}
		return net.IP(addr).String(), nil
	case 0x03: // Domain
		ln := make([]byte, 1)
		if _, err := io.ReadFull(r, ln); err != nil {
			return "", err
		}
		addr := make([]byte, int(ln[0]))
		if _, err := io.ReadFull(r, addr); err != nil {
			return "", err
		}
		return string(addr), nil
	case 0x04: // IPv6
		addr := make([]byte, 16)
		if _, err := io.ReadFull(r, addr); err != nil {
			return "", err
		}
		return net.IP(addr).String(), nil
	default:
		return "", errors.New("unsupported atyp")
	}
}

func writeSOCKS5Reply(conn net.Conn, rep byte) error {
	return writeSOCKS5ReplyWithAddr(conn, rep, &net.UDPAddr{IP: net.ParseIP("0.0.0.0"), Port: 0})
}

func writeSOCKS5ReplyWithAddr(conn net.Conn, rep byte, addr *net.UDPAddr) error {
	if addr == nil {
		addr = &net.UDPAddr{IP: net.ParseIP("0.0.0.0"), Port: 0}
	}
	ip4 := addr.IP.To4()
	reply := []byte{0x05, rep, 0x00}
	if ip4 != nil {
		reply = append(reply, 0x01)
		reply = append(reply, ip4...)
	} else {
		ip16 := addr.IP.To16()
		if ip16 == nil {
			ip16 = net.ParseIP("::").To16()
		}
		reply = append(reply, 0x04)
		reply = append(reply, ip16...)
	}

	p := make([]byte, 2)
	binary.BigEndian.PutUint16(p, uint16(addr.Port))
	reply = append(reply, p...)
	_, err := conn.Write(reply)
	return err
}
