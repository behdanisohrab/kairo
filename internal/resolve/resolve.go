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
	"golang.org/x/sync/singleflight"
)

const numCacheShards = 32

type cacheEntry struct {
	msg       *dns.Msg
	cachedAt  time.Time
	expiresAt time.Time
	staleAt   time.Time
	origTTL   uint32
}

type cacheShard struct {
	mu      sync.RWMutex
	entries map[string]*cacheEntry
	maxSize int
}

// DNSCache implements a sharded, concurrent in-memory DNS cache supporting
// RFC 8767 Serve-Stale.
type DNSCache struct {
	shards [numCacheShards]cacheShard
}

// NewDNSCache constructs a sharded cache bounded to approximately maxSize entries.
func NewDNSCache(maxSize int) *DNSCache {
	if maxSize <= 0 {
		maxSize = 20000
	}

	shardMax := (maxSize + numCacheShards - 1) / numCacheShards
	if shardMax < 1 {
		shardMax = 1
	}

	c := &DNSCache{}
	for i := range c.shards {
		c.shards[i] = cacheShard{
			entries: make(map[string]*cacheEntry),
			maxSize: shardMax,
		}
	}

	return c
}

func cacheKey(q dns.Question) string {
	return fmt.Sprintf("%d:%d:%s", q.Qtype, q.Qclass, strings.ToLower(q.Name))
}

func (c *DNSCache) shardFor(key string) *cacheShard {
	// Inline FNV-1a 32-bit hash (allocation-free).
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}

	return &c.shards[h&(numCacheShards-1)]
}

// Get returns (reply, hit, isStale). When a fresh entry exists, hit is true.
// When an expired entry is within the stale window, isStale is true.
func (c *DNSCache) Get(req *dns.Msg) (resp *dns.Msg, hit, isStale bool) {
	if req == nil || len(req.Question) == 0 {
		return nil, false, false
	}

	key := cacheKey(req.Question[0])
	now := time.Now()
	sh := c.shardFor(key)

	sh.mu.RLock()

	entry, ok := sh.entries[key]
	if !ok {
		sh.mu.RUnlock()
		return nil, false, false
	}

	if now.Before(entry.expiresAt) {
		reply := entry.msg.Copy()
		reply.Id = req.Id
		elapsed := uint32(now.Sub(entry.cachedAt).Seconds())
		adjustTTL(reply, elapsed, entry.origTTL)
		sh.mu.RUnlock()

		return reply, true, false
	}

	if now.Before(entry.staleAt) {
		reply := entry.msg.Copy()
		reply.Id = req.Id
		adjustTTL(reply, 0, 10) // Short TTL for stale answers
		sh.mu.RUnlock()

		return reply, false, true
	}

	sh.mu.RUnlock()

	return nil, false, false
}

// Put stores a response in the cache with bounded min and max TTL.
func (c *DNSCache) Put(req, resp *dns.Msg, minTTL, maxTTL uint32, staleWindow time.Duration) {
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

	sh := c.shardFor(key)
	sh.mu.Lock()
	if len(sh.entries) >= sh.maxSize {
		// 1. Purge entries past their stale window.
		for k, v := range sh.entries {
			if now.After(v.staleAt) {
				delete(sh.entries, k)
			}
		}
		// 2. If still full, purge expired entries (even within stale window).
		if len(sh.entries) >= sh.maxSize {
			for k, v := range sh.entries {
				if now.After(v.expiresAt) {
					delete(sh.entries, k)
				}
			}
		}
		// 3. If still full, evict ~10% of the shard instead of wiping the whole cache.
		if len(sh.entries) >= sh.maxSize {
			toEvict := sh.maxSize / 10
			if toEvict < 1 {
				toEvict = 1
			}

			for k := range sh.entries {
				delete(sh.entries, k)

				toEvict--
				if toEvict <= 0 {
					break
				}
			}
		}
	}

	sh.entries[key] = entry
	sh.mu.Unlock()
}

// Flush clears all entries from the cache.
func (c *DNSCache) Flush() {
	for i := range c.shards {
		sh := &c.shards[i]
		sh.mu.Lock()
		sh.entries = make(map[string]*cacheEntry)
		sh.mu.Unlock()
	}
}

// Len returns the current number of cached entries across all shards.
func (c *DNSCache) Len() int {
	total := 0

	for i := range c.shards {
		sh := &c.shards[i]
		sh.mu.RLock()
		total += len(sh.entries)
		sh.mu.RUnlock()
	}

	return total
}

func adjustTTL(m *dns.Msg, elapsed, defaultTTL uint32) {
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

var (
	globalCache   = NewDNSCache(20000)
	exchangeGroup singleflight.Group

	udpClient = &dns.Client{Net: "udp", Timeout: 2 * time.Second}
	tcpClient = &dns.Client{Net: "tcp", Timeout: 2 * time.Second}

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
// RFC 8767 Serve-Stale cached answers if all upstreams fail. Concurrent misses
// for the same question and upstream set are coalesced via singleflight.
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

	doQuery := func() (*dns.Msg, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		defer cancel()

		var (
			resp *dns.Msg
			err  error
		)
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

	if len(req.Question) == 0 {
		return doQuery()
	}

	sfKey := cacheKey(req.Question[0]) + "|" + strings.Join(upstreams, ",")

	v, err, _ := exchangeGroup.Do(sfKey, func() (any, error) {
		return doQuery()
	})
	if err != nil {
		return nil, err
	}

	reply := v.(*dns.Msg).Copy()
	reply.Id = req.Id

	return reply, nil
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

	resp, _, err := udpClient.ExchangeContext(ctx, qReq, upstream)
	if err == nil && resp != nil && !resp.Truncated {
		return resp, nil
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	resp, _, err = tcpClient.ExchangeContext(ctx, qReq, upstream)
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

			var (
				out       []net.IP
				nextCNAME string
			)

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
