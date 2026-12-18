package upstream

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const userAgent = "Mozilla/5.0 (compatible; chalaoshi-web/2.0; +local-first-sync)"

type Attempt struct {
	Base           string `json:"base"`
	IP             string `json:"ip,omitempty"`
	Code           string `json:"code"`
	Message        string `json:"message"`
	UpstreamStatus int    `json:"upstreamStatus,omitempty"`
}

type UpstreamError struct {
	Message        string
	Code           string
	UpstreamStatus int
	Attempts       []Attempt
}

func (e *UpstreamError) Error() string { return e.Message }

type TeacherHit struct {
	TID     int64
	Name    string
	College string
	Score   string
}

type CourseGPA struct {
	Name  string
	GPA   string
	Count string
}

type TeacherDetail struct {
	TID          int64
	Name         string
	College      string
	Score        string
	RatingCount  int
	RollCallRate *float64
	CommentCount int
	Courses      []CourseGPA
}

type Comment struct {
	UpstreamID string
	Content    string
	Likes      int
	Date       string
}

type GPARow struct {
	Teacher string
	GPA     string
	Count   string
}

type CollegeOption struct {
	ID   string
	Name string
}

type Client struct {
	webBases      []string
	apiBases      []string
	fallbackBases []string
	workerBases   []string
	workerSet     map[string]bool
	workerToken   string
	timeout       time.Duration
	cooldown      time.Duration
	transport     *http.Transport
	httpClient    *http.Client
	dns           *dnsManager

	mu             sync.RWMutex
	disabledUntil  map[string]time.Time
	lastServedBase string

	pinnedMu     sync.Mutex
	ipTransports map[string]*http.Transport
	ipClients    map[string]*http.Client
}

type Options struct {
	WebBases      []string
	APIBases      []string
	FallbackBases []string
	WorkerBases   []string
	WorkerToken   string
	Timeout       time.Duration
	Cooldown      time.Duration
	DNS           DNSOptions
}

func normalizeBases(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool)
	for _, item := range raw {
		base := strings.TrimRight(strings.TrimSpace(item), "/")
		if base == "" || seen[base] {
			continue
		}
		seen[base] = true
		out = append(out, base)
	}
	return out
}

func mergeBases(primary, secondary []string) []string {
	return normalizeBases(append(append([]string(nil), primary...), secondary...))
}

func NewClient(opts Options) *Client {
	if opts.Timeout <= 0 {
		opts.Timeout = 8 * time.Second
	}
	workerBases := normalizeBases(opts.WorkerBases)
	webBases := mergeBases(workerBases, opts.WebBases)
	apiBases := mergeBases(workerBases, opts.APIBases)
	fallbackBases := normalizeBases(opts.FallbackBases)

	workerSet := make(map[string]bool, len(workerBases))
	workerHosts := make([]string, 0, len(workerBases))
	for _, base := range workerBases {
		workerSet[base] = true
		if host, _, _, ok := baseTarget(base); ok {
			workerHosts = append(workerHosts, host)
		}
	}

	dialer := &net.Dialer{Timeout: opts.Timeout, KeepAlive: 30 * time.Second}
	transport := newPinnedTransport(dialer, "")

	c := &Client{
		webBases:      webBases,
		apiBases:      apiBases,
		fallbackBases: fallbackBases,
		workerBases:   workerBases,
		workerSet:     workerSet,
		workerToken:   strings.TrimSpace(opts.WorkerToken),
		timeout:       opts.Timeout,
		cooldown:      opts.Cooldown,
		transport:     transport,
		httpClient:    &http.Client{Timeout: opts.Timeout, Transport: transport},
		ipTransports:  make(map[string]*http.Transport),
		ipClients:     make(map[string]*http.Client),
		disabledUntil: make(map[string]time.Time),
		dns:           newDNSManager(opts.DNS, workerHosts),
	}
	for _, base := range append(append(append([]string(nil), webBases...), apiBases...), fallbackBases...) {
		if c.dns != nil {
			if host, scheme, port, ok := baseTarget(base); ok && needsCustomDNS(host) {
				c.dns.RegisterHost(host, scheme, port)
			}
		}
	}
	if c.dns != nil {
		c.dns.Start()
	}
	return c
}

func (c *Client) Close() {
	if c == nil {
		return
	}
	if c.dns != nil {
		c.dns.Close()
	}
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
	c.pinnedMu.Lock()
	for _, tr := range c.ipTransports {
		tr.CloseIdleConnections()
	}
	c.ipTransports = make(map[string]*http.Transport)
	c.ipClients = make(map[string]*http.Client)
	c.pinnedMu.Unlock()
}

