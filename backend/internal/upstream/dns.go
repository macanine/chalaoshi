package upstream

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type DNSOptions struct {
	Providers        []string
	Refresh          time.Duration
	HealthInterval   time.Duration
	Timeout          time.Duration
	Family           string
	PreferredIPs     []string
	ProviderCooldown time.Duration
	Disabled         bool
}

type IPStatus struct {
	IP        string   `json:"ip"`
	Votes     int      `json:"votes,omitempty"`
	Providers []string `json:"providers,omitempty"`
	Source    string   `json:"source"`
	LatencyMs int64    `json:"latencyMs,omitempty"`
	Healthy   bool     `json:"healthy"`
	LastError string   `json:"lastError,omitempty"`
	Cooldown  string   `json:"cooldownUntil,omitempty"`
}

type candidateState struct {
	IP        string
	Votes     int
	Providers []string
	Source    string
	Latency   time.Duration
	Healthy   bool
	LastError string
	// FailedUntil keeps a recently broken IP out of the probe loop so a dead
	// candidate is not re-dialed on every request.
	FailedUntil time.Time
}

func (c *candidateState) clone() *candidateState {
	if c == nil {
		return nil
	}
	out := *c
	out.Providers = append([]string(nil), c.Providers...)
	return &out
}

type hostDNSState struct {
	mu          sync.Mutex
	refreshMu   sync.Mutex
	host        string
	scheme      string
	port        string
	isCF        bool
	cfLocked    bool
	candidates  []*candidateState
	selected    string
	lastRefresh time.Time
	nextRefresh time.Time
	nextHealth  time.Time
	lastError   string
	scheduled   bool
}

type dohProvider struct {
	name         string
	rawURL       string
	parsedURL    *url.URL
	bootstrapIPs []string
	client       *http.Client
	cooldown     time.Duration

	mu        sync.Mutex
	coolUntil time.Time
	lastOK    bool
	lastMs    int64
	lastError string
	checkedAt time.Time
}

type providerAnswer struct {
	Provider string
	IPs      []string
}

type preferredIP struct {
	IP     string
	Source string
}

type dnsManager struct {
	opts            DNSOptions
	providers       []*dohProvider
	cfPreferred     []string
	preferredByHost map[string][]string
	cfHosts         map[string]bool

	mu     sync.Mutex
	hosts  map[string]*hostDNSState
	cancel context.CancelFunc
	wg     sync.WaitGroup

	probe        func(ctx context.Context, scheme, host, port, ip string) (time.Duration, error)
	systemLookup func(ctx context.Context, host string) ([]net.IP, error)
}

var knownDoHBootstrap = map[string][]string{
	"dns.alidns.com":      {"223.5.5.5", "223.6.6.6"},
	"doh.pub":             {"1.12.12.12", "120.53.53.53"},
	"cloudflare-dns.com":  {"1.1.1.1", "1.0.0.1"},
	"dns.google":          {"8.8.8.8", "8.8.4.4"},
	"dns.cloudflare.com":  {"1.1.1.1", "1.0.0.1"},
	"doh.dns.sb":          {"185.222.222.222", "45.11.45.11"},
	"dns.quad9.net":       {"9.9.9.9", "149.112.112.112"},
	"dns.adguard-dns.com": {"94.140.14.14", "94.140.15.15"},
}

var cloudflarePrefixes = mustPrefixes(
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"162.158.0.0/15",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"131.0.72.0/22",
	"2606:4700::/32",
	"2400:cb00::/32",
	"2803:f800::/32",
)

var nonPublicPrefixes = mustPrefixes(
	"0.0.0.0/8",
	"100.64.0.0/10",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"240.0.0.0/4",
	"2001:db8::/32",
)

func mustPrefixes(raw ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, item := range raw {
		p, err := netip.ParsePrefix(item)
		if err == nil {
			out = append(out, p)
		}
	}
	return out
}

func isCloudflareIP(raw string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range cloudflarePrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func normalizeFamily(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ipv6", "v6", "6":
		return "ipv6"
	case "auto", "dual", "all":
		return "auto"
	case "off", "disabled", "system", "none":
		return "system"
	default:
		return "ipv4"
	}
}

