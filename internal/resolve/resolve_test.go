package resolve

import (
	"net"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func startMockDNSServer(t *testing.T, delay time.Duration, answerIP string) (addr string, closeFn func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket failed: %v", err)
	}

	server := &dns.Server{PacketConn: pc}
	server.Handler = dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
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

	return pc.LocalAddr().String(), func() {
		_ = server.Shutdown()
	}
}

func TestExchangeRacing(t *testing.T) {
	FlushCache()

	// Slow upstream (300ms) with IP 10.0.0.1 (conceptually slow)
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