// newPinnedTransport builds a transport that always dials one fixed IP while
// keeping the original URL host for TLS SNI and the Host header. Pinned
// transports are cached per IP so a connection is never reused across
// different candidate IPs (which would silently defeat IP failover).
func newPinnedTransport(dialer *net.Dialer, ip string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if ip != "" {
				_, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				addr = net.JoinHostPort(ip, port)
			}
			return dialer.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
	}
}

func (c *Client) clientForIP(ip string) *http.Client {
	if ip == "" {
		return c.httpClient
	}
	c.pinnedMu.Lock()
	defer c.pinnedMu.Unlock()
	if hc, ok := c.ipClients[ip]; ok {
		return hc
	}
	tr, ok := c.ipTransports[ip]
	if !ok {
		dialer := &net.Dialer{Timeout: c.timeout, KeepAlive: 30 * time.Second}
		tr = newPinnedTransport(dialer, ip)
		c.ipTransports[ip] = tr
	}
	hc := &http.Client{Timeout: c.timeout, Transport: tr}
	c.ipClients[ip] = hc
	return hc
}

func baseTarget(base string) (host, scheme, port string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return "", "", "", false
	}
	scheme = strings.ToLower(u.Scheme)
	if scheme == "" {
		scheme = "https"
	}
	host = strings.ToLower(u.Hostname())
	port = u.Port()
	if port == "" {
		if scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	return host, scheme, port, host != ""
}

func needsCustomDNS(host string) bool {
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	return net.ParseIP(host) == nil
}

func (c *Client) isWorkerBase(base string) bool {
	return c.workerSet[strings.TrimRight(base, "/")]
}

func (c *Client) isDisabled(base string) bool {
	c.mu.RLock()
	until, ok := c.disabledUntil[base]
	c.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(until) {
		c.mu.Lock()
		delete(c.disabledUntil, base)
		c.mu.Unlock()
		return false
	}
	return true
}

func (c *Client) disable(base string) {
	if c.cooldown <= 0 {
		return
	}
	c.mu.Lock()
	c.disabledUntil[base] = time.Now().Add(c.cooldown)
	c.mu.Unlock()
}

func (c *Client) markSuccess(base string) {
	c.mu.Lock()
	delete(c.disabledUntil, base)
	c.lastServedBase = base
	c.mu.Unlock()
}

func (c *Client) Status() map[string]any {
	c.mu.RLock()
	disabled := make([]string, 0)
	now := time.Now()
	for b, until := range c.disabledUntil {
		if until.After(now) {
			disabled = append(disabled, b)
		}
	}
	lastServed := c.lastServedBase
	c.mu.RUnlock()
	status := map[string]any{
		"webBases":       c.webBases,
		"apiBases":       c.apiBases,
		"fallbackBases":  c.fallbackBases,
		"workerBases":    c.workerBases,
		"timeoutMs":      c.timeout.Milliseconds(),
		"cooldownMs":     c.cooldown.Milliseconds(),
		"disabledBases":  disabled,
		"lastServedBase": lastServed,
	}
	if c.dns != nil {
		status["dns"] = c.dns.Status()
	} else {
		status["dns"] = map[string]any{"enabled": false}
	}
	return status
}

func isDomainLevelStatus(status int) bool {
	return status == 403 || status == 408 || status == 429 || status >= 500
}

// isSoftBlockPage detects mirror quota notices or Cloudflare challenge pages served with HTTP 200.
func isSoftBlockPage(body string) bool {
	return strings.Contains(body, "今日访问额度已用完") ||
		strings.Contains(body, "Attention Required! | Cloudflare") ||
		strings.Contains(body, "Sorry, you have been blocked") ||
		strings.Contains(body, "Just a moment...")
}

