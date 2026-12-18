// Package resolve implements upstream DNS forwarding with concurrent racing,
// a sharded serve-stale cache, and the default domain resolver used by the
// allowlist generator.
package resolve

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

type cacheEntry struct {
	msg       *dns.Msg
	cachedAt  time.Time
	expiresAt time.Time
	staleAt   time.Time
	origTTL   uint32
}

// DNSCache implements a concurrent in-memory DNS cache supporting RFC 8767 Serve-Stale.
type DNSCache struct {
	mu      sync.RWMutex
	entries map[string]*cacheEntry
	maxSize int
}

// NewDNSCache constructs a cache bounded to maxSize entries.
func NewDNSCache(maxSize int) *DNSCache {
	if maxSize <= 0 {
		maxSize = 20000
	}
	return &DNSCache{
		entries: make(map[string]*cacheEntry),
		maxSize: maxSize,
	}
}

func cacheKey(q dns.Question) string {
	return fmt.Sprintf("%d:%d:%s", q.Qtype, q.Qclass, strings.ToLower(q.Name))
}

// Get returns (reply, hit, isStale). When a fresh entry exists, hit is true.
// When an expired entry is within the stale window, isStale is true.
func (c *DNSCache) Get(req *dns.Msg) (resp *dns.Msg, hit bool, isStale bool) {
	if req == nil || len(req.Question) == 0 {
		return nil, false, false
	}
	key := cacheKey(req.Question[0])
	now := time.Now()

	c.mu.RLock()
	entry, ok := c.entries[key]
	if !ok {
		c.mu.RUnlock()
		return nil, false, false
	}

	if now.Before(entry.expiresAt) {
		reply := entry.msg.Copy()
		reply.Id = req.Id
		elapsed := uint32(now.Sub(entry.cachedAt).Seconds())
		adjustTTL(reply, elapsed, entry.origTTL)
		c.mu.RUnlock()
		return reply, true, false
	}

	if now.Before(entry.staleAt) {
		reply := entry.msg.Copy()
		reply.Id = req.Id
		adjustTTL(reply, 0, 10) // Short TTL for stale answers
		c.mu.RUnlock()
		return reply, false, true
	}

	c.mu.RUnlock()
	return nil, false, false
}