func isValidCandidateIP(raw, family string, allowPrivate bool) (string, bool) {
	raw = strings.TrimSpace(raw)
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return "", false
	}
	addr = addr.Unmap()
	switch family {
	case "ipv4":
		if !addr.Is4() {
			return "", false
		}
	case "ipv6":
		if !addr.Is6() {
			return "", false
		}
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return "", false
	}
	if !allowPrivate {
		for _, p := range nonPublicPrefixes {
			if p.Contains(addr) {
				return "", false
			}
		}
	}
	return addr.String(), true
}

func newDNSManager(opts DNSOptions, workerHosts []string) *dnsManager {
	if opts.Disabled {
		return nil
	}
	family := normalizeFamily(opts.Family)
	if family == "system" {
		return nil
	}
	opts.Family = family
	if opts.Refresh <= 0 {
		opts.Refresh = 5 * time.Minute
	}
	if opts.HealthInterval <= 0 {
		opts.HealthInterval = 2 * time.Minute
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 1800 * time.Millisecond
	}
	if opts.ProviderCooldown <= 0 {
		opts.ProviderCooldown = 2 * time.Minute
	}

	m := &dnsManager{
		opts:            opts,
		preferredByHost: make(map[string][]string),
		cfHosts:         make(map[string]bool),
		hosts:           make(map[string]*hostDNSState),
		probe:           defaultProbeIP,
		systemLookup: func(ctx context.Context, host string) ([]net.IP, error) {
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			out := make([]net.IP, 0, len(addrs))
			for _, addr := range addrs {
				out = append(out, addr.IP)
			}
			return out, nil
		},
	}

	seenProviders := make(map[string]bool)
	for _, raw := range opts.Providers {
		raw = strings.TrimSpace(raw)
		if raw == "" || seenProviders[raw] {
			continue
		}
		p := newDoHProvider(raw, opts.Timeout, opts.ProviderCooldown)
		if p == nil {
			continue
		}
		seenProviders[raw] = true
		m.providers = append(m.providers, p)
	}

	off := false
	for _, raw := range opts.PreferredIPs {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		switch strings.ToLower(item) {
		case "off", "none", "disabled":
			off = true
			m.cfPreferred = nil
			m.preferredByHost = make(map[string][]string)
			continue
		}
		if off {
			continue
		}
		if strings.Contains(item, "=") {
			parts := strings.SplitN(item, "=", 2)
			host := strings.ToLower(strings.TrimSpace(parts[0]))
			if host == "" {
				continue
			}
			for _, ip := range strings.Split(parts[1], "|") {
				ip = strings.TrimSpace(ip)
				if ip != "" {
					m.preferredByHost[host] = appendUniqueString(m.preferredByHost[host], ip)
				}
			}
			continue
		}
		if _, ok := isValidCandidateIP(item, "auto", true); ok {
			m.cfPreferred = appendUniqueString(m.cfPreferred, strings.TrimSpace(item))
		}
	}

	for _, raw := range workerHosts {
		host := strings.ToLower(strings.TrimSpace(raw))
		if host != "" {
			m.cfHosts[host] = true
		}
	}

	return m
}

func appendUniqueString(list []string, item string) []string {
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}

func newDoHProvider(raw string, timeout, cooldown time.Duration) *dohProvider {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	name := host
	switch {
	case strings.Contains(host, "alidns"):
		name = "alidns"
	case strings.Contains(host, "doh.pub"), strings.Contains(host, "dnspod"):
		name = "dnspod"
	case strings.Contains(host, "cloudflare"):
		name = "cloudflare"
	case strings.Contains(host, "google"):
		name = "google"
	}

	bootstrap := append([]string(nil), knownDoHBootstrap[host]...)
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	dialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if len(bootstrap) == 0 || u.Scheme != "https" {
			return dialer.DialContext(ctx, network, addr)
		}
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range bootstrap {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("no DoH bootstrap IP for %s", host)
		}
		return nil, lastErr
	}
	transport := &http.Transport{
		DialContext:           dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	return &dohProvider{
		name:         name,
		rawURL:       raw,
		parsedURL:    u,
		bootstrapIPs: bootstrap,
		client:       &http.Client{Timeout: timeout, Transport: transport},
		cooldown:     cooldown,
	}
}

