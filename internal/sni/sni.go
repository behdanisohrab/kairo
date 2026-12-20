// Package sni implements the SNI router that makes split routing real: one
// listener on :443 where every connection is decided by the name in its TLS
// handshake.
package sni

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kairo/internal/config"
	"kairo/internal/database"
	"kairo/internal/metrics"
	"kairo/internal/netutil"
	"kairo/internal/state"
)

var (
	liveSNI atomic.Pointer[config.SNIConfig]

	copyBufPool = sync.Pool{
		New: func() any {
			buf := make([]byte, 32*1024)
			return &buf
		},
	}
)

// Configure atomically updates the live SNI fragmentation settings without
// racing active tunnel goroutines.
func Configure(sniCfg config.SNIConfig) {
	cp := sniCfg
	liveSNI.Store(&cp)
}

func currentSNIConfig(cfg *config.Config) config.SNIConfig {
	if p := liveSNI.Load(); p != nil {
		return *p
	}
	if cfg != nil {
		return cfg.SNI
	}
	return config.SNIConfig{}
}

// Start runs the SNI router on cfg.Listen.HTTPS, serving the given HTTP handler
// for our own hostname and tunnelling everything else to allowlisted clients.
// getCert supplies the certificate for the host SNI; it may be nil, in which
// case TLS termination is skipped and host SNI must go to host_backend instead.
// db is optional; when non-nil, device tracking is enabled.
func Start(cfg *config.Config, st *state.State, m *metrics.Metrics, handler http.Handler, getCert func(*tls.ClientHelloInfo) (*tls.Certificate, error), db *database.DB) {
	if cfg != nil {
		Configure(cfg.SNI)
	}
	ln, err := net.Listen("tcp", cfg.Listen.HTTPS)
	if err != nil {
		slog.Error("SNI router listen", "addr", cfg.Listen.HTTPS, "error", err)
		return
	}
	slog.Info("starting SNI router", "addr", cfg.Listen.HTTPS)

	var tlsConfig *tls.Config
	if getCert != nil {
		tlsConfig = &tls.Config{
			GetCertificate: getCert,
			MinVersion:     tls.VersionTLS12,
		}
	}
	if tlsConfig == nil && cfg.HostBackend == "" {
		slog.Warn("neither a certificate source nor host_backend is set; DoH/API will not be served", "addr", cfg.Listen.HTTPS)
	}

	for {
		conn, err := ln.Accept()
		if err != nil {
			continue
		}
		go handleConn(cfg, st, m, conn, handler, tlsConfig, db)
	}
}