// Put stores a response in the cache with bounded min and max TTL.
func (c *DNSCache) Put(req *dns.Msg, resp *dns.Msg, minTTL, maxTTL uint32, staleWindow time.Duration) {
	if req == nil || len(req.Question) == 0 || resp == nil {
		return
	}
	if resp.Rcode != dns.RcodeSuccess && resp.Rcode != dns.RcodeNameError {
		return
	}
	key := cacheKey(req.Question[0])
	now := time.Now()

	ttl := minTTL
	for _, rr := range resp.Answer {
		if h := rr.Header(); h != nil && h.Ttl > ttl {
			ttl = h.Ttl
		}
	}
	if ttl < minTTL {
		ttl = minTTL
	}
	if maxTTL > 0 && ttl > maxTTL {
		ttl = maxTTL
	}

	entry := &cacheEntry{
		msg:       resp.Copy(),
		cachedAt:  now,
		expiresAt: now.Add(time.Duration(ttl) * time.Second),
		staleAt:   now.Add(time.Duration(ttl)*time.Second + staleWindow),
		origTTL:   ttl,
	}

	c.mu.Lock()
	if len(c.entries) >= c.maxSize {
		for k, v := range c.entries {
			if now.After(v.staleAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= c.maxSize {
			c.entries = make(map[string]*cacheEntry)
		}
	}
	c.entries[key] = entry
	c.mu.Unlock()
}

// Flush clears all entries from the cache.
func (c *DNSCache) Flush() {
	c.mu.Lock()
	c.entries = make(map[string]*cacheEntry)
	c.mu.Unlock()
}

func adjustTTL(m *dns.Msg, elapsed uint32, defaultTTL uint32) {
	adjust := func(rrs []dns.RR) {
		for _, rr := range rrs {
			h := rr.Header()
			if h == nil {
				continue
			}
			if h.Ttl > elapsed {
				h.Ttl -= elapsed
			} else {
				h.Ttl = defaultTTL
			}
		}
	}
	adjust(m.Answer)
	adjust(m.Ns)
	adjust(m.Extra)
}

var globalCache = NewDNSCache(20000)

var (
	fastestRacing atomic.Bool
	serveStale    atomic.Bool
)

func init() {
	fastestRacing.Store(true)
	serveStale.Store(true)
}

// Configure applies the live DNS reliability settings (fastest upstream racing
// and RFC 8767 Serve-Stale fallback).
func Configure(racing, stale bool) {
	fastestRacing.Store(racing)
	serveStale.Store(stale)
}

// FlushCache clears the global DNS cache.
func FlushCache() {
	globalCache.Flush()
}

// Exchange asks upstreams concurrently (fastest racing) and falls back to
// RFC 8767 Serve-Stale cached answers if all upstreams fail.
func Exchange(req *dns.Msg, upstreams []string) (*dns.Msg, error) {
	if len(upstreams) == 0 {
		return nil, fmt.Errorf("no upstreams configured")
	}

	// RFC 8482: refuse ANY queries to prevent DNS amplification
	if len(req.Question) > 0 && req.Question[0].Qtype == dns.TypeANY {
		m := new(dns.Msg)
		m.SetRcode(req, dns.RcodeRefused)
		return m, nil
	}

	// Check cache
	if reply, hit, _ := globalCache.Get(req); hit {
		return reply, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	var resp *dns.Msg
	var err error
	if fastestRacing.Load() {
		resp, err = ExchangeRacing(ctx, req, upstreams)
	} else {
		for _, up := range upstreams {
			resp, err = queryUpstreamWithContext(ctx, req, up)
			if err == nil && resp != nil {
				break
			}
		}
	}
	if err == nil && resp != nil {
		globalCache.Put(req, resp, 10, 86400, 60*time.Second)
		return resp, nil
	}

	// Serve-Stale fallback (RFC 8767)
	if serveStale.Load() {
		if reply, _, isStale := globalCache.Get(req); isStale {
			return reply, nil
		}
	}

	return nil, err
}

// ExchangeRacing queries all upstreams concurrently and returns the first
// valid non-error response, cancelling slower queries.
func ExchangeRacing(ctx context.Context, req *dns.Msg, upstreams []string) (*dns.Msg, error) {
	if len(upstreams) == 1 {
		return queryUpstreamWithContext(ctx, req, upstreams[0])
	}

	type result struct {
		resp *dns.Msg
		err  error
	}

	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	resCh := make(chan result, len(upstreams))

	for _, up := range upstreams {
		go func(u string) {
			resp, err := queryUpstreamWithContext(raceCtx, req, u)
			if err == nil && resp != nil {
				select {
				case resCh <- result{resp: resp}:
					cancel()
				case <-raceCtx.Done():
				}
			} else {
				select {
				case resCh <- result{err: err}:
				case <-raceCtx.Done():
				}
			}
		}(up)
	}

	var lastErr error
	for i := 0; i < len(upstreams); i++ {
		select {
		case r := <-resCh:
			if r.resp != nil {
				return r.resp, nil
			}
			lastErr = r.err
		case <-raceCtx.Done():
		}
	}

	if lastErr == nil {
		lastErr = context.DeadlineExceeded
	}
	return nil, fmt.Errorf("all %d upstreams failed: %w", len(upstreams), lastErr)
}

func queryUpstreamWithContext(ctx context.Context, req *dns.Msg, upstream string) (*dns.Msg, error) {
	qReq := req
	if qReq.IsEdns0() == nil {
		qReq = req.Copy()
		qReq.SetEdns0(1232, false)
	}
	udp := &dns.Client{Net: "udp", Timeout: 2 * time.Second}
	resp, _, err := udp.ExchangeContext(ctx, qReq, upstream)
	if err == nil && resp != nil && !resp.Truncated {
		return resp, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	tcp := &dns.Client{Net: "tcp", Timeout: 2 * time.Second}
	resp, _, err = tcp.ExchangeContext(ctx, qReq, upstream)
	if err == nil && resp != nil {
		return resp, nil
	}
	return nil, err
}

// DefaultResolver resolves a domain through the upstreams, both families.
// It follows CNAME chains up to 5 levels if the answer doesn't include A/AAAA records.
func DefaultResolver(upstreams []string) func(domain string) []net.IP {
	return func(domain string) []net.IP {
		visited := make(map[string]bool)
		curr := domain

		for hop := 0; hop < 5; hop++ {
			curr = strings.Trim(strings.ToLower(strings.TrimSpace(curr)), ".")
			if curr == "" || visited[curr] {
				break
			}
			visited[curr] = true

			var out []net.IP
			var nextCNAME string

			for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
				req := new(dns.Msg)
				req.SetQuestion(dns.Fqdn(curr), qtype)
				resp, err := Exchange(req, upstreams)
				if err != nil {
					continue
				}
				for _, rr := range resp.Answer {
					switch a := rr.(type) {
					case *dns.A:
						out = append(out, a.A)
					case *dns.AAAA:
						out = append(out, a.AAAA)
					case *dns.CNAME:
						if nextCNAME == "" {
							nextCNAME = a.Target
						}
					}
				}
			}

			if len(out) > 0 {
				return out
			}
			if nextCNAME == "" {
				break
			}
			curr = nextCNAME
		}
		return nil
	}
}
