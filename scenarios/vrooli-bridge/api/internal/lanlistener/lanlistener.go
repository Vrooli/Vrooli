// Package lanlistener adapts a net.Listener so one port can serve ordinary
// HTTP/1.1 and TLS 1.3 connections without a proxy or protocol downgrade.
package lanlistener

import (
	"crypto/tls"
	"net"
	"sync"
	"time"
)

const (
	defaultFirstByteTimeout = 5 * time.Second
	defaultMaxPendingReads  = 64
	tlsHandshakeRecordType  = 0x16
)

// New wraps base with protocol detection for plain HTTP and TLS 1.3.
//
// The returned listener hands TLS connections to net/http as *tls.Conn values
// so the standard server performs the handshake and populates Request.TLS.
func New(base net.Listener, tlsConfig *tls.Config) net.Listener {
	return newListener(base, tlsConfig, defaultFirstByteTimeout, defaultMaxPendingReads)
}

func newListener(base net.Listener, tlsConfig *tls.Config, firstByteTimeout time.Duration, maxPending int) *listener {
	if base == nil {
		panic("lanlistener: nil base listener")
	}
	if tlsConfig == nil {
		panic("lanlistener: nil TLS config")
	}
	if firstByteTimeout <= 0 {
		panic("lanlistener: non-positive first-byte timeout")
	}
	if maxPending <= 0 {
		panic("lanlistener: non-positive pending-read limit")
	}

	config := tlsConfig.Clone()
	if config.MinVersion < tls.VersionTLS13 {
		config.MinVersion = tls.VersionTLS13
	}

	l := &listener{
		base:      base,
		tlsConfig: config,
		timeout:   firstByteTimeout,
		slots:     make(chan struct{}, maxPending),
		ready:     make(chan acceptResult),
		done:      make(chan struct{}),
		pending:   make(map[net.Conn]struct{}),
	}
	l.wg.Add(1)
	go l.dispatch()
	return l
}

type listener struct {
	base      net.Listener
	tlsConfig *tls.Config
	timeout   time.Duration
	slots     chan struct{}

	ready chan acceptResult
	done  chan struct{}

	closeOnce sync.Once
	closeErr  error

	mu      sync.Mutex
	closed  bool
	pending map[net.Conn]struct{}
	wg      sync.WaitGroup
}

type acceptResult struct {
	conn net.Conn
	err  error
}

// dispatch accepts connections and starts bounded first-byte probes. Stalled
// clients therefore cannot block Accept or create an unbounded number of reads.
func (l *listener) dispatch() {
	defer l.wg.Done()

	for {
		select {
		case <-l.done:
			return
		case l.slots <- struct{}{}:
		}

		c, err := l.base.Accept()
		if err != nil {
			if c != nil {
				_ = c.Close()
			}
			<-l.slots
			if l.isClosed() {
				return
			}
			if !l.send(acceptResult{err: err}) {
				return
			}
			continue
		}

		if !l.track(c) {
			_ = c.Close()
			<-l.slots
			return
		}
		go l.sniff(c)
	}
}

func (l *listener) sniff(c net.Conn) {
	defer l.wg.Done()
	defer func() { <-l.slots }()

	first, err := readFirstByte(c, l.timeout)
	if err == nil {
		err = c.SetReadDeadline(time.Time{})
	}

	// Detach before handing the connection off: from this point on its
	// lifecycle belongs to the caller (normally http.Server), not Close.
	if !l.detach(c) || err != nil {
		_ = c.Close()
		return
	}

	var conn net.Conn = &prefixedConn{Conn: c, first: first, hasFirst: true}
	if first == tlsHandshakeRecordType {
		conn = tls.Server(conn, l.tlsConfig)
	}

	select {
	case l.ready <- acceptResult{conn: conn}:
	case <-l.done:
		_ = c.Close()
	}
}

func readFirstByte(c net.Conn, timeout time.Duration) (byte, error) {
	if err := c.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return 0, err
	}

	var b [1]byte
	for {
		n, err := c.Read(b[:])
		if n > 0 {
			return b[0], nil
		}
		if err != nil {
			return 0, err
		}
	}
}

func (l *listener) track(c net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	l.pending[c] = struct{}{}
	l.wg.Add(1)
	return true
}

func (l *listener) detach(c net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.pending, c)
	return !l.closed
}

func (l *listener) send(result acceptResult) bool {
	select {
	case l.ready <- result:
		return true
	case <-l.done:
		return false
	}
}

func (l *listener) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

// Accept returns the next protocol-classified connection. Per-connection
// probe failures close that connection without disturbing the accept loop.
func (l *listener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case result := <-l.ready:
		if l.isClosed() {
			if result.conn != nil {
				_ = result.conn.Close()
			}
			return nil, net.ErrClosed
		}
		if result.err != nil {
			return nil, result.err
		}
		return result.conn, nil
	}
}

// Close stops Accept, releases connections still awaiting their first byte,
// and leaves already handed-off connections under their caller's ownership.
func (l *listener) Close() error {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		l.closed = true
		pending := make([]net.Conn, 0, len(l.pending))
		for c := range l.pending {
			pending = append(pending, c)
		}
		l.mu.Unlock()

		close(l.done)
		l.closeErr = l.base.Close()
		for _, c := range pending {
			_ = c.Close()
		}
		l.wg.Wait()
	})
	return l.closeErr
}

func (l *listener) Addr() net.Addr {
	return l.base.Addr()
}

var _ net.Listener = (*listener)(nil)

// prefixedConn replays the sniffed byte before reading from the socket.
type prefixedConn struct {
	net.Conn

	mu       sync.Mutex
	first    byte
	hasFirst bool
}

func (c *prefixedConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	if c.hasFirst {
		if len(p) == 0 {
			c.mu.Unlock()
			return 0, nil
		}
		p[0] = c.first
		c.first = 0
		c.hasFirst = false
		c.mu.Unlock()
		return 1, nil
	}
	c.mu.Unlock()
	return c.Conn.Read(p)
}
