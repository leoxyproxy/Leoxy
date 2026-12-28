// This file tests UDP proxy relaying, client sessions, and shutdown.
package udp

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

// startEcho runs a local UDP server that returns each datagram to its sender.
func startEcho(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("close echo socket: %v", err)
		}
	})
	go func() {
		buffer := make([]byte, 65535)
		for {
			n, addr, err := conn.ReadFromUDP(buffer)
			if err != nil {
				return
			}
			if _, err := conn.WriteToUDP(buffer[:n], addr); err != nil && !errors.Is(err, net.ErrClosed) {
				t.Errorf("write echo datagram: %v", err)
				return
			}
		}
	}()
	return conn.LocalAddr().String()
}

// startProxy launches the UDP proxy and returns its address plus shutdown handles.
func startProxy(t *testing.T, target string) (*net.UDPAddr, func(), <-chan error) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	errs := make(chan error, 1)
	go func() { errs <- RunUDPProxy(conn, target, nil, done) }()
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	t.Cleanup(stop)
	return conn.LocalAddr().(*net.UDPAddr), stop, errs
}

// roundTrip sends one payload and waits for the matching echoed datagram.
func roundTrip(client *net.UDPConn, payload string) (string, error) {
	if err := client.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return "", err
	}
	if _, err := client.Write([]byte(payload)); err != nil {
		return "", err
	}
	buffer := make([]byte, 1024)
	n, err := client.Read(buffer)
	if err != nil {
		return "", err
	}
	return string(buffer[:n]), nil
}

// dial opens a test client socket and registers cleanup with the test.
func dial(t *testing.T, proxy *net.UDPAddr) *net.UDPConn {
	t.Helper()
	client, err := net.DialUDP("udp", nil, proxy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("close UDP client: %v", err)
		}
	})
	return client
}

// TestUDPProxyRelaysDatagrams verifies one client datagram reaches and returns from the upstream.
func TestUDPProxyRelaysDatagrams(t *testing.T) {
	proxy, _, _ := startProxy(t, startEcho(t))

	reply, err := roundTrip(dial(t, proxy), "ping")
	if err != nil {
		t.Fatal(err)
	}
	if reply != "ping" {
		t.Fatalf("reply = %q, want ping", reply)
	}
}

// TestUDPProxyKeepsOneSessionPerClient verifies repeated echoed-payload round trips from one client.
func TestUDPProxyKeepsOneSessionPerClient(t *testing.T) {
	proxy, _, _ := startProxy(t, startEcho(t))
	client := dial(t, proxy)

	for _, payload := range []string{"one", "two", "three"} {
		reply, err := roundTrip(client, payload)
		if err != nil {
			t.Fatal(err)
		}
		if reply != payload {
			t.Fatalf("reply = %q, want %q", reply, payload)
		}
	}
}

// TestUDPProxySeparatesClients verifies separate source sockets get independent reply paths.
func TestUDPProxySeparatesClients(t *testing.T) {
	proxy, _, _ := startProxy(t, startEcho(t))
	first := dial(t, proxy)
	second := dial(t, proxy)

	replyA, err := roundTrip(first, "from-a")
	if err != nil {
		t.Fatal(err)
	}
	replyB, err := roundTrip(second, "from-b")
	if err != nil {
		t.Fatal(err)
	}
	if replyA != "from-a" || replyB != "from-b" {
		t.Fatalf("replies = %q and %q", replyA, replyB)
	}
}

// TestUDPProxyStopsWhenDoneIsClosed verifies shutdown unblocks the listener and returns cleanly.
func TestUDPProxyStopsWhenDoneIsClosed(t *testing.T) {
	_, stop, errs := startProxy(t, startEcho(t))

	stop()

	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("RunUDPProxy returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunUDPProxy did not stop")
	}
}