func (m *dnsManager) RegisterHost(host, scheme, port string) {
	if m == nil {
		return
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return
	}
	if scheme == "" {
		scheme = "https"
	}
	if port == "" {
		port = "443"
	}
	m.mu.Lock()
	hs, ok := m.hosts[host]
	if !ok {
		hs = &hostDNSState{
			host:     host,
			scheme:   scheme,
			port:     port,
			cfLocked: m.cfHosts[host],
		}
		m.hosts[host] = hs
	} else {
		hs.mu.Lock()
		hs.scheme = scheme
		hs.port = port
		hs.mu.Unlock()
	}
	m.mu.Unlock()
}

func (m *dnsManager) Start() {
	if m == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.warmAll(ctx)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.warmDue(ctx)
			}
		}
	}()
}

func (m *dnsManager) Close() {
	if m == nil {
		return
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.wg.Wait()
	for _, p := range m.providers {
		if tr, ok := p.client.Transport.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
}

func (m *dnsManager) allHosts() []*hostDNSState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*hostDNSState, 0, len(m.hosts))
	for _, hs := range m.hosts {
		out = append(out, hs)
	}
	return out
}

func (m *dnsManager) warmAll(ctx context.Context) {
	for _, hs := range m.allHosts() {
		m.scheduleRefresh(ctx, hs, true)
	}
}

func (m *dnsManager) warmDue(ctx context.Context) {
	now := time.Now()
	for _, hs := range m.allHosts() {
		hs.mu.Lock()
		needFull := hs.lastRefresh.IsZero() || now.After(hs.nextRefresh)
		needHealth := !hs.lastRefresh.IsZero() && now.After(hs.nextHealth)
		scheduled := hs.scheduled
		hs.mu.Unlock()
		if scheduled || (!needFull && !needHealth) {
			continue
		}
		m.scheduleRefresh(ctx, hs, needFull)
	}
}

func (m *dnsManager) scheduleRefresh(ctx context.Context, hs *hostDNSState, full bool) {
	hs.mu.Lock()
	if hs.scheduled {
		hs.mu.Unlock()
		return
	}
	hs.scheduled = true
	hs.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			hs.mu.Lock()
			hs.scheduled = false
			hs.mu.Unlock()
		}()
		hostCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		hs.refreshMu.Lock()
		defer hs.refreshMu.Unlock()

		hs.mu.Lock()
		needFull := full || hs.lastRefresh.IsZero() || time.Now().After(hs.nextRefresh)
		hs.mu.Unlock()
		if needFull {
			m.refresh(hostCtx, hs)
		} else {
			m.recheck(hostCtx, hs)
		}
	}()
}

func (m *dnsManager) snapshot(hs *hostDNSState) ([]string, string) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	return healthyCandidateIPs(hs.candidates), hs.lastError
}

func (m *dnsManager) Resolve(ctx context.Context, host, scheme, port string, force bool) ([]string, error) {
	if m == nil {
		return nil, nil
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return nil, fmt.Errorf("empty upstream host")
	}
	m.RegisterHost(host, scheme, port)
	m.mu.Lock()
	hs := m.hosts[host]
	m.mu.Unlock()
	if hs == nil {
		return nil, fmt.Errorf("dns state unavailable for %s", host)
	}

	hs.mu.Lock()
	hs.scheme = scheme
	hs.port = port
	hs.mu.Unlock()

	healthy, lastErr := m.snapshot(hs)
	if force || len(healthy) == 0 || m.needsRefresh(hs) {
		hs.refreshMu.Lock()
		hs.mu.Lock()
		now := time.Now()
		needFull := force || hs.lastRefresh.IsZero() || now.After(hs.nextRefresh) || len(hs.candidates) == 0
		needHealth := !needFull && (now.After(hs.nextHealth) || countHealthy(hs.candidates) == 0)
		hs.mu.Unlock()
		switch {
		case needFull:
			m.refresh(ctx, hs)
		case needHealth:
			m.recheck(ctx, hs)
		}
		hs.refreshMu.Unlock()
		healthy, lastErr = m.snapshot(hs)
	}

	if len(healthy) == 0 {
		if lastErr != "" {
			return nil, fmt.Errorf("%s", lastErr)
		}
		return nil, fmt.Errorf("no healthy IP for %s", host)
	}
	return healthy, nil
}