func (c *Client) tryBases(ctx context.Context, bases []string, pathAndQuery string) (string, *UpstreamError) {
	probeAll := len(bases) > 0
	for _, b := range bases {
		if !c.isDisabled(b) {
			probeAll = false
			break
		}
	}

	var attempts []Attempt
	var lastErr *UpstreamError

	for _, base := range bases {
		if c.isDisabled(base) && !probeAll {
			attempts = append(attempts, Attempt{
				Base:    base,
				Code:    "upstream_circuit_open",
				Message: "该上游正在冷却，已跳过本次请求",
			})
			continue
		}

		host, scheme, port, _ := baseTarget(base)
		ips := []string{""}
		if c.dns != nil && needsCustomDNS(host) {
			resolved, dnsErr := c.dns.Resolve(ctx, host, scheme, port, probeAll)
			if dnsErr != nil || len(resolved) == 0 {
				msg := fmt.Sprintf("上游 DNS/健康检查无可用 IP：%v", dnsErr)
				att := Attempt{Base: base, Code: "upstream_dns_unavailable", Message: msg}
				attempts = append(attempts, att)
				lastErr = &UpstreamError{Message: msg, Code: att.Code, Attempts: append([]Attempt(nil), attempts...)}
				c.disable(base)
				continue
			}
			if len(resolved) > 2 {
				resolved = resolved[:2]
			}
			ips = resolved
		}

		for _, ip := range ips {
			body, att, retryNextIP, done := c.tryBaseOnce(ctx, base, host, pathAndQuery, ip)
			if body != "" {
				c.markSuccess(base)
				return body, nil
			}
			if att != nil {
				attempts = append(attempts, *att)
				lastErr = &UpstreamError{
					Message:        att.Message,
					Code:           att.Code,
					UpstreamStatus: att.UpstreamStatus,
					Attempts:       append([]Attempt(nil), attempts...),
				}
				if att.UpstreamStatus == 404 {
					return "", lastErr
				}
				if isDomainLevelStatus(att.UpstreamStatus) {
					c.disable(base)
					break
				}
			}
			if done {
				c.disable(base)
				break
			}
			if retryNextIP && ip != "" && c.dns != nil {
				c.dns.ReportFailure(host, ip)
				continue
			}
			if ip == "" {
				c.disable(base)
				break
			}
		}
		if !c.isDisabled(base) {
			c.disable(base)
		}
	}

	if lastErr == nil {
		if len(bases) == 0 {
			lastErr = &UpstreamError{
				Message:  "未配置可用的上游域名",
				Code:     "upstream_not_configured",
				Attempts: attempts,
			}
		} else {
			lastErr = &UpstreamError{
				Message:  "所有上游均不可用或正在冷却",
				Code:     "upstream_unavailable",
				Attempts: attempts,
			}
		}
	}
	return "", lastErr
}

func (c *Client) tryBaseOnce(ctx context.Context, base, host, pathAndQuery, ip string) (body string, att *Attempt, retryNextIP bool, stopBase bool) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+pathAndQuery, nil)
	if err != nil {
		msg := fmt.Sprintf("构造上游请求失败：%v", err)
		return "", &Attempt{Base: base, IP: ip, Code: "upstream_request_error", Message: msg}, false, true
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.6")
	if c.isWorkerBase(base) && c.workerToken != "" {
		req.Header.Set("X-Upstream-Token", c.workerToken)
	}

	start := time.Now()
	resp, err := c.clientForIP(ip).Do(req)
	if err != nil {
		code := "upstream_network_error"
		msg := fmt.Sprintf("无法连接上游")
		if ip != "" {
			msg = fmt.Sprintf("无法连接上游 IP %s", ip)
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			code = "upstream_timeout"
			msg = fmt.Sprintf("上游请求超时（%dms）", c.timeout.Milliseconds())
			if ip != "" {
				msg = fmt.Sprintf("上游 IP %s 请求超时（%dms）", ip, c.timeout.Milliseconds())
			}
		} else if ip != "" {
			msg = fmt.Sprintf("%s：%v", msg, err)
		} else {
			msg = fmt.Sprintf("%s：%v", msg, err)
		}
		return "", &Attempt{Base: base, IP: ip, Code: code, Message: msg}, ip != "", ip == ""
	}

	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if readErr != nil {
		return "", &Attempt{Base: base, IP: ip, Code: "upstream_read_error", Message: readErr.Error()}, ip != "", ip == ""
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		att := &Attempt{
			Base:           base,
			IP:             ip,
			Code:           fmt.Sprintf("upstream_http_%d", resp.StatusCode),
			Message:        fmt.Sprintf("上游返回 HTTP %d", resp.StatusCode),
			UpstreamStatus: resp.StatusCode,
		}
		return "", att, false, resp.StatusCode == 404
	}

	body = string(bodyBytes)
	if strings.TrimSpace(body) == "" || isSoftBlockPage(body) {
		att := &Attempt{
			Base:    base,
			IP:      ip,
			Code:    "upstream_blocked_or_empty",
			Message: "上游返回空内容或拦截/额度耗尽页面",
		}
		return "", att, false, true
	}
	if ip != "" && c.dns != nil {
		c.dns.ReportSuccess(host, ip, time.Since(start))
	}
	return body, nil, false, false
}