func handleConn(cfg *config.Config, st *state.State, m *metrics.Metrics, clientConn net.Conn, handler http.Handler, tlsConfig *tls.Config, db *database.DB) {
	defer clientConn.Close()

	// Everything is read through a bufio.Reader so a PROXY protocol header can
	// be consumed without losing any ClientHello bytes that nginx may already
	// have flushed into the buffer.
	reader := bufio.NewReader(clientConn)

	peerIP := netutil.RemoteIPAddr(clientConn.RemoteAddr())
	if cfg.ProxyProtocol && peerIP != nil && peerIP.IsLoopback() {
		src, err := readProxyHeader(reader)
		if err != nil {
			slog.Warn("proxy protocol error", "peer", peerIP, "error", err)
			recordSNI(m, "proxy_error")
			return
		}
		if src != nil {
			peerIP = src
		}
	}

	_ = clientConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	hello, peeked, err := peekClientHello(reader)
	if err != nil {
		return
	}
	_ = clientConn.SetReadDeadline(time.Time{})

	sniName := strings.ToLower(strings.TrimSpace(hello.ServerName))
	if sniName == "" {
		recordSNI(m, "malformed")
		writeMalformed(clientConn)
		return
	}

	// Our own hostname: terminate TLS (or hand it to a reverse proxy) and
	// serve DoH and the API.
	if cfg.Host != "" && sniName == cfg.Host {
		recordSNI(m, "host")
		if tlsConfig != nil {
			serveTLS(cfg, clientConn, reader, peeked, handler, tlsConfig)
		} else if cfg.HostBackend != "" {
			tunnel(clientConn, reader, peeked, cfg.HostBackend, cfg)
		} else {
			slog.Warn("no handler for host SNI", "sni", sniName)
		}
		return
	}

	// Everything else is a split-routed destination, and the allowlist gate
	// Always allow loopback and server's own VPS IP
	if peerIP != nil && (peerIP.IsLoopback() || (cfg.VPSIP != "" && peerIP.String() == cfg.VPSIP) || (cfg.VPSIPv6 != "" && peerIP.String() == cfg.VPSIPv6)) {
		// allowed
	} else if !st.IsAllowedIP(peerIP) {
		allowed := false
		if db != nil && peerIP != nil {
			allowed, _ = db.IsIPAllowlistedAny(peerIP.String())
		}
		if !allowed {
			recordSNI(m, "rejected")
			slog.Info("SNI connection rejected: not allowlisted", "peer", peerIP, "sni", sniName)
			return
		}
	}

	recordSNI(m, "tunneled")

	// Resolve the owning account and enforce its data quota before tunneling.
	var uid *int
	if db != nil && peerIP != nil && !peerIP.IsLoopback() {
		if id, ok, _ := db.GetUserIDByAllowedIP(peerIP.String()); ok {
			uid = &id
			usage, limit, err := db.UserUsageAndLimit(id)
			if err == nil && limit > 0 && usage >= limit {
				recordSNI(m, "data_limited")
				slog.Info("SNI connection rejected: data limit exceeded", "peer", peerIP, "sni", sniName, "user_id", id, "usage", usage, "limit", limit)
				return
			}
		}
	}

	upBytes, downBytes := tunnel(clientConn, reader, peeked, st.TunnelAddr(sniName), cfg)

	// Log the tunnelled connection with byte usage, attributing it to the account that
	// allowlisted the source IP (best-effort, non-blocking).
	if db != nil && peerIP != nil && !peerIP.IsLoopback() {
		_ = db.LogConnection(peerIP.String(), uid, sniName, upBytes, downBytes)
	}
}

// recordSNI counts one SNI router decision by outcome.
func recordSNI(m *metrics.Metrics, outcome string) {
	if m != nil {
		m.SNIConnections.WithLabelValues(outcome).Inc()
	}
}

// readProxyHeader parses a PROXY protocol v1 header, if the connection starts
// with one, and returns the source address it advertises. A nil source with no
// error means the connection was not a PROXY connection at all.
func readProxyHeader(r *bufio.Reader) (net.IP, error) {
	head, err := r.Peek(6)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(head, []byte("PROXY ")) {
		return nil, nil
	}
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("read PROXY header: %w", err)
	}
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 || fields[0] != "PROXY" {
		return nil, fmt.Errorf("malformed PROXY header")
	}
	switch fields[1] {
	case "UNKNOWN":
		return nil, nil
	case "TCP4", "TCP6":
	default:
		return nil, fmt.Errorf("unsupported PROXY protocol %q", fields[1])
	}
	if len(fields) != 6 {
		return nil, fmt.Errorf("malformed PROXY header")
	}
	ip := net.ParseIP(fields[2])
	if ip == nil {
		return nil, fmt.Errorf("invalid source IP in PROXY header")
	}
	return ip, nil
}

const (
	maxFragments      = 64
	maxFragmentBudget = 2 * time.Second
)

// sendFragmented writes data in chunks with a micro-delay to bypass DPI SNI inspection.
func sendFragmented(w io.Writer, data []byte, chunkSize int, delayMs int) error {
	total := len(data)
	if chunkSize <= 0 || chunkSize >= total {
		_, err := w.Write(data)
		return err
	}

	if n := (total + chunkSize - 1) / chunkSize; n > maxFragments {
		chunkSize = (total + maxFragments - 1) / maxFragments
	}
	fragments := (total + chunkSize - 1) / chunkSize

	delay := time.Duration(delayMs) * time.Millisecond
	if delay < 0 {
		delay = 0
	}
	if gaps := time.Duration(fragments - 1); gaps > 0 && delay*gaps > maxFragmentBudget {
		delay = maxFragmentBudget / gaps
	}

	for offset := 0; offset < total; offset += chunkSize {
		end := offset + chunkSize
		if end > total {
			end = total
		}
		if _, err := w.Write(data[offset:end]); err != nil {
			return err
		}
		if end < total && delay > 0 {
			time.Sleep(delay)
		}
	}
	return nil
}