func (m *dnsManager) needsRefresh(hs *hostDNSState) bool {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	now := time.Now()
	return hs.lastRefresh.IsZero() || now.After(hs.nextRefresh) || now.After(hs.nextHealth)
}

func countHealthy(candidates []*candidateState) int {
	n := 0
	for _, c := range candidates {
		if c.Healthy {
			n++
		}
	}
	return n
}

func firstHealthyIP(candidates []*candidateState) string {
	for _, c := range candidates {
		if c.Healthy {
			return c.IP
		}
	}
	return ""
}

func healthyCandidateIPs(candidates []*candidateState) []string {
	healthy := make([]*candidateState, 0, len(candidates))
	for _, c := range candidates {
		if c.Healthy {
			healthy = append(healthy, c)
		}
	}
	sortCandidates(healthy)
	out := make([]string, 0, len(healthy))
	for _, c := range healthy {
		out = append(out, c.IP)
	}
	return out
}

func sortCandidates(candidates []*candidateState) {
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Healthy != b.Healthy {
			return a.Healthy
		}
		if ta, tb := candidateTier(a), candidateTier(b); ta != tb {
			return ta < tb
		}
		if a.Healthy && a.Latency != b.Latency {
			return a.Latency < b.Latency
		}
		if a.Votes != b.Votes {
			return a.Votes > b.Votes
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.IP < b.IP
	})
}

// candidateTier ranks how much we trust an address. A single DoH answer is the
// classic poisoned-DNS shape and can still pass a TLS handshake when something
// on the path terminates TLS, so it is only ever used after consensus answers
// and explicitly configured preferred IPs.
func candidateTier(c *candidateState) int {
	switch {
	case c.Votes >= 2:
		return 0
	case c.Source != "doh":
		return 1
	default:
		return 2
	}
}

func (m *dnsManager) refresh(ctx context.Context, hs *hostDNSState) {
	hs.mu.Lock()
	host, scheme, port := hs.host, hs.scheme, hs.port
	cfLocked := hs.cfLocked
	hs.mu.Unlock()

	answers, _ := m.queryProviders(ctx, host)

	cf := cfLocked || m.cfHosts[host]
	for _, a := range answers {
		for _, ip := range a.IPs {
			if isCloudflareIP(ip) {
				cf = true
			}
		}
	}

	hasValid := len(rankDNSCandidates(answers, nil, m.opts.Family, false)) > 0
	if !hasValid && m.systemLookup != nil {
		if ips, err := m.systemLookup(ctx, host); err == nil && len(ips) > 0 {
			systemIPs := make([]string, 0, len(ips))
			for _, ip := range ips {
				if ip != nil {
					systemIPs = append(systemIPs, ip.String())
				}
			}
			answers = append(answers, providerAnswer{Provider: "system", IPs: systemIPs})
		}
	}

	preferred := make([]preferredIP, 0, len(m.cfPreferred)+len(m.preferredByHost[host]))
	for _, ip := range m.preferredByHost[host] {
		preferred = append(preferred, preferredIP{IP: ip, Source: "preferred-host"})
	}
	if cf {
		for _, ip := range m.cfPreferred {
			preferred = append(preferred, preferredIP{IP: ip, Source: "preferred-cf"})
		}
	}

	candidates := rankDNSCandidates(answers, preferred, m.opts.Family, false)
	if len(candidates) > 8 {
		candidates = candidates[:8]
	}
	m.probeCandidates(ctx, scheme, host, port, candidates)
	sortCandidates(candidates)

	now := time.Now()
	selected := firstHealthyIP(candidates)
	hs.mu.Lock()
	hs.isCF = cf
	hs.candidates = candidates
	hs.lastRefresh = now
	hs.nextRefresh = now.Add(m.opts.Refresh)
	hs.nextHealth = now.Add(m.opts.HealthInterval)
	hs.selected = selected
	if selected == "" {
		hs.lastError = "all DNS candidates failed TLS verification or reachability check"
	} else {
		hs.lastError = ""
	}
	hs.mu.Unlock()
}