func (c *Client) fetchWithFailover(ctx context.Context, bases []string, pathAndQuery string) (string, error) {
	body, err := c.tryBases(ctx, bases, pathAndQuery)
	if err == nil {
		return body, nil
	}
	if err.UpstreamStatus == 404 {
		return "", err
	}
	if len(c.fallbackBases) > 0 {
		fbBody, fbErr := c.tryBases(ctx, c.fallbackBases, pathAndQuery)
		if fbErr == nil {
			return fbBody, nil
		}
		return "", &UpstreamError{
			Message:  "主上游与兜底上游均不可用",
			Code:     "upstream_unavailable",
			Attempts: append(err.Attempts, fbErr.Attempts...),
		}
	}
	return "", err
}

var (
	reTags        = regexp.MustCompile(`<[^>]+>`)
	reSpaces      = regexp.MustCompile(`\s+`)
	reSearchItem  = regexp.MustCompile(`(?s)class="item"[^>]*window\.location='/t/(\d+)/'.*?<h3>([^<]+)</h3>.*?<p>([^<]*)</p>.*?<h2>([^<]+)</h2>`)
	reName        = regexp.MustCompile(`(?s)class="teacher">.*?<h3>([^<]+)</h3>`)
	reCollege     = regexp.MustCompile(`<p id="cmcinfo">[^<]*</p>\s*<p>([^<]+)</p>`)
	reRate        = regexp.MustCompile(`<div class="right">\s*<h2>([0-9.]+|N/A)</h2>\s*<p>(\d+)人参与评分`)
	reRollCall    = regexp.MustCompile(`([\d.]+)%的人认为该老师会点名`)
	reCommCount   = regexp.MustCompile(`(\d+)个评论`)
	reCourse      = regexp.MustCompile(`class="course_name">([^<]+)</p>\s*</div>\s*<div class="right">\s*<p>([^<]+)</p>`)
	reComment     = regexp.MustCompile(`(?s)id="comment-page">.*?<p>(.*?)</p>\s*</div>\s*<div class="right">\s*<a class="up[^"]*" id="like_(\d+)"[^>]*>[^<]*</a>\s*<p class="\d+-count">([^<]*)</p>\s*<a class="down[^"]*" id="dislike_\d+"[^>]*>[^<]*</a>\s*</div>\s*</div>\s*<p class="comment-footer">发布于&nbsp;([\d.]+)`)
	reSignedInt   = regexp.MustCompile(`-?\d+`)
	reGPARow      = regexp.MustCompile(`(?s)<tr[^>]*>\s*<td class="course_name">([^<]+)</td>\s*<td>(.*?)</td>\s*<td>(.*?)</td>`)
	reHotLink     = regexp.MustCompile(`<a[^>]*href="/t/(\d+)/"[^>]*>([^<]+)</a>`)
	reCollegeOpts = regexp.MustCompile(`<option\s+value="(\d+)">([^<]+)</option>`)
)

func cleanHTML(s string) string {
	s = reTags.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = reSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func parseGPACount(raw string) (gpa, count string) {
	idx := strings.LastIndex(raw, "/")
	if idx == -1 {
		return strings.TrimSpace(raw), ""
	}
	return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+1:])
}

func (c *Client) SearchTeachers(ctx context.Context, q string) ([]TeacherHit, error) {
	path := "/search?" + url.Values{"q": {q}}.Encode()
	body, err := c.fetchWithFailover(ctx, c.webBases, path)
	if err != nil {
		return nil, err
	}
	matches := reSearchItem.FindAllStringSubmatch(body, -1)
	hits := make([]TeacherHit, 0, len(matches))
	for _, m := range matches {
		tid, _ := strconv.ParseInt(m[1], 10, 64)
		if tid <= 0 {
			continue
		}
		hits = append(hits, TeacherHit{
			TID:     tid,
			Name:    cleanHTML(m[2]),
			College: cleanHTML(m[3]),
			Score:   cleanHTML(m[4]),
		})
	}
	return hits, nil
}