// tunnel relays bytes to the backend, replaying the ClientHello bytes we
// already swallowed so the destination still sees the full handshake. src is
// where the rest of the client's bytes come from; it may buffer more than
// clientConn exposes, so the raw conn is never read directly.
func tunnel(clientConn net.Conn, src io.Reader, peeked io.Reader, backendAddr string, cfg *config.Config) (bytesSent int64, bytesReceived int64) {
	if backendAddr == "" {
		slog.Error("tunnel dial skipped: empty backend address")
		return 0, 0
	}
	backend, err := net.DialTimeout("tcp", backendAddr, 5*time.Second)
	if err != nil {
		slog.Error("tunnel dial failed", "backend", backendAddr, "error", err)
		return 0, 0
	}
	defer backend.Close()

	if tc, ok := clientConn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}
	if tc, ok := backend.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}

	sniCfg := currentSNIConfig(cfg)

	var upBytes, downBytes atomic.Int64
	doneUp := make(chan struct{})
	doneDown := make(chan struct{})

	// Upstream: client -> backend
	go func() {
		defer close(doneUp)
		var totalUp int64
		if peeked != nil {
			var n int64
			var err error
			if sniCfg.EnableFragmentation && sniCfg.FragmentSize > 0 {
				data, readErr := io.ReadAll(peeked)
				if readErr == nil && len(data) > 0 {
					err = sendFragmented(backend, data, sniCfg.FragmentSize, sniCfg.FragmentDelayMs)
					n = int64(len(data))
				}
			} else {
				n, err = io.Copy(backend, peeked)
			}
			totalUp += n
			if err != nil {
				upBytes.Store(totalUp)
				_ = backend.Close()
				_ = clientConn.Close()
				return
			}
		}
		bufPtr := copyBufPool.Get().(*[]byte)
		n, err := io.CopyBuffer(backend, src, *bufPtr)
		copyBufPool.Put(bufPtr)
		totalUp += n
		upBytes.Store(totalUp)
		if err != nil {
			_ = backend.Close()
			_ = clientConn.Close()
			return
		}
		if tc, ok := backend.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		} else {
			_ = backend.Close()
		}
	}()

	// Downstream: backend -> client
	go func() {
		defer close(doneDown)
		bufPtr := copyBufPool.Get().(*[]byte)
		n, _ := io.CopyBuffer(clientConn, backend, *bufPtr)
		copyBufPool.Put(bufPtr)
		downBytes.Store(n)
		if tc, ok := clientConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		} else {
			_ = clientConn.Close()
		}
	}()

	// Wait for completion cleanly without truncating downloads:
	// - If downstream finishes (backend sent response and closed), give client 5s grace period to finish/close.
	// - If upstream finishes (client closed write side), wait for backend while actively transferring data.
	select {
	case <-doneDown:
		select {
		case <-doneUp:
		case <-time.After(5 * time.Second):
			_ = clientConn.Close()
			_ = backend.Close()
			<-doneUp
		}
	case <-doneUp:
		for {
			prevDown := downBytes.Load()
			select {
			case <-doneDown:
				return upBytes.Load(), downBytes.Load()
			case <-time.After(30 * time.Second):
				if downBytes.Load() == prevDown {
					_ = clientConn.Close()
					_ = backend.Close()
					<-doneDown
					return upBytes.Load(), downBytes.Load()
				}
			}
		}
	}

	return upBytes.Load(), downBytes.Load()
}

