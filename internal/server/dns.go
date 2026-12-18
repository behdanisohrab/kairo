package server

import (
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/miekg/dns"

	"kairo/internal/config"
	"kairo/internal/netutil"
	"kairo/internal/resolve"
)

// dnsServer adapts miekg/dns.Server to carry the owning Server.
type dnsServer struct {
	Server *Server
	Net    string
}

func (d *dnsServer) ServeDNS(w dns.ResponseWriter, req *dns.Msg) {
	d.Server.serveDNS(w, req)
}

func (d *dnsServer) ListenAndServe(addr string) error {
	srv := &dns.Server{Addr: addr, Net: d.Net, Handler: d}
	return srv.ListenAndServe()
}

func (s *Server) serveDNS(w dns.ResponseWriter, req *dns.Msg) {
	if !s.dnsLimiter.Allow() {
		s.Metrics.DNSRateLimited.Inc()
		m := new(dns.Msg)
		m.SetRcode(req, dns.RcodeRefused)
		_ = w.WriteMsg(m)
		return
	}
	resp := s.processQuery(req, netutil.RemoteIPAddr(w.RemoteAddr()))
	_ = w.WriteMsg(resp)
}

// processQuery is the whole point of this binary. Restricted domain plus an
// allowlisted client: answer with our own IP and silence IPv6 so the traffic
// is forced over the SNI router — unless the name is marked direct, in which
// case upstream records pass through untouched because its tunnel leg is
// defeated by external filtering. Everyone else gets the upstream answer, so
// an unallowlisted client still resolves normally and simply is not routed.
func isAllowedForIP(s *Server, ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	if s.cfg.VPSIP != "" && ip.String() == s.cfg.VPSIP {
		return true
	}
	if s.cfg.VPSIPv6 != "" && ip.String() == s.cfg.VPSIPv6 {
		return true
	}
	if s.st.IsAllowedIP(ip) {
		return true
	}
	if s.db != nil {
		if ok, _ := s.db.IsIPAllowlistedAny(ip.String()); ok {
			return true
		}
	}
	return false
}

func makeReplyWithEdns(req *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(req)
	if opt := req.IsEdns0(); opt != nil {
		m.SetEdns0(opt.UDPSize(), false)
	} else {
		m.SetEdns0(1232, false)
	}
	return m
}

