package socks

import (
	"bytes"
	"fmt"
	"net"
	"time"
)

// packetConn wraps a SOCKS5 UDP association. The TCP control connection must
// stay open for the lifetime of the association.
type packetConn struct {
	ctrl   net.Conn
	udp    *net.UDPConn
	target *net.UDPAddr
}

func (c *packetConn) ReadFrom(p []byte) (int, net.Addr, error) {
	buf := make([]byte, 65535)
	n, err := c.udp.Read(buf)
	if err != nil {
		return 0, nil, err
	}
	payload, src, err := decodeDatagram(buf[:n])
	if err != nil {
		return 0, nil, err
	}
	return copy(p, payload), src, nil
}

func (c *packetConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	var target string
	switch a := addr.(type) {
	case *net.UDPAddr:
		target = a.String()
	default:
		target = addr.String()
	}
	header, err := encodeAddrPort(target)
	if err != nil {
		return 0, err
	}
	packet := append([]byte{0x00, 0x00, 0x00}, header...)
	packet = append(packet, p...)
	if _, err := c.udp.Write(packet); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *packetConn) Read(p []byte) (int, error) {
	n, _, err := c.ReadFrom(p)
	return n, err
}

func (c *packetConn) Write(p []byte) (int, error) { return c.WriteTo(p, c.target) }

func (c *packetConn) Close() error {
	err1 := c.udp.Close()
	err2 := c.ctrl.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

func (c *packetConn) LocalAddr() net.Addr { return c.udp.LocalAddr() }

func (c *packetConn) RemoteAddr() net.Addr { return c.target }

func (c *packetConn) SetDeadline(t time.Time) error { return c.udp.SetDeadline(t) }

func (c *packetConn) SetReadDeadline(t time.Time) error { return c.udp.SetReadDeadline(t) }

func (c *packetConn) SetWriteDeadline(t time.Time) error { return c.udp.SetWriteDeadline(t) }

func decodeDatagram(raw []byte) ([]byte, net.Addr, error) {
	if len(raw) < 4 {
		return nil, nil, fmt.Errorf("socks5 udp: short datagram")
	}
	if raw[0] != 0 || raw[1] != 0 {
		return nil, nil, fmt.Errorf("socks5 udp: invalid reserved bytes")
	}
	if raw[2] != 0 {
		return nil, nil, fmt.Errorf("socks5 udp: fragmentation unsupported")
	}
	reader := bytes.NewReader(raw[4:])
	host, port, err := readAddr(reader, raw[3])
	if err != nil {
		return nil, nil, err
	}
	offset := len(raw) - reader.Len()
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, nil, fmt.Errorf("socks5 udp: non-IP source %q", host)
	}
	src := &net.UDPAddr{IP: ip, Port: port}
	return raw[offset:], src, nil
}

var _ net.PacketConn = (*packetConn)(nil)
var _ net.Conn = (*packetConn)(nil)
