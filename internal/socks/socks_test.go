package socks

import (
	"context"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// startFakeSocks accepts one SOCKS5 client and supports UDP ASSOCIATE by echoing
// encapsulated datagrams. It is a framing test server, not a proxy.
func startFakeSocks(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var udpMu sync.Mutex
	var udp net.PacketConn
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var greet [2]byte
		if _, err := io.ReadFull(conn, greet[:]); err != nil {
			return
		}
		methods := make([]byte, int(greet[1]))
		if _, err := io.ReadFull(conn, methods); err != nil {
			return
		}
		if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
			return
		}
		var head [4]byte
		if _, err := io.ReadFull(conn, head[:]); err != nil {
			return
		}
		if _, _, err := readAddr(conn, head[3]); err != nil {
			return
		}
		if head[1] != 0x03 {
			return
		}
		udpConn, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			return
		}
		udpMu.Lock()
		udp = udpConn
		udpMu.Unlock()
		defer udpConn.Close()
		reply, _ := encodeAddrPort(udpConn.LocalAddr().String())
		reply = append([]byte{0x05, 0x00, 0x00}, reply...)
		if _, err := conn.Write(reply); err != nil {
			return
		}
		buf := make([]byte, 65535)
		for {
			n, addr, err := udpConn.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = udpConn.WriteTo(buf[:n], addr)
		}
	}()
	return ln.Addr().String(), func() {
		_ = ln.Close()
		udpMu.Lock()
		if udp != nil {
			_ = udp.Close()
		}
		udpMu.Unlock()
		<-done
	}
}

func TestDialPacketSOCKS5UDPAssociate(t *testing.T) {
	proxyAddr, stop := startFakeSocks(t)
	defer stop()
	conn, err := DialPacket(context.Background(), proxyAddr, "127.0.0.1:9999", "", "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rw, ok := conn.(net.Conn)
	if !ok {
		t.Fatal("packet conn does not implement net.Conn")
	}
	if _, err := rw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 64)
	n, addr, err := conn.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "hello" {
		t.Fatalf("payload = %q", buf[:n])
	}
	if addr.String() != "127.0.0.1:9999" {
		t.Fatalf("source = %v", addr)
	}
}
