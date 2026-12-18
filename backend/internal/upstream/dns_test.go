package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fakeDoHServer(t *testing.T, answers map[string][]string, calls *atomic.Int64) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls != nil {
			calls.Add(1)
		}
		if r.Header.Get("Accept") != "application/dns-json" {
			t.Errorf("unexpected Accept header: %q", r.Header.Get("Accept"))
		}
		qtype := r.URL.Query().Get("type")
		ips := answers[qtype]
		type answerItem struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		}
		ans := make([]answerItem, 0, len(ips))
		recordType := 1
		if qtype == "AAAA" {
			recordType = 28
		}
		for _, ip := range ips {
			ans = append(ans, answerItem{Type: recordType, Data: ip})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Status": 0,
			"Answer": ans,
		})
	}))
}

func TestRankDNSCandidatesFiltersPoisonAndKeepsConsensus(t *testing.T) {
	answers := []providerAnswer{
		{Provider: "alidns", IPs: []string{"108.160.169.185", "2a03:2880:f10c:83:face:b00c:0:25de"}},
		{Provider: "dnspod", IPs: []string{"104.21.33.250", "172.67.152.14"}},
		{Provider: "cloudflare", IPs: []string{"104.21.33.250", "172.67.152.14"}},
		{Provider: "system", IPs: []string{"198.18.0.170", "127.0.0.1"}},
	}
	candidates := rankDNSCandidates(answers, []preferredIP{
		{IP: "104.16.1.1", Source: "preferred-cf"},
		{IP: "104.16.1.1", Source: "preferred-cf"},
	}, "ipv4", false)

	got := make(map[string]*candidateState, len(candidates))
	for _, c := range candidates {
		got[c.IP] = c
	}
	if _, exists := got["198.18.0.170"]; exists {
		t.Fatal("fake-IP benchmark address must be rejected")
	}
	if _, exists := got["127.0.0.1"]; exists {
		t.Fatal("loopback address must be rejected")
	}
	if _, exists := got["2a03:2880:f10c:83:face:b00c:0:25de"]; exists {
		t.Fatal("IPv6 answer must be rejected in ipv4 mode")
	}
	for _, ip := range []string{"104.21.33.250", "172.67.152.14"} {
		c := got[ip]
		if c == nil {
			t.Fatalf("missing clean candidate %s", ip)
		}
		if c.Votes != 2 {
			t.Fatalf("candidate %s votes = %d, want 2", ip, c.Votes)
		}
	}
	if got["108.160.169.185"] == nil || got["108.160.169.185"].Votes != 1 {
		t.Fatal("single-source suspicious answer should be kept only as low-priority candidate for TLS verification")
	}
	if len(candidates) == 0 || candidates[0].Votes != 2 {
		t.Fatalf("consensus candidates must sort first: %+v", candidates)
	}
	if got["104.16.1.1"] == nil || got["104.16.1.1"].Source != "preferred-cf" {
		t.Fatal("preferred IP must be added")
	}
}