func (s *Server) processQuery(req *dns.Msg, clientIP net.IP) *dns.Msg {
	if req == nil || len(req.Question) == 0 {
		s.recordDNS("", "error")
		m := new(dns.Msg)
		m.SetRcode(req, dns.RcodeServerFailure)
		return m
	}

	q := req.Question[0]
	name := config.NormalizeDomain(q.Name)
	qtype := dns.TypeToString[q.Qtype]
	if qtype == "" {
		qtype = "TYPE" + strconv.Itoa(int(q.Qtype))
	}

	restricted := s.st.IsRestricted(name)
	// Direct-mode names stay restricted but are answered with real upstream
	// records: their tunnel leg is defeated by external filtering, and the
	// origin is reachable directly.
	direct := restricted && s.st.IsDirect(name)

	if restricted && !direct && isAllowedForIP(s, clientIP) {
		switch q.Qtype {
		case dns.TypeA:
			s.recordDNS(qtype, "split")
			m := makeReplyWithEdns(req)
			if ip := net.ParseIP(s.cfg.VPSIP); ip != nil {
				m.Answer = append(m.Answer, &dns.A{
					Hdr: dns.RR_Header{
						Name:   q.Name,
						Rrtype: dns.TypeA,
						Class:  dns.ClassINET,
						Ttl:    s.cfg.TTL,
					},
					A: ip,
				})
			}
			return m
		case dns.TypeAAAA:
			s.recordDNS(qtype, "split")
			m := makeReplyWithEdns(req)
			if s.cfg.VPSIPv6 != "" {
				if ip6 := net.ParseIP(s.cfg.VPSIPv6); ip6 != nil && ip6.To4() == nil {
					m.Answer = append(m.Answer, &dns.AAAA{
						Hdr: dns.RR_Header{
							Name:   q.Name,
							Rrtype: dns.TypeAAAA,
							Class:  dns.ClassINET,
							Ttl:    s.cfg.TTL,
						},
						AAAA: ip6,
					})
					return m
				}
			}
			m.Ns = append(m.Ns, noDataSOA(q.Name))
			return m
		case dns.TypeHTTPS:
			// Silence HTTPS records (RFC 9460) so clients do not bypass split DNS via ipv4hint/ipv6hint
			s.recordDNS(qtype, "split")
			m := makeReplyWithEdns(req)
			m.Ns = append(m.Ns, noDataSOA(q.Name))
			return m
		}
	}

	// Custom DNS forwarding rule (e.g. *.local.negin or local.negin)
	if customUpstreams, isCustom := s.matchDNSForward(name); isCustom && len(customUpstreams) > 0 {
		resp, err := resolve.Exchange(req, customUpstreams)
		if err != nil {
			slog.Debug("custom dns forward failed", "domain", name, "error", err)
			s.recordDNS(qtype, "error")
			m := new(dns.Msg)
			m.SetRcode(req, dns.RcodeServerFailure)
			return m
		}
		s.recordDNS(qtype, "forward")
		return resp
	}

	resp, err := resolve.Exchange(req, s.cfg.Upstream)
	if err != nil {
		slog.Debug("dns exchange failed", "domain", name, "error", err)
		s.recordDNS(qtype, "error")
		m := new(dns.Msg)
		m.SetRcode(req, dns.RcodeServerFailure)
		return m
	}
	outcome := "proxy"
	if direct {
		outcome = "direct"
	}
	s.recordDNS(qtype, outcome)
	return resp
}

// recordDNS counts one answered query by record type and routing outcome.
func (s *Server) recordDNS(qtype, outcome string) {
	if s.Metrics != nil {
		s.Metrics.DNSQueries.WithLabelValues(qtype, outcome).Inc()
	}
}

// noDataSOA is the standard "nothing here, don't ask again" marker.
func noDataSOA(owner string) *dns.SOA {
	return &dns.SOA{
		Hdr: dns.RR_Header{
			Name:   owner,
			Rrtype: dns.TypeSOA,
			Class:  dns.ClassINET,
			Ttl:    60,
		},
		Ns:      "ns1.invalid.",
		Mbox:    "hostmaster.invalid.",
		Serial:  1,
		Refresh: 7200,
		Retry:   900,
		Expire:  86400,
		Minttl:  60,
	}
}

// handleDoTConn serves one DoT connection. Queries are framed with a
// two-octet length prefix, per RFC 7858. Keeps the connection open to serve
// multiple queries until EOF or idle timeout.
func (s *Server) handleDoTConn(conn net.Conn) {
	defer conn.Close()

	remoteIP := netutil.RemoteIPAddr(conn.RemoteAddr())
	lenBuf := make([]byte, 2)

	for {
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		if _, err := io.ReadFull(conn, lenBuf); err != nil {
			return
		}
		length := binary.BigEndian.Uint16(lenBuf)
		if length == 0 {
			return
		}
		raw := make([]byte, length)
		if _, err := io.ReadFull(conn, raw); err != nil {
			return
		}

		if !s.dnsLimiter.Allow() {
			if s.Metrics != nil {
				s.Metrics.DNSRateLimited.Inc()
			}
			return
		}

		var req dns.Msg
		if err := req.Unpack(raw); err != nil {
			return
		}

		resp := s.processQuery(&req, remoteIP)
		out, err := resp.Pack()
		if err != nil {
			return
		}

		binary.BigEndian.PutUint16(lenBuf, uint16(len(out)))
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Write(lenBuf); err != nil {
			return
		}
		if _, err := conn.Write(out); err != nil {
			return
		}
	}
}