// serveTLS wraps the already-peeked connection so the TLS layer reads the
// ClientHello exactly once, then serves one HTTP session over it.
func serveTLS(cfg *config.Config, clientConn net.Conn, src io.Reader, peeked io.Reader, handler http.Handler, tlsConfig *tls.Config) {
	wrap := &bufferedConn{
		Conn: clientConn,
		r:    io.MultiReader(peeked, src),
	}
	tconn := tls.Server(wrap, tlsConfig)
	if err := tconn.Handshake(); err != nil {
		slog.Warn("TLS handshake failed", "host", cfg.Host, "error", err)
		return
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := srv.Serve(newSingleConnListener(tconn)); err != nil && err != net.ErrClosed {
		slog.Error("HTTP over TLS failed", "host", cfg.Host, "error", err)
	}
}

// ---------------------------------------------------------------------------
// ClientHello peeking
// ---------------------------------------------------------------------------

func peekClientHello(reader io.Reader) (*tls.ClientHelloInfo, *bytes.Buffer, error) {
	peeked := new(bytes.Buffer)
	hello, err := readClientHello(io.TeeReader(reader, peeked))
	if err != nil {
		return nil, nil, err
	}
	return hello, peeked, nil
}

func readClientHello(reader io.Reader) (*tls.ClientHelloInfo, error) {
	ch := make(chan *tls.ClientHelloInfo, 1)
	tlsConfig := &tls.Config{
		GetConfigForClient: func(argHello *tls.ClientHelloInfo) (*tls.Config, error) {
			select {
			case ch <- argHello:
			default:
			}
			return nil, nil
		},
	}
	err := tls.Server(readOnlyConn{reader: reader}, tlsConfig).Handshake()
	select {
	case hello := <-ch:
		return hello, nil
	default:
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("failed to read ClientHello")
	}
}

// readOnlyConn is the read-only face we give the TLS stack while peeking.
type readOnlyConn struct {
	reader io.Reader
}

func (c readOnlyConn) Read(p []byte) (int, error)         { return c.reader.Read(p) }
func (c readOnlyConn) Write(_ []byte) (int, error)        { return 0, io.ErrClosedPipe }
func (c readOnlyConn) Close() error                       { return nil }
func (c readOnlyConn) LocalAddr() net.Addr                { return nil }
func (c readOnlyConn) RemoteAddr() net.Addr               { return nil }
func (c readOnlyConn) SetDeadline(_ time.Time) error      { return nil }
func (c readOnlyConn) SetReadDeadline(_ time.Time) error  { return nil }
func (c readOnlyConn) SetWriteDeadline(_ time.Time) error { return nil }

// bufferedConn replays the peeked bytes before falling through to the wire.
type bufferedConn struct {
	net.Conn
	r io.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// singleConnListener turns one TLS connection into something http.Server.Serve
// will accept. The first Accept returns the connection; later calls block until
// the connection closes instead of erroring out, so cleanup never races the
// serving goroutine. Took longer to get right than it looks.
type singleConnListener struct {
	conn   net.Conn
	closed chan struct{}
	once   sync.Once
}

func newSingleConnListener(conn net.Conn) *singleConnListener {
	l := &singleConnListener{closed: make(chan struct{})}
	l.conn = &trackedConn{Conn: conn, onClose: func() { l.once.Do(func() { close(l.closed) }) }}
	return l
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	if l.conn != nil {
		c := l.conn
		l.conn = nil
		return c, nil
	}
	<-l.closed
	return nil, net.ErrClosed
}

func (l *singleConnListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *singleConnListener) Addr() net.Addr {
	if l.conn != nil {
		return l.conn.LocalAddr()
	}
	return dummyAddr{}
}

type trackedConn struct {
	net.Conn
	onClose func()
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	if c.onClose != nil {
		onClose := c.onClose
		c.onClose = nil
		onClose()
	}
	return err
}

type dummyAddr struct{}

func (dummyAddr) Network() string { return "tcp" }
func (dummyAddr) String() string  { return "" }

// writeMalformed sends a plain HTTP error for connections without an SNI.
func writeMalformed(conn net.Conn) {
	response := "HTTP/1.1 502 Bad Gateway\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Length: 19\r\n" +
		"Connection: close\r\n" +
		"\r\n" +
		"malformed TLS request"
	_, _ = conn.Write([]byte(response))
}