func TestDNSManagerResolveUsesConsensusAndRejectsPoisonedCert(t *testing.T) {
	var calls atomic.Int64
	poison := fakeDoHServer(t, map[string][]string{"A": {"108.160.169.185"}}, &calls)
	cleanA := fakeDoHServer(t, map[string][]string{"A": {"104.21.33.250"}}, &calls)
	cleanB := fakeDoHServer(t, map[string][]string{"A": {"104.21.33.250", "172.67.152.14"}}, &calls)
	defer poison.Close()
	defer cleanA.Close()
	defer cleanB.Close()

	m := newDNSManager(DNSOptions{
		Providers:        []string{poison.URL, cleanA.URL, cleanB.URL},
		Refresh:          time.Minute,
		HealthInterval:   time.Minute,
		Timeout:          500 * time.Millisecond,
		Family:           "ipv4",
		PreferredIPs:     []string{"104.16.1.1"},
		ProviderCooldown: time.Minute,
	}, []string{"proxy.test"})
	if m == nil {
		t.Fatal("dns manager should be enabled")
	}
	for i, p := range m.providers {
		p.name = []string{"alidns", "dnspod", "cloudflare"}[i]
	}
	m.probe = func(ctx context.Context, scheme, host, port, ip string) (time.Duration, error) {
		switch ip {
		case "104.21.33.250":
			return 12 * time.Millisecond, nil
		case "172.67.152.14":
			return 25 * time.Millisecond, nil
		case "104.16.1.1":
			return 40 * time.Millisecond, nil
		case "108.160.169.185":
			return 0, errors.New("x509: certificate is not valid for chalaoshi.test")
		default:
			return 0, errors.New("unreachable")
		}
	}
	m.RegisterHost("chalaoshi.test", "https", "443")
	ips, err := m.Resolve(context.Background(), "chalaoshi.test", "https", "443", false)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if len(ips) < 2 || ips[0] != "104.21.33.250" {
		t.Fatalf("unexpected selected IP order: %v", ips)
	}
	if calls.Load() < 3 {
		t.Fatalf("expected all DoH providers queried, got %d calls", calls.Load())
	}
	status := m.Status()
	hosts, _ := status["hosts"].(map[string]any)
	hostStatus, _ := hosts["chalaoshi.test"].(map[string]any)
	if hostStatus == nil {
		t.Fatalf("missing host status: %#v", status)
	}
	candidates, _ := hostStatus["candidates"].([]IPStatus)
	foundPoison := false
	for _, c := range candidates {
		if c.IP == "108.160.169.185" {
			foundPoison = true
			if c.Healthy {
				t.Fatal("poisoned IP must fail TLS verification")
			}
		}
	}
	if !foundPoison {
		t.Fatal("poisoned candidate should still be visible in status as rejected")
	}
	m.Close()
}

func TestClientDialIPOverride(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "upstream.test") {
			t.Errorf("Host = %q, want upstream.test", r.Host)
		}
		_, _ = w.Write([]byte("<html>ok</html>"))
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	base := "http://upstream.test:" + strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)

	c := NewClient(Options{
		WebBases: []string{base},
		Timeout:  2 * time.Second,
		DNS:      DNSOptions{Disabled: true},
	})
	defer c.Close()
	body, att, retry, stop := c.tryBaseOnce(context.Background(), base, "upstream.test", "/search?q=a", "127.0.0.1")
	if att != nil || retry || stop || !strings.Contains(body, "ok") {
		t.Fatalf("override dial failed: body=%q att=%+v retry=%v stop=%v", body, att, retry, stop)
	}
}

func TestClientKeepsSeparateConnectionPoolPerCandidateIP(t *testing.T) {
	c := NewClient(Options{
		WebBases: []string{"https://upstream.test"},
		Timeout:  2 * time.Second,
		DNS:      DNSOptions{Disabled: true},
	})
	defer c.Close()

	first := c.clientForIP("104.16.1.1")
	second := c.clientForIP("104.16.80.1")
	again := c.clientForIP("104.16.1.1")
	if first == second {
		t.Fatal("different candidate IPs must not share an http.Client")
	}
	if first != again {
		t.Fatal("pinned client for the same IP must be reused")
	}
	if c.clientForIP("") != c.httpClient {
		t.Fatal("unpinned requests must use the default client")
	}
}

func TestSingleVoteAnswersRankBehindConsensusAndPreferred(t *testing.T) {
	candidates := []*candidateState{
		{IP: "173.252.248.244", Source: "doh", Votes: 1, Healthy: true, Latency: 5 * time.Millisecond},
		{IP: "104.16.1.1", Source: "preferred-cf", Healthy: true, Latency: 50 * time.Millisecond},
		{IP: "104.21.33.250", Source: "doh", Votes: 2, Healthy: true, Latency: 80 * time.Millisecond},
		{IP: "172.67.152.14", Source: "doh", Votes: 3, Healthy: true, Latency: 120 * time.Millisecond},
	}
	sortCandidates(candidates)

	got := make([]string, 0, len(candidates))
	for _, c := range candidates {
		got = append(got, c.IP)
	}
	// Consensus answers win, ordered by latency inside that tier; a single-vote
	// answer is last even though it is the fastest.
	want := []string{"104.21.33.250", "172.67.152.14", "104.16.1.1", "173.252.248.244"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("candidate order = %v, want %v", got, want)
	}
}