func (c *Client) TeacherDetail(ctx context.Context, tid int64) (*TeacherDetail, error) {
	body, err := c.fetchWithFailover(ctx, c.webBases, fmt.Sprintf("/t/%d/", tid))
	if err != nil {
		return nil, err
	}
	nameM := reName.FindStringSubmatch(body)
	if len(nameM) < 2 {
		return nil, &UpstreamError{Message: "未找到该老师(可能不存在或已被删除)", Code: "teacher_not_found", UpstreamStatus: 404}
	}
	name := cleanHTML(nameM[1])
	if name == "" {
		return nil, &UpstreamError{Message: "未找到该老师(可能不存在或已被删除)", Code: "teacher_not_found", UpstreamStatus: 404}
	}

	detail := &TeacherDetail{
		TID:   tid,
		Name:  name,
		Score: "N/A",
	}
	if m := reCollege.FindStringSubmatch(body); len(m) >= 2 {
		detail.College = cleanHTML(m[1])
	}
	if m := reRate.FindStringSubmatch(body); len(m) >= 3 {
		detail.Score = strings.TrimSpace(m[1])
		detail.RatingCount, _ = strconv.Atoi(m[2])
	}
	if m := reRollCall.FindStringSubmatch(body); len(m) >= 2 {
		if v, pErr := strconv.ParseFloat(m[1], 64); pErr == nil {
			detail.RollCallRate = &v
		}
	}
	if m := reCommCount.FindStringSubmatch(body); len(m) >= 2 {
		detail.CommentCount, _ = strconv.Atoi(m[1])
	}
	for _, cm := range reCourse.FindAllStringSubmatch(body, -1) {
		gpa, count := parseGPACount(cleanHTML(cm[2]))
		detail.Courses = append(detail.Courses, CourseGPA{
			Name:  cleanHTML(cm[1]),
			GPA:   gpa,
			Count: count,
		})
	}
	return detail, nil
}

func (c *Client) Comments(ctx context.Context, tid int64, sort string) ([]Comment, error) {
	if sort != "rate" {
		sort = "time"
	}
	body, err := c.fetchWithFailover(ctx, c.apiBases, fmt.Sprintf("/comments/%d?sort=%s", tid, sort))
	if err != nil {
		return nil, err
	}
	matches := reComment.FindAllStringSubmatch(body, -1)
	out := make([]Comment, 0, len(matches))
	for _, m := range matches {
		likes := 0
		if numStr := reSignedInt.FindString(cleanHTML(m[3])); numStr != "" {
			likes, _ = strconv.Atoi(numStr)
		}
		out = append(out, Comment{
			UpstreamID: m[2],
			Content:    cleanHTML(m[1]),
			Likes:      likes,
			Date:       strings.TrimSpace(m[4]),
		})
	}
	return out, nil
}

func (c *Client) CourseGPA(ctx context.Context, course string) ([]GPARow, error) {
	path := "/gpa?" + url.Values{"course": {course}}.Encode()
	body, err := c.fetchWithFailover(ctx, c.apiBases, path)
	if err != nil {
		return nil, err
	}
	matches := reGPARow.FindAllStringSubmatch(body, -1)
	rows := make([]GPARow, 0, len(matches))
	for _, m := range matches {
		rows = append(rows, GPARow{
			Teacher: cleanHTML(m[1]),
			GPA:     cleanHTML(m[2]),
			Count:   cleanHTML(m[3]),
		})
	}
	return rows, nil
}

// FetchHomepageSeed extracts teacher IDs and college IDs from the homepage for initial seeding.
func (c *Client) FetchHomepageSeed(ctx context.Context) (tids []int64, colleges []CollegeOption, err error) {
	body, err := c.fetchWithFailover(ctx, c.webBases, "/")
	if err != nil {
		return nil, nil, err
	}
	seen := make(map[int64]bool)
	for _, m := range reHotLink.FindAllStringSubmatch(body, -1) {
		tid, _ := strconv.ParseInt(m[1], 10, 64)
		if tid > 0 && !seen[tid] {
			seen[tid] = true
			tids = append(tids, tid)
		}
	}
	for _, m := range reCollegeOpts.FindAllStringSubmatch(body, -1) {
		colleges = append(colleges, CollegeOption{ID: m[1], Name: cleanHTML(m[2])})
	}
	return tids, colleges, nil
}

// FetchCollegeSeed fetches teacher IDs shown on a college's homepage ranking.
func (c *Client) FetchCollegeSeed(ctx context.Context, collegeID string) ([]int64, error) {
	body, err := c.fetchWithFailover(ctx, c.webBases, "/?college="+url.QueryEscape(collegeID))
	if err != nil {
		return nil, err
	}
	seen := make(map[int64]bool)
	var tids []int64
	for _, m := range reHotLink.FindAllStringSubmatch(body, -1) {
		tid, _ := strconv.ParseInt(m[1], 10, 64)
		if tid > 0 && !seen[tid] {
			seen[tid] = true
			tids = append(tids, tid)
		}
	}
	return tids, nil
}