func (m *dnsManager) recheck(ctx context.Context, hs *hostDNSState) {
	hs.mu.Lock()
	host, scheme, port := hs.host, hs.scheme, hs.port
	existing := make([]*candidateState, 0, len(hs.candidates))
	for _, c := range hs.candidates {
		existing = append(existing, c.clone())
	}
	hs.mu.Unlock()

	if len(existing) == 0 {
		m.refresh(ctx, hs)
		return
	}

	now := time.Now()
	toProbe := make([]*candidateState, 0, len(existing))
	for _, c := range existing {
		if c.FailedUntil.After(now) {
			c.Healthy = false
			if c.LastError == "" {
				c.LastError = "recent request failure, cooling down"
			}
			continue
		}
		toProbe = append(toProbe, c)
	}
	if len(toProbe) == 0 {
		// Every candidate is cooling down: give them one more chance so a
		// transient upstream outage cannot pin the host as unavailable forever.
		toProbe = existing
	}
	m.probeCandidates(ctx, scheme, host, port, toProbe)
	sortCandidates(existing)

	selected := firstHealthyIP(existing)
	hs.mu.Lock()
	hs.candidates = existing
	hs.nextHealth = time.Now().Add(m.opts.HealthInterval)
	hs.selected = selected
	if selected == "" {
		hs.lastError = "all DNS candidates failed TLS verification or reachability check"
	} else {
		hs.lastError = ""
	}
	hs.mu.Unlock()
}

func (m *dnsManager) queryProviders(ctx context.Context, host string) ([]providerAnswer, map[string]string) {
	if len(m.providers) == 0 {
		return nil, map[string]string{"providers": "no DoH providers configured"}
	}
	now := time.Now()
	active := make([]*dohProvider, 0, len(m.providers))
	for _, p := range m.providers {
		if !p.isCooling(now) {
			active = append(active, p)
		}
	}
	if len(active) == 0 {
		active = append(active, m.providers...)
	}

	qtypes := []string{"A"}
	switch m.opts.Family {
	case "ipv6":
		qtypes = []string{"AAAA"}
	case "auto":
		qtypes = []string{"A", "AAAA"}
	}

	results := make([]providerAnswer, len(active))
	errs := make([]string, len(active))
	var wg sync.WaitGroup
	for idx, p := range active {
		wg.Add(1)
		go func(idx int, p *dohProvider) {
			defer wg.Done()
			start := time.Now()
			var ips []string
			var lastErr error
			for _, qt := range qtypes {
				got, err := p.query(ctx, host, qt)
				if err != nil {
					lastErr = err
					continue
				}
				for _, ip := range got {
					ips = appendUniqueString(ips, ip)
				}
			}
			elapsed := time.Since(start)
			if len(ips) == 0 && lastErr != nil {
				p.recordResult(lastErr, elapsed)
				errs[idx] = lastErr.Error()
				results[idx] = providerAnswer{Provider: p.name}
				return
			}
			p.recordResult(nil, elapsed)
			results[idx] = providerAnswer{Provider: p.name, IPs: ips}
		}(idx, p)
	}
	wg.Wait()

	answers := make([]providerAnswer, 0, len(results))
	errMap := make(map[string]string)
	for idx, a := range results {
		if len(a.IPs) > 0 {
			answers = append(answers, a)
		}
		if errs[idx] != "" {
			errMap[active[idx].name] = errs[idx]
		}
	}
	return answers, errMap
}

