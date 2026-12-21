package sni

import (
	"context"
	"crypto/tls"
	"io"
	"kairo/internal/config"
	"kairo/internal/state"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestTunnelToReleaseAssets(t *testing.T) {
	// Create a state with default upstreams
	cfg := config.DefaultConfig()
	cfg.VPSIP = "127.0.0.1"

	st, err := state.NewState(cfg)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	st.AddAllowed(net.ParseIP("127.0.0.1"))

	// Start a local listener pretending to be Kairo on a random port
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}

			go handleConn(cfg, st, nil, conn, nil, nil, nil)
		}
	}()

	proxyAddr := ln.Addr().String()
	t.Logf("Kairo test listener on %s", proxyAddr)

	// Now connect as a client to proxyAddr with SNI release-assets.githubusercontent.com
	targetURL := "https://release-assets.githubusercontent.com/github-production-release-asset/135516270/51c4698f-81cc-48e3-abe0-c52943d2b624?sp=r&sv=2018-11-09&sr=b&spr=https&se=2026-09-28T10%3A39%3A31Z&rscd=attachment%3B+filename%3Dsha256sum-amd64.txt&rsct=application%2Foctet-stream&skoid=96c2d410-5711-43a1-aedd-ab1947aa7ab0&sktid=398a6654-997b-47e9-b12b-9515b896b4de&skt=2026-09-28T09%3A39%3A17Z&ske=2026-09-28T10%3A39%3A31Z&sks=b&skv=2018-11-09&sig=SGqjONQ6Q644tL2LRhMZSK6g3SkBaM7bhrk09Dx0%2FkE%3D&jwt=eyJ0eXAiOiJKV1QiLCJhbGciOiJIUzI1NiJ9.eyJpc3MiOiJnaXRodWIuY29tIiwiYXVkIjoicmVsZWFzZS1hc3NldHMuZ2l0aHVidXNlcmNvbnRlbnQuY29tIiwia2V5Ijoia2V5MSIsImV4cCI6MTc5MDU4ODg0MiwibmJmIjoxNzkwNTg4NTQyLCJwYXRoIjoicmVsZWFzZWFzc2V0cHJvZHVjdGlvbi5ibG9iLmNvcmUud2luZG93cy5uZXQifQ.2MQ58PS_a1iA-4xQpcr27kcriz8fTbQZVGmFurjeBDM&response-content-disposition=attachment%3B%20filename%3Dsha256sum-amd64.txt&response-content-type=application%2Foctet-stream"

	u, err := url.Parse(targetURL)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}

	transport := &http.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := net.Dialer{Timeout: 5 * time.Second}

			rawConn, err := d.DialContext(ctx, "tcp", proxyAddr)
			if err != nil {
				return nil, err
			}

			tlsConn := tls.Client(rawConn, &tls.Config{
				ServerName: u.Host,
			})
			if err := tlsConn.Handshake(); err != nil {
				rawConn.Close()
				return nil, err
			}

			return tlsConn, nil
		},
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
	}

	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}

	req.Header.Set("User-Agent", "Wget/1.21.2")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do failed: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}

	t.Logf("Response status: %d, body length: %d", resp.StatusCode, len(body))
	t.Logf("Body: %s", string(body))
}
