// This file accepts TCP connections and relays streams to configured upstreams.
package tcp

import (
	"log"
	"net"
	"sync"
	"time"

	"github.com/elrefai99/Leoxy/app/internal/http_server/shared"
)

// maxTCPConnections bounds simultaneous client connections handled by the proxy.
const maxTCPConnections = 1024

// tcpIdleTimeout closes both sides after an interval without transferred data.
const tcpIdleTimeout = 5 * time.Minute

// tcpBufferSize sets the chunk size used by each direction of a relayed stream.
const tcpBufferSize = 32 * 1024

// tcpBufferPool reduces repeated allocations while copying TCP streams.
var tcpBufferPool = sync.Pool{
	New: func() any {
		buf := make([]byte, tcpBufferSize)
		return &buf
	},
}

// connectionTracker lets shutdown close both accepted clients and their upstreams.
type connectionTracker struct {
	// mutex guards both the connection set and the terminal closed state.
	mutex  sync.Mutex
	// items contains the client and upstream sockets that shutdown must close.
	items  map[net.Conn]struct{}
	// closed rejects registrations that race with shutdown.
	closed bool
}

// track records a live socket unless shutdown has already started.
func (t *connectionTracker) track(conn net.Conn) bool {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	// Closing a late registration prevents a connection from escaping shutdown.
	if t.closed {
		_ = conn.Close()
		return false
	}
	if t.items == nil {
		t.items = make(map[net.Conn]struct{})
	}
	t.items[conn] = struct{}{}
	return true
}

// untrack removes a socket after its relay goroutine finishes.
func (t *connectionTracker) untrack(conn net.Conn) {
	t.mutex.Lock()
	delete(t.items, conn)
	t.mutex.Unlock()
}

// closeAll prevents future registrations and closes every currently tracked socket.
func (t *connectionTracker) closeAll() {
	t.mutex.Lock()
	t.closed = true
	for conn := range t.items {
		_ = conn.Close()
	}
	t.mutex.Unlock()
}

// RunTCPProxy accepts clients and starts a bounded bidirectional relay for each.
// Closing done stops the listener and all connections currently owned by the proxy.
func RunTCPProxy(listener net.Listener, target string, policy *shared.StreamPolicy, done <-chan struct{}) error {
	defer func() {
		if err := listener.Close(); err != nil && !shared.IsClosedError(err) {
			log.Printf("TCP listener close failed: %v", err)
		}
	}()
	// A buffered semaphore caps goroutines and active sockets without blocking Accept.
	connections := make(chan struct{}, maxTCPConnections)
	active := &connectionTracker{}
	go func() {
		<-done
		_ = listener.Close()
		active.closeAll()
	}()

	var delay time.Duration
	for {
		client, err := listener.Accept()
		if err != nil {
			if shared.IsClosedError(err) {
				return nil
			}
			select {
			case <-done:
				return nil
			default:
			}
			// Back off repeated temporary Accept errors to avoid a tight log/CPU loop.
			if delay == 0 {
				delay = 5 * time.Millisecond
			} else {
				delay *= 2
			}
			if delay > time.Second {
				delay = time.Second
			}
			log.Printf("TCP accept failed: %v", err)
			time.Sleep(delay)
			continue
		}
		delay = 0

		host, ok := policy.Acquire(client.RemoteAddr())
		if !ok {
			if err := client.Close(); err != nil {
				log.Printf("TCP client close failed: %v", err)
			}
			continue
		}
		// Reject excess connections immediately rather than queueing an unbounded backlog.
		select {
		case connections <- struct{}{}:
			if !active.track(client) {
				<-connections
				policy.Release(host)
				continue
			}
			go func() {
				defer func() {
					<-connections
					policy.Release(host)
					active.untrack(client)
				}()
				proxyTCPConnection(client, target, active)
			}()
		default:
			policy.Release(host)
			if err := client.Close(); err != nil {
				log.Printf("TCP client close failed: %v", err)
			}
		}
	}
}

// proxyTCPConnection dials one upstream and copies bytes in both directions.
func proxyTCPConnection(client net.Conn, target string, active *connectionTracker) {
	defer func() {
		if err := client.Close(); err != nil {
			log.Printf("TCP client close failed: %v", err)
		}
	}()
	upstream, err := net.DialTimeout("tcp", target, 10*time.Second)
	if err != nil {
		log.Printf("TCP upstream %q connection failed: %v", target, err)
		return
	}
	if !active.track(upstream) {
		return
	}
	defer func() {
		active.untrack(upstream)
		if err := upstream.Close(); err != nil {
			log.Printf("TCP upstream close failed: %v", err)
		}
	}()

	// Deadlines are refreshed after each read so only genuinely idle streams expire.
	_ = client.SetDeadline(time.Now().Add(tcpIdleTimeout))
	_ = upstream.SetDeadline(time.Now().Add(tcpIdleTimeout))
	var copies sync.WaitGroup
	copies.Add(2)
	// Each direction runs independently; CloseWrite preserves TCP half-close behavior.
	go func() {
		defer copies.Done()
		copyTCP(upstream, client, client, upstream)
		if conn, ok := upstream.(*net.TCPConn); ok {
			_ = conn.CloseWrite()
		}
	}()
	go func() {
		defer copies.Done()
		copyTCP(client, upstream, client, upstream)
		if conn, ok := client.(*net.TCPConn); ok {
			_ = conn.CloseWrite()
		}
	}()
	copies.Wait()
}

// copyTCP transfers one direction of a stream and resets both idle deadlines on data.
func copyTCP(destination, source, client, upstream net.Conn) {
	bufPtr := tcpBufferPool.Get().(*[]byte)
	defer tcpBufferPool.Put(bufPtr)
	buffer := *bufPtr
	for {
		count, readErr := source.Read(buffer)
		if count > 0 {
			deadline := time.Now().Add(tcpIdleTimeout)
			_ = client.SetDeadline(deadline)
			_ = upstream.SetDeadline(deadline)
			// net.Conn.Write may write fewer bytes than requested, so finish this chunk.
			written := 0
			for written < count {
				writeCount, err := destination.Write(buffer[written:count])
				written += writeCount
				if err != nil || writeCount == 0 {
					return
				}
			}
		}
		if readErr != nil {
			return
		}
	}
}
