package proxygw

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/core"
	xproxy "golang.org/x/net/proxy"
)

// ProbeResult captures upstream proxy health, detected exit IP, and geo metadata.
type ProbeResult struct {
	Reachable bool   `json:"reachable"`
	ExitIP    string `json:"exit_ip,omitempty"`
	Country   string `json:"country,omitempty"`
	Timezone  string `json:"timezone,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// TrafficStats reports per-profile bytes relayed through the local gateway.
type TrafficStats struct {
	ProfileID string `json:"profile_id"`
	Port      int    `json:"port"`
	BytesIn   int64  `json:"bytes_in"`
	BytesOut  int64  `json:"bytes_out"`
}

// Instance represents a per-profile local loopback HTTP proxy bound to a single upstream.
type Instance struct {
	ProfileID string
	Port      int
	listener  net.Listener
	upstream  *core.ProxyConfig
	dialer    func(ctx context.Context, network, addr string) (net.Conn, error)
	server    *http.Server
	bytesIn   atomic.Int64
	bytesOut  atomic.Int64
}

// Manager tracks active per-profile local proxy gateway instances.
type Manager struct {
	mu        sync.RWMutex
	instances map[string]*Instance
}

// NewManager creates a local proxy gateway manager.
func NewManager() *Manager {
	return &Manager{
		instances: make(map[string]*Instance),
	}
}

// ProbeUpstream verifies connectivity through the upstream proxy and resolves exit IP + country + timezone.
// Always fails closed: never dials target endpoints directly.
func ProbeUpstream(ctx context.Context, cfg *core.ProxyConfig) ProbeResult {
	if cfg == nil {
		return ProbeResult{Reachable: false, Error: "proxy config is nil"}
	}
	dialFn, err := buildUpstreamDialer(cfg)
	if err != nil {
		return ProbeResult{Reachable: false, Error: err.Error()}
	}

	start := time.Now()
	client := &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			DialContext:       dialFn,
			ForceAttemptHTTP2: false,
		},
	}

	// Primary geo-aware probe via ip-api (HTTP, lightweight, routed strictly over upstream proxy).
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ip-api.com/json/?fields=status,countryCode,timezone,query", nil)
	if err == nil {
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			var geoResp struct {
				Status      string `json:"status"`
				CountryCode string `json:"countryCode"`
				Timezone    string `json:"timezone"`
				Query       string `json:"query"`
			}
			if decErr := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&geoResp); decErr == nil && geoResp.Status == "success" {
				return ProbeResult{
					Reachable: true,
					ExitIP:    strings.TrimSpace(geoResp.Query),
					Country:   strings.ToUpper(strings.TrimSpace(geoResp.CountryCode)),
					Timezone:  strings.TrimSpace(geoResp.Timezone),
					LatencyMs: time.Since(start).Milliseconds(),
				}
			}
		}
	}

	// Fallback to ipify text endpoint if ip-api is unavailable.
	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org?format=text", nil)
	if err != nil {
		return ProbeResult{Reachable: false, Error: err.Error()}
	}
	resp2, err := client.Do(req2)
	if err != nil {
		return ProbeResult{Reachable: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	defer resp2.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp2.Body, 128))
	exitIP := strings.TrimSpace(string(body))
	if net.ParseIP(exitIP) == nil {
		exitIP = ""
	}
	return ProbeResult{
		Reachable: resp2.StatusCode >= 200 && resp2.StatusCode < 400,
		ExitIP:    exitIP,
		LatencyMs: time.Since(start).Milliseconds(),
	}
}

// StartForProfile starts an isolated local loopback HTTP proxy for a profile.
// Traffic is relayed strictly through the configured upstream; direct connections are forbidden.
func (m *Manager) StartForProfile(profileID string, upstream *core.ProxyConfig) (*Instance, error) {
	if upstream == nil {
		return nil, errors.New("upstream proxy required to start proxy gateway")
	}
	dialFn, err := buildUpstreamDialer(upstream)
	if err != nil {
		return nil, err
	}

	m.StopForProfile(profileID)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen local proxy: %w", err)
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)

	inst := &Instance{
		ProfileID: profileID,
		Port:      tcpAddr.Port,
		listener:  ln,
		upstream:  upstream,
		dialer:    dialFn,
	}

	inst.server = &http.Server{
		Handler: http.HandlerFunc(inst.handleHTTP),
	}

	m.mu.Lock()
	m.instances[profileID] = inst
	m.mu.Unlock()

	go func() {
		_ = inst.server.Serve(ln)
	}()

	return inst, nil
}

// StopForProfile shuts down the profile's local proxy gateway if running.
func (m *Manager) StopForProfile(profileID string) {
	m.mu.Lock()
	inst, ok := m.instances[profileID]
	if ok {
		delete(m.instances, profileID)
	}
	m.mu.Unlock()

	if ok && inst != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = inst.server.Shutdown(ctx)
		_ = inst.listener.Close()
	}
}

// StopAll shuts down every active local proxy gateway.
func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.instances))
	for id := range m.instances {
		ids = append(ids, id)
	}
	m.mu.RUnlock()

	for _, id := range ids {
		m.StopForProfile(id)
	}
}

// Stats returns live relayed byte counters for all active gateways.
func (m *Manager) Stats() []TrafficStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TrafficStats, 0, len(m.instances))
	for _, inst := range m.instances {
		out = append(out, TrafficStats{
			ProfileID: inst.ProfileID,
			Port:      inst.Port,
			BytesIn:   inst.bytesIn.Load(),
			BytesOut:  inst.bytesOut.Load(),
		})
	}
	return out
}

func (inst *Instance) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		inst.handleConnect(w, r)
		return
	}

	transport := &http.Transport{
		DialContext: inst.dialer,
	}
	outReq := r.Clone(r.Context())
	outReq.RequestURI = ""
	outReq.Header.Del("Proxy-Connection")
	outReq.Header.Del("Proxy-Authorization")

	resp, err := transport.RoundTrip(outReq)
	if err != nil {
		http.Error(w, "upstream proxy error (fail-closed)", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	n, _ := io.Copy(w, resp.Body)
	inst.bytesIn.Add(n)
}

func (inst *Instance) handleConnect(w http.ResponseWriter, r *http.Request) {
	upstreamConn, err := inst.dialer(r.Context(), "tcp", r.Host)
	if err != nil {
		http.Error(w, "upstream connect failed (fail-closed)", http.StatusBadGateway)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = upstreamConn.Close()
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		_ = upstreamConn.Close()
		return
	}

	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	go relayAndCount(upstreamConn, clientConn, &inst.bytesOut)
	go relayAndCount(clientConn, upstreamConn, &inst.bytesIn)
}

func relayAndCount(dst net.Conn, src net.Conn, counter *atomic.Int64) {
	defer func() {
		_ = dst.Close()
		_ = src.Close()
	}()
	n, _ := io.Copy(dst, src)
	if counter != nil && n > 0 {
		counter.Add(n)
	}
}

func buildUpstreamDialer(cfg *core.ProxyConfig) (func(ctx context.Context, network, addr string) (net.Conn, error), error) {
	upstreamAddr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	switch strings.ToLower(cfg.Scheme) {
	case "socks5", "socks5h":
		var auth *xproxy.Auth
		if cfg.Username != "" || cfg.Password != "" {
			auth = &xproxy.Auth{
				User:     cfg.Username,
				Password: cfg.Password,
			}
		}
		socksDialer, err := xproxy.SOCKS5("tcp", upstreamAddr, auth, &net.Dialer{Timeout: 10 * time.Second})
		if err != nil {
			return nil, fmt.Errorf("create socks5 dialer: %w", err)
		}
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			type ctxDialer interface {
				DialContext(ctx context.Context, network, addr string) (net.Conn, error)
			}
			if cd, ok := socksDialer.(ctxDialer); ok {
				return cd.DialContext(ctx, network, addr)
			}
			return socksDialer.Dial(network, addr)
		}, nil

	case "http", "https":
		proxyURL := &url.URL{
			Scheme: strings.ToLower(cfg.Scheme),
			Host:   upstreamAddr,
		}
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 10 * time.Second}
			conn, err := d.DialContext(ctx, "tcp", proxyURL.Host)
			if err != nil {
				return nil, err
			}
			req := &http.Request{
				Method: http.MethodConnect,
				URL:    &url.URL{Opaque: addr},
				Host:   addr,
				Header: make(http.Header),
			}
			if cfg.Username != "" || cfg.Password != "" {
				cred := base64.StdEncoding.EncodeToString([]byte(cfg.Username + ":" + cfg.Password))
				req.Header.Set("Proxy-Authorization", "Basic "+cred)
			}
			if err := req.Write(conn); err != nil {
				_ = conn.Close()
				return nil, err
			}
			br := bufio.NewReader(conn)
			resp, err := http.ReadResponse(br, req)
			if err != nil {
				_ = conn.Close()
				return nil, err
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				_ = conn.Close()
				return nil, fmt.Errorf("http upstream CONNECT rejected: %s", resp.Status)
			}
			return conn, nil
		}, nil

	default:
		return nil, fmt.Errorf("unsupported proxy scheme: %s", cfg.Scheme)
	}
}
