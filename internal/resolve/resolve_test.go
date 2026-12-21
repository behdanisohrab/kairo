package resolve

import (
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func startMockDNSServer(t *testing.T, delay time.Duration, answerIP string) (addr string, closeFn func()) {
	t.Helper()
	addr, _, closeFn = startCountingMockDNSServer(t, delay, answerIP)

	return addr, closeFn
}

func startCountingMockDNSServer(t *testing.T, delay time.Duration, answerIP string) (addr string, hits *atomic.Int64, closeFn func()) {
	t.Helper()

	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket failed: %v", err)
	}

	hits = &atomic.Int64{}
	server := &dns.Server{PacketConn: pc}
	server.Handler = dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		hits.Add(1)

		if delay > 0 {
			time.Sleep(delay)
		}

		m := new(dns.Msg)
		m.SetReply(r)

		if len(r.Question) > 0 && answerIP != "" {
			q := r.Question[0]
			if q.Qtype == dns.TypeA {
				m.Answer = append(m.Answer, &dns.A{
					Hdr: dns.RR_Header{
						Name:   q.Name,
						Rrtype: dns.TypeA,
						Class:  dns.ClassINET,
						Ttl:    60,
					},
					A: net.ParseIP(answerIP),
				})
			}
		}

		_ = w.WriteMsg(m)
	})

	go func() {
		_ = server.ActivateAndServe()
	}()

	return pc.LocalAddr().String(), hits, func() {
		_ = server.Shutdown()
	}
}

func TestExchangeRacing(t *testing.T) {
	FlushCache()

	// Slow upstream (250ms) with IP 93.184.216.34
	slowAddr, closeSlow := startMockDNSServer(t, 250*time.Millisecond, "93.184.216.34")
	defer closeSlow()

	// Fast upstream (0ms delay) with IP 93.184.216.35
	fastAddr, closeFast := startMockDNSServer(t, 0, "93.184.216.35")
	defer closeFast()

	req := new(dns.Msg)
	req.SetQuestion("example.com.", dns.TypeA)

	start := time.Now()
	resp, err := Exchange(req, []string{slowAddr, fastAddr})
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Exchange failed: %v", err)
	}

	if len(resp.Answer) == 0 {
		t.Fatalf("expected at least 1 answer record")
	}

	a, ok := resp.Answer[0].(*dns.A)
	if !ok || a.A.String() != "93.184.216.35" {
		t.Errorf("expected answer from fast upstream 93.184.216.35, got %v", resp.Answer[0])
	}

	if elapsed >= 200*time.Millisecond {
		t.Errorf("racing took too long (%v), fast upstream should have won immediately", elapsed)
	}
}

func TestExchangeSingleflight(t *testing.T) {
	FlushCache()

	addr, hits, closeSrv := startCountingMockDNSServer(t, 80*time.Millisecond, "93.184.216.34")
	defer closeSrv()

	const concurrency = 10

	var wg sync.WaitGroup
	wg.Add(concurrency)

	for i := 0; i < concurrency; i++ {
		go func(id uint16) {
			defer wg.Done()

			req := new(dns.Msg)
			req.SetQuestion("coalesce.example.com.", dns.TypeA)
			req.Id = id

			resp, err := Exchange(req, []string{addr})
			if err != nil {
				t.Errorf("Exchange(id=%d) failed: %v", id, err)
				return
			}

			if resp.Id != id {
				t.Errorf("response Id = %d, want %d", resp.Id, id)
			}
		}(uint16(1000 + i))
	}

	wg.Wait()

	if got := hits.Load(); got != 1 {
		t.Errorf("upstream hits = %d, want 1 (concurrent misses should coalesce)", got)
	}
}

func TestDNSCacheEvictionPreservesEntries(t *testing.T) {
	cache := NewDNSCache(64)

	for i := 0; i < 120; i++ {
		req := new(dns.Msg)
		req.SetQuestion(fmt.Sprintf("host-%d.example.com.", i), dns.TypeA)

		resp := new(dns.Msg)
		resp.SetReply(req)
		resp.Answer = append(resp.Answer, &dns.A{
			Hdr: dns.RR_Header{
				Name:   req.Question[0].Name,
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
				Ttl:    300,
			},
			A: net.ParseIP("93.184.216.34"),
		})
		cache.Put(req, resp, 60, 300, 60*time.Second)
	}

	if got := cache.Len(); got < 32 {
		t.Errorf("cache.Len() = %d, expected gradual eviction instead of wiping the cache", got)
	}
}

func TestServeStaleCache(t *testing.T) {
	cache := NewDNSCache(100)

	req := new(dns.Msg)
	req.SetQuestion("stale.example.com.", dns.TypeA)

	resp := new(dns.Msg)
	resp.SetReply(req)
	resp.Answer = append(resp.Answer, &dns.A{
		Hdr: dns.RR_Header{
			Name:   "stale.example.com.",
			Rrtype: dns.TypeA,
			Class:  dns.ClassINET,
			Ttl:    1, // 1 second TTL
		},
		A: net.ParseIP("93.184.216.34"),
	})

	// Put with minTTL=1, maxTTL=1, staleWindow=10s
	cache.Put(req, resp, 1, 1, 10*time.Second)

	// Immediate hit (fresh)
	r1, hit, isStale := cache.Get(req)
	if !hit || isStale || r1 == nil {
		t.Fatalf("expected fresh cache hit, got hit=%v isStale=%v", hit, isStale)
	}

	// Sleep 1.2s to expire the entry into stale window
	time.Sleep(1200 * time.Millisecond)

	// Now should be stale
	r2, hit, isStale := cache.Get(req)
	if hit || !isStale || r2 == nil {
		t.Fatalf("expected stale cache entry, got hit=%v isStale=%v", hit, isStale)
	}

	if len(r2.Answer) != 1 {
		t.Fatalf("expected 1 answer in stale reply")
	}
}

func TestRFC8482RefuseANY(t *testing.T) {
	req := new(dns.Msg)
	req.SetQuestion("example.com.", dns.TypeANY)

	resp, err := Exchange(req, []string{"127.0.0.1:53"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Rcode != dns.RcodeRefused {
		t.Errorf("expected RcodeRefused for ANY query, got %v", resp.Rcode)
	}
}
