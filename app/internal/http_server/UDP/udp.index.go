// This file proxies UDP datagrams using per-client sessions and idle cleanup.
package udp

import (
	"log"
	"net"
	"sync"
	"time"

	"github.com/elrefai99/Leoxy/app/internal/http_server/shared"
)

// udpSessionIdleTimeout bounds how long an inactive client mapping remains open.
const udpSessionIdleTimeout = 5 * time.Minute

// maxUDPSessions caps per-client sockets so UDP traffic cannot grow without bound.
const maxUDPSessions = 4096

// udpBufferSize can hold the largest UDP datagram payload.
const udpBufferSize = 65535

// udpBufferPool reuses receive buffers across the goroutines serving UDP sessions.
var udpBufferPool = sync.Pool{
	New: func() any {
		buf := make([]byte, udpBufferSize)
		return &buf
	},
}

// udpSession pairs one client address with its upstream socket and activity state.
type udpSession struct {
	// connection is a connected UDP socket dedicated to this client and upstream.
	connection   *net.UDPConn
	// client is the listener address that should receive upstream replies.
	client       *net.UDPAddr
	// host is the policy key whose active connection count this session owns.
	host         string
	// lastActivity is updated on traffic in either direction for idle cleanup.
	lastActivity time.Time
}

// sessionTable owns the client-to-upstream mappings and their stream policy slots.
type sessionTable struct {
	mutex    sync.Mutex
	sessions map[string]*udpSession
	policy   *shared.StreamPolicy
}

// RunUDPProxy relays datagrams between conn's clients and target until shutdown.
// Each client address gets one upstream socket, preserving the return path for replies.
func RunUDPProxy(conn *net.UDPConn, target string, policy *shared.StreamPolicy, done <-chan struct{}) error {
	defer func() {
		if err := conn.Close(); err != nil && !shared.IsClosedError(err) {
			log.Printf("UDP listener close failed: %v", err)
		}
	}()
	upstreamAddr, err := net.ResolveUDPAddr("udp", target)
	if err != nil {
		return err
	}

	table := &sessionTable{sessions: make(map[string]*udpSession), policy: policy}
	// Shutdown closes the listener to unblock ReadFromUDP, then closes every upstream.
	go func() {
		<-done
		_ = conn.Close()
		table.closeAll()
	}()
	go table.sweep(done)

	buffer := make([]byte, 65535)
	for {
		n, clientAddr, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if shared.IsClosedError(err) {
				return nil
			}
			return err
		}

		// Reuse an existing client mapping or reserve a new one before forwarding.
		session := table.lookup(clientAddr.String())
		if session == nil {
			session = table.create(conn, clientAddr, upstreamAddr, target)
			if session == nil {
				continue
			}
		}
		if _, err := session.connection.Write(buffer[:n]); err != nil && !shared.IsClosedError(err) {
			log.Printf("UDP upstream %q write failed: %v", target, err)
		}
	}
}

// lookup returns a client session and marks it active for idle-timeout accounting.
func (t *sessionTable) lookup(key string) *udpSession {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	session := t.sessions[key]
	if session != nil {
		session.lastActivity = time.Now()
	}
	return session
}

// touch refreshes activity after a reply arrives from the upstream.
func (t *sessionTable) touch(session *udpSession) {
	t.mutex.Lock()
	session.lastActivity = time.Now()
	t.mutex.Unlock()
}

// create reserves policy capacity, opens the upstream socket, and starts its reply relay.
func (t *sessionTable) create(listener *net.UDPConn, client, upstream *net.UDPAddr, target string) *udpSession {
	// Check capacity before opening resources, then check again after dialing because
	// concurrent first packets can pass the initial check at the same time.
	t.mutex.Lock()
	full := len(t.sessions) >= maxUDPSessions
	t.mutex.Unlock()
	if full {
		return nil
	}
	host, ok := t.policy.Acquire(client)
	if !ok {
		return nil
	}
	connection, err := net.DialUDP("udp", nil, upstream)
	if err != nil {
		t.policy.Release(host)
		log.Printf("UDP upstream %q connection failed: %v", target, err)
		return nil
	}
	session := &udpSession{connection: connection, client: client, host: host, lastActivity: time.Now()}
	key := client.String()

	t.mutex.Lock()
	if len(t.sessions) >= maxUDPSessions {
		t.mutex.Unlock()
		_ = connection.Close()
		t.policy.Release(host)
		return nil
	}
	t.sessions[key] = session
	t.mutex.Unlock()

	go t.relay(listener, key, session)
	return session
}

// remove releases the policy slot only when the table still contains this session.
func (t *sessionTable) remove(key string, session *udpSession) {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	// A stale relay must not remove a newer session created for the same client key.
	if t.sessions[key] != session {
		return
	}
	delete(t.sessions, key)
	t.policy.Release(session.host)
}

// closeAll closes upstream sockets to unblock all active relay goroutines.
func (t *sessionTable) closeAll() {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	for _, session := range t.sessions {
		_ = session.connection.Close()
	}
}

// sweep periodically reclaims sessions that have seen no client or upstream traffic.
func (t *sessionTable) sweep(done <-chan struct{}) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-ticker.C:
			// Remove and close idle sessions while holding the lock so lookups cannot
			// revive a mapping at the same time it is being expired.
			t.mutex.Lock()
			for key, session := range t.sessions {
				if now.Sub(session.lastActivity) >= udpSessionIdleTimeout {
					delete(t.sessions, key)
					t.policy.Release(session.host)
					_ = session.connection.Close()
				}
			}
			t.mutex.Unlock()
		}
	}
}

// relay copies upstream replies to the original client until the session socket closes.
func (t *sessionTable) relay(listener *net.UDPConn, key string, session *udpSession) {
	defer t.remove(key, session)
	defer func() {
		if err := session.connection.Close(); err != nil && !shared.IsClosedError(err) {
			log.Printf("UDP upstream close failed: %v", err)
		}
	}()
	// The pool stores pointers to slices so Put can return the same backing array.
	bufPtr := udpBufferPool.Get().(*[]byte)
	defer udpBufferPool.Put(bufPtr)
	buffer := *bufPtr
	for {
		n, err := session.connection.Read(buffer)
		if err != nil {
			return
		}
		t.touch(session)
		if _, err := listener.WriteToUDP(buffer[:n], session.client); err != nil {
			return
		}
	}
}
