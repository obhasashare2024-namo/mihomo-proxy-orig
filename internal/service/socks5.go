package service

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
)

type SOCKS5Dialer struct {
	ProxyAddr string
}

type SOCKS5UDPAssociate struct {
	ControlConn net.Conn
	RelayAddr   *net.UDPAddr
}

func (d SOCKS5Dialer) DialContext(ctx context.Context, network, target string) (net.Conn, error) {
	var nd net.Dialer
	conn, err := nd.DialContext(ctx, "tcp", d.ProxyAddr)
	if err != nil {
		return nil, err
	}
	if err := negotiateNoAuth(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := requestCommand(conn, 0x01, target); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (d SOCKS5Dialer) AssociateUDPContext(ctx context.Context) (*SOCKS5UDPAssociate, error) {
	var nd net.Dialer
	conn, err := nd.DialContext(ctx, "tcp", d.ProxyAddr)
	if err != nil {
		return nil, err
	}
	if err := negotiateNoAuth(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}

	host, port, err := requestAndReadReply(conn, 0x03, "0.0.0.0:0")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	relay, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &SOCKS5UDPAssociate{
		ControlConn: conn,
		RelayAddr:   relay,
	}, nil
}

func negotiateNoAuth(conn net.Conn) error {
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return err
	}
	resp := make([]byte, 2)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return err
	}
	if resp[0] != 0x05 || resp[1] != 0x00 {
		return fmt.Errorf("socks5 auth negotiation failed: %v", resp)
	}
	return nil
}

func requestCommand(conn net.Conn, cmd byte, target string) error {
	_, _, err := requestAndReadReply(conn, cmd, target)
	return err
}

func requestAndReadReply(conn net.Conn, cmd byte, target string) (string, int, error) {
	host, portInt, err := splitTarget(target, cmd == 0x03)
	if err != nil {
		return "", 0, err
	}
	req, err := buildRequest(cmd, host, portInt)
	if err != nil {
		return "", 0, err
	}
	if _, err := conn.Write(req); err != nil {
		return "", 0, err
	}

	rHost, rPort, rep, err := readReply(conn)
	if err != nil {
		return "", 0, err
	}
	if rep != 0x00 {
		return "", 0, fmt.Errorf("socks5 command failed, code=%d", rep)
	}
	return rHost, rPort, nil
}

func splitTarget(target string, allowZeroPort bool) (string, int, error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return "", 0, err
	}
	portInt, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0, err
	}
	minPort := 1
	if allowZeroPort {
		minPort = 0
	}
	if portInt < minPort || portInt > 65535 {
		return "", 0, fmt.Errorf("invalid target port: %d", portInt)
	}
	return host, portInt, nil
}

func buildRequest(cmd byte, host string, port int) ([]byte, error) {
	req := make([]byte, 0, 6+len(host))
	req = append(req, 0x05, cmd, 0x00)
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return nil, fmt.Errorf("target host too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, []byte(host)...)
	}
	p := make([]byte, 2)
	binary.BigEndian.PutUint16(p, uint16(port))
	req = append(req, p...)
	return req, nil
}

func readReply(conn net.Conn) (string, int, byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return "", 0, 0, err
	}
	if head[0] != 0x05 {
		return "", 0, 0, fmt.Errorf("invalid socks version: %d", head[0])
	}
	rep := head[1]
	atyp := head[3]

	host, err := readAddressByType(conn, atyp)
	if err != nil {
		return "", 0, rep, err
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(conn, portBytes); err != nil {
		return "", 0, rep, err
	}
	port := int(binary.BigEndian.Uint16(portBytes))
	return host, port, rep, nil
}

func readAddressByType(r io.Reader, atyp byte) (string, error) {
	switch atyp {
	case 0x01:
		addr := make([]byte, 4)
		if _, err := io.ReadFull(r, addr); err != nil {
			return "", err
		}
		return net.IP(addr).String(), nil
	case 0x04:
		addr := make([]byte, 16)
		if _, err := io.ReadFull(r, addr); err != nil {
			return "", err
		}
		return net.IP(addr).String(), nil
	case 0x03:
		ln := make([]byte, 1)
		if _, err := io.ReadFull(r, ln); err != nil {
			return "", err
		}
		addr := make([]byte, int(ln[0]))
		if _, err := io.ReadFull(r, addr); err != nil {
			return "", err
		}
		return string(addr), nil
	default:
		return "", fmt.Errorf("unsupported atyp: %d", atyp)
	}
}