func (m *dnsManager) probeCandidates(ctx context.Context, scheme, host, port string, candidates []*candidateState) {
	var wg sync.WaitGroup
	for _, c := range candidates {
		wg.Add(1)
		go func(c *candidateState) {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, m.opts.Timeout)
			defer cancel()
			latency, err := m.probe(pctx, scheme, host, port, c.IP)
			if err != nil {
				c.Healthy = false
				c.LastError = trimError(err.Error())
				return
			}
			c.Healthy = true
			c.LastError = ""
			c.FailedUntil = time.Time{}
			c.Latency = latency
		}(c)
	}
	wg.Wait()
}

func trimError(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) > 160 {
		return raw[:160]
	}
	return raw
}

func rankDNSCandidates(answers []providerAnswer, preferred []preferredIP, family string, allowPrivate bool) []*candidateState {
	byIP := make(map[string]*candidateState)
	votes := make(map[string][]string)
	for _, answer := range answers {
		for _, rawIP := range answer.IPs {
			ip, ok := isValidCandidateIP(rawIP, family, allowPrivate)
			if !ok {
				continue
			}
			if _, exists := votes[ip]; !exists {
				byIP[ip] = &candidateState{IP: ip, Source: "doh"}
			}
			if countProvider(votes[ip], answer.Provider) {
				votes[ip] = append(votes[ip], answer.Provider)
			}
		}
	}
	for ip, providers := range votes {
		c := byIP[ip]
		c.Votes = len(providers)
		c.Providers = append([]string(nil), providers...)
	}
	for _, pref := range preferred {
		ip, ok := isValidCandidateIP(pref.IP, family, allowPrivate)
		if !ok {
			continue
		}
		if _, exists := byIP[ip]; exists {
			continue
		}
		byIP[ip] = &candidateState{
			IP:     ip,
			Source: pref.Source,
		}
	}
	out := make([]*candidateState, 0, len(byIP))
	for _, c := range byIP {
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Votes != out[j].Votes {
			return out[i].Votes > out[j].Votes
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].IP < out[j].IP
	})
	return out
}

func countProvider(list []string, provider string) bool {
	for _, existing := range list {
		if existing == provider {
			return false
		}
	}
	return true
}

func defaultProbeIP(ctx context.Context, scheme, host, port, ip string) (time.Duration, error) {
	start := time.Now()
	addr := net.JoinHostPort(ip, port)
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, err
	}
	defer rawConn.Close()
	if scheme == "https" {
		tlsConn := tls.Client(rawConn, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
		defer tlsConn.Close()
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return 0, err
		}
	}
	return time.Since(start), nil
}

func (p *dohProvider) query(ctx context.Context, host, qtype string) ([]string, error) {
	u := *p.parsedURL
	q := u.Query()
	q.Set("name", host)
	q.Set("type", qtype)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	req.Header.Set("User-Agent", "chalaoshi-dns/1.0")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("DoH HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode DoH response: %w", err)
	}
	if payload.Status != 0 {
		return nil, fmt.Errorf("DoH status %d", payload.Status)
	}
	wantType := 1
	if qtype == "AAAA" {
		wantType = 28
	}
	out := make([]string, 0, len(payload.Answer))
	for _, ans := range payload.Answer {
		if ans.Type == wantType {
			out = appendUniqueString(out, strings.TrimSpace(ans.Data))
		}
	}
	return out, nil
}

func (p *dohProvider) isCooling(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.coolUntil)
}

func (p *dohProvider) recordResult(err error, elapsed time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checkedAt = time.Now()
	p.lastMs = elapsed.Milliseconds()
	if err != nil {
		p.lastOK = false
		p.lastError = trimError(err.Error())
		p.coolUntil = time.Now().Add(p.cooldown)
		return
	}
	p.lastOK = true
	p.lastError = ""
	p.coolUntil = time.Time{}
}

const candidateFailureCooldown = 90 * time.Second