func TestUnhealthyCandidatesAlwaysSortLast(t *testing.T) {
	candidates := []*candidateState{
		{IP: "104.21.33.250", Source: "doh", Votes: 3, Healthy: false, LastError: "tls handshake failure"},
		{IP: "173.252.248.244", Source: "doh", Votes: 1, Healthy: true, Latency: 5 * time.Millisecond},
	}
	sortCandidates(candidates)
	if candidates[0].IP != "173.252.248.244" {
		t.Fatalf("healthy candidate must win over a failed consensus IP: %v", candidates[0].IP)
	}
	if got := healthyCandidateIPs(candidates); len(got) != 1 || got[0] != "173.252.248.244" {
		t.Fatalf("healthy set = %v", got)
	}
}

func TestDNSManagerCoolsDownFailedCandidate(t *testing.T) {
	m := newDNSManager(DNSOptions{
		Providers:      []string{"https://dns.alidns.com/resolve"},
		Refresh:        time.Minute,
		HealthInterval: time.Minute,
		Timeout:        300 * time.Millisecond,
		Family:         "ipv4",
	}, nil)
	if m == nil {
		t.Fatal("dns manager should be enabled")
	}
	defer m.Close()

	m.RegisterHost("chalaoshi.test", "https", "443")
	m.mu.Lock()
	hs := m.hosts["chalaoshi.test"]
	m.mu.Unlock()

	hs.mu.Lock()
	hs.candidates = []*candidateState{
		{IP: "104.21.33.250", Healthy: true, Latency: 20 * time.Millisecond},
		{IP: "172.67.152.14", Healthy: true, Latency: 30 * time.Millisecond},
	}
	hs.lastRefresh = time.Now()
	hs.nextRefresh = time.Now().Add(time.Hour)
	hs.nextHealth = time.Now().Add(time.Hour)
	hs.selected = "104.21.33.250"
	hs.mu.Unlock()

	m.ReportFailure("chalaoshi.test", "104.21.33.250")

	healthy, _ := m.snapshot(hs)
	if len(healthy) != 1 || healthy[0] != "172.67.152.14" {
		t.Fatalf("failed IP should drop out of the healthy set: %v", healthy)
	}

	hs.mu.Lock()
	var coolingIP *candidateState
	for _, c := range hs.candidates {
		if c.IP == "104.21.33.250" {
			coolingIP = c
		}
	}
	hs.mu.Unlock()
	if coolingIP == nil || !coolingIP.FailedUntil.After(time.Now()) {
		t.Fatal("failed candidate must enter a cooldown window")
	}

	// A cooldown must not be probed again by the periodic recheck.
	probed := 0
	m.probe = func(ctx context.Context, scheme, host, port, ip string) (time.Duration, error) {
		probed++
		return 10 * time.Millisecond, nil
	}
	m.recheck(context.Background(), hs)
	if probed != 1 {
		t.Fatalf("recheck probed %d candidates, want only the non-cooling one", probed)
	}
}

func TestWorkerTokenOnlySentToWorkerBases(t *testing.T) {
	var workerToken, directToken string
	workerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workerToken = r.Header.Get("X-Upstream-Token")
		_, _ = w.Write([]byte("<html>worker</html>"))
	}))
	defer workerSrv.Close()
	directSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directToken = r.Header.Get("X-Upstream-Token")
		_, _ = w.Write([]byte("<html>direct</html>"))
	}))
	defer directSrv.Close()

	c := NewClient(Options{
		WebBases:    []string{directSrv.URL},
		WorkerBases: []string{workerSrv.URL},
		WorkerToken: "secret-token",
		Timeout:     2 * time.Second,
		DNS:         DNSOptions{Disabled: true},
	})
	defer c.Close()

	if body, _, _, _ := c.tryBaseOnce(context.Background(), workerSrv.URL, "127.0.0.1", "/", ""); !strings.Contains(body, "worker") {
		t.Fatalf("worker request failed: %q", body)
	}
	if body, _, _, _ := c.tryBaseOnce(context.Background(), directSrv.URL, "127.0.0.1", "/", ""); !strings.Contains(body, "direct") {
		t.Fatalf("direct request failed: %q", body)
	}
	if workerToken != "secret-token" {
		t.Fatalf("worker token = %q", workerToken)
	}
	if directToken != "" {
		t.Fatalf("token leaked to direct upstream: %q", directToken)
	}
}
