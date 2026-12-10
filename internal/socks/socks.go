package socks

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// Dial opens a SOCKS5 CONNECT through the given listener. It is used for
// per-node measurement listeners, never for the host's live traffic.
func Dial(ctx context.Context, proxyAddr, targetAddr, user, pass string, timeout time.Duration) (net.Conn, error) {
	conn, err := handshake(ctx, proxyAddr, user, pass, timeout)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	if _, err := socksCommand(conn, 0x01, targetAddr); err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return conn, nil
}

// DialPacket opens a SOCKS5 UDP ASSOCIATE through the given listener. The
// returned PacketConn also implements net.Conn for the target address, matching
// the connected path dialer contract.
func DialPacket(ctx context.Context, proxyAddr, targetAddr, user, pass string, timeout time.Duration) (net.PacketConn, error) {
	conn, err := handshake(ctx, proxyAddr, user, pass, timeout)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	relay, err := socksCommand(conn, 0x03, "0.0.0.0:0")
	if err != nil {
		return nil, err
	}
	proxyHost, _, err := net.SplitHostPort(proxyAddr)
	if err != nil {
		return nil, err
	}
	relayHost, relayPort, err := net.SplitHostPort(relay)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(relayHost); ip == nil || ip.IsUnspecified() {
		relayHost = proxyHost
	}
	udpAddr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(relayHost, relayPort))
	if err != nil {
		return nil, err
	}
	udp, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		return nil, err
	}
	target, err := net.ResolveUDPAddr("udp", targetAddr)
	if err != nil {
		_ = udp.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return &packetConn{ctrl: conn, udp: udp, target: target}, nil
}

func handshake(ctx context.Context, proxyAddr, user, pass string, timeout time.Duration) (net.Conn, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer close(done)

	methods := []byte{0x00}
	if user != "" || pass != "" {
		methods = []byte{0x00, 0x02}
	}
	if _, err := conn.Write([]byte{0x05, byte(len(methods))}); err == nil {
		_, err = conn.Write(methods)
	}
	if err != nil {
		return nil, err
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return nil, err
	}
	if resp[0] != 0x05 {
		return nil, fmt.Errorf("socks5: bad version %d", resp[0])
	}
	switch resp[1] {
	case 0x00:
	case 0x02:
		if err := socksAuth(conn, user, pass); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("socks5: no acceptable auth method (0x%02x)", resp[1])
	}
	ok = true
	return conn, nil
}

func socksCommand(conn net.Conn, command byte, targetAddr string) (string, error) {
	req, err := encodeAddrPort(targetAddr)
	if err != nil {
		return "", err
	}
	req = append([]byte{0x05, command, 0x00}, req...)
	if _, err := conn.Write(req); err != nil {
		return "", err
	}
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return "", err
	}
	if head[0] != 0x05 {
		return "", fmt.Errorf("socks5: bad reply version %d", head[0])
	}
	if head[1] != 0x00 {
		return "", fmt.Errorf("socks5: command 0x%02x failed (reply 0x%02x)", command, head[1])
	}
	host, port, err := readAddr(conn, head[3])
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func encodeAddrPort(targetAddr string) ([]byte, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, fmt.Errorf("socks5: invalid target %q: %w", targetAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return nil, fmt.Errorf("socks5: invalid port %q", portStr)
	}
	var out []byte
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			out = append(out, 0x01)
			out = append(out, v4...)
		} else {
			out = append(out, 0x04)
			out = append(out, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return nil, errors.New("socks5: target host too long")
		}
		out = append(out, 0x03, byte(len(host)))
		out = append(out, []byte(host)...)
	}
	out = binary.BigEndian.AppendUint16(out, uint16(port))
	return out, nil
}

func readAddr(r io.Reader, atyp byte) (string, int, error) {
	var host string
	switch atyp {
	case 0x01:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, err
		}
		host = net.IP(b[:]).String()
	case 0x04:
		var b [16]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, err
		}
		host = net.IP(b[:]).String()
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return "", 0, err
		}
		b := make([]byte, int(l[0]))
		if _, err := io.ReadFull(r, b); err != nil {
			return "", 0, err
		}
		host = string(b)
	default:
		return "", 0, fmt.Errorf("socks5: unknown address type 0x%02x", atyp)
	}
	var p [2]byte
	if _, err := io.ReadFull(r, p[:]); err != nil {
		return "", 0, err
	}
	return host, int(binary.BigEndian.Uint16(p[:])), nil
}

func socksAuth(conn net.Conn, user, pass string) error {
	if len(user) > 255 || len(pass) > 255 {
		return errors.New("socks5: credentials too long")
	}
	msg := []byte{0x01, byte(len(user))}
	msg = append(msg, []byte(user)...)
	msg = append(msg, byte(len(pass)))
	msg = append(msg, []byte(pass)...)
	if _, err := conn.Write(msg); err != nil {
		return err
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return err
	}
	if resp[1] != 0x00 {
		return fmt.Errorf("socks5: authentication failed (status 0x%02x)", resp[1])
	}
	return nil
}