func (m *dnsManager) ReportFailure(host, ip string) {
	if m == nil || host == "" || ip == "" {
		return
	}
	host = strings.ToLower(strings.TrimSpace(host))
	m.mu.Lock()
	hs := m.hosts[host]
	m.mu.Unlock()
	if hs == nil {
		return
	}
	hs.mu.Lock()
	defer hs.mu.Unlock()
	for _, c := range hs.candidates {
		if c.IP == ip {
			c.Healthy = false
			c.LastError = "request failed"
			c.FailedUntil = time.Now().Add(candidateFailureCooldown)
		}
	}
	sortCandidates(hs.candidates)
	hs.selected = firstHealthyIP(hs.candidates)
}

func (m *dnsManager) ReportSuccess(host, ip string, elapsed time.Duration) {
	if m == nil || host == "" || ip == "" {
		return
	}
	if elapsed <= 0 {
		return
	}
	host = strings.ToLower(strings.TrimSpace(host))
	m.mu.Lock()
	hs := m.hosts[host]
	m.mu.Unlock()
	if hs == nil {
		return
	}
	hs.mu.Lock()
	defer hs.mu.Unlock()
	for _, c := range hs.candidates {
		if c.IP != ip {
			continue
		}
		c.Healthy = true
		c.LastError = ""
		c.FailedUntil = time.Time{}
		if c.Latency == 0 {
			c.Latency = elapsed
		} else {
			c.Latency = (c.Latency*3 + elapsed) / 4
		}
	}
	sortCandidates(hs.candidates)
	if len(hs.candidates) > 0 && hs.candidates[0].Healthy {
		hs.selected = hs.candidates[0].IP
	}
}

func (m *dnsManager) Status() map[string]any {
	if m == nil {
		return map[string]any{"enabled": false}
	}
	providerStates := make([]map[string]any, 0, len(m.providers))
	now := time.Now()
	for _, p := range m.providers {
		p.mu.Lock()
		cooling := now.Before(p.coolUntil)
		state := map[string]any{
			"name":         p.name,
			"url":          p.rawURL,
			"bootstrapIps": p.bootstrapIPs,
			"ok":           p.lastOK,
			"lastMs":       p.lastMs,
			"lastError":    p.lastError,
			"cooling":      cooling,
		}
		if !p.checkedAt.IsZero() {
			state["checkedAt"] = p.checkedAt.Format(time.RFC3339)
		}
		p.mu.Unlock()
		providerStates = append(providerStates, state)
	}

	hostStates := make(map[string]any)
	for _, hs := range m.allHosts() {
		hs.mu.Lock()
		candidates := make([]IPStatus, 0, len(hs.candidates))
		for _, c := range hs.candidates {
			status := IPStatus{
				IP:        c.IP,
				Votes:     c.Votes,
				Providers: append([]string(nil), c.Providers...),
				Source:    c.Source,
				LatencyMs: c.Latency.Milliseconds(),
				Healthy:   c.Healthy,
				LastError: c.LastError,
			}
			if c.FailedUntil.After(now) {
				status.Cooldown = c.FailedUntil.Format(time.RFC3339)
			}
			candidates = append(candidates, status)
		}
		state := map[string]any{
			"selected":     hs.selected,
			"isCloudflare": hs.isCF || hs.cfLocked,
			"candidates":   candidates,
			"lastError":    hs.lastError,
		}
		if !hs.lastRefresh.IsZero() {
			state["lastRefresh"] = hs.lastRefresh.Format(time.RFC3339)
			state["nextRefresh"] = hs.nextRefresh.Format(time.RFC3339)
			state["nextHealth"] = hs.nextHealth.Format(time.RFC3339)
		}
		hs.mu.Unlock()
		hostStates[hs.host] = state
	}

	return map[string]any{
		"enabled":            true,
		"family":             m.opts.Family,
		"refreshMs":          m.opts.Refresh.Milliseconds(),
		"healthIntervalMs":   m.opts.HealthInterval.Milliseconds(),
		"timeoutMs":          m.opts.Timeout.Milliseconds(),
		"providerCooldownMs": m.opts.ProviderCooldown.Milliseconds(),
		"preferredIps":       append([]string(nil), m.cfPreferred...),
		"providers":          providerStates,
		"hosts":              hostStates,
	}
}
