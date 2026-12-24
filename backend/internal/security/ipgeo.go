package security

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const (
	ipGeoMaxEntries    = 4096
	ipGeoHitTTL        = 24 * time.Hour
	ipGeoMissTTL       = 5 * time.Minute
	ipGeoSingleTimeout = 1200 * time.Millisecond
	ipGeoTotalTimeout  = 2200 * time.Millisecond
	ipGeoMaxBodyBytes  = 64 << 10
)

var zjuCERNET2Prefix = netip.MustParsePrefix("2001:da8:e000::/40")

type ipGeoEntry struct {
	location  string
	expiresAt int64
}

// IPGeoResolver resolves human-readable IP geolocation + ISP strings with bounded in-memory caching.
type IPGeoResolver struct {
	client       *http.Client
	baiduBase    string
	pconlineBase string
	ipAPIBase    string
	ipWhoIsBase  string

	mu    sync.RWMutex
	items map[string]ipGeoEntry
	sf    singleflight.Group
}

func NewIPGeoResolver() *IPGeoResolver {
	return &IPGeoResolver{
		client:       &http.Client{Timeout: ipGeoSingleTimeout},
		baiduBase:    "https://opendata.baidu.com/api.php",
		pconlineBase: "https://whois.pconline.com.cn/ipJson.jsp",
		ipAPIBase:    "http://ip-api.com/json",
		ipWhoIsBase:  "https://ipwho.is",
		items:        make(map[string]ipGeoEntry, 128),
	}
}

// Lookup returns a concise Chinese location + ISP label (e.g. "浙江省杭州市 移动") for ipStr.
// Returns "" on invalid IPs or if all upstream providers fail/timeout.
func (r *IPGeoResolver) Lookup(ctx context.Context, ipStr string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return ""
	}
	addr = addr.Unmap()

	if addr.IsLoopback() {
		return "本地回环"
	}
	if addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
		return "局域网"
	}
	if zjuCERNET2Prefix.Contains(addr) {
		return "浙江省杭州市 浙江大学教育网"
	}

	key := addr.String()
	if loc, ok := r.getCached(key); ok {
		return loc
	}

	ch := r.sf.DoChan(key, func() (any, error) {
		if loc, ok := r.getCached(key); ok {
			return loc, nil
		}
		lookupCtx, cancel := context.WithTimeout(context.Background(), ipGeoTotalTimeout)
		defer cancel()

		loc := r.resolveUncached(lookupCtx, addr)
		ttl := ipGeoHitTTL
		if loc == "" {
			ttl = ipGeoMissTTL
		}
		r.setCached(key, loc, ttl)
		return loc, nil
	})

	select {
	case <-ctx.Done():
		return ""
	case res := <-ch:
		if s, ok := res.Val.(string); ok {
			return s
		}
		return ""
	}
}

func (r *IPGeoResolver) getCached(key string) (string, bool) {
	now := time.Now().UnixNano()
	r.mu.RLock()
	e, ok := r.items[key]
	r.mu.RUnlock()
	if !ok {
		return "", false
	}
	if now > e.expiresAt {
		r.mu.Lock()
		delete(r.items, key)
		r.mu.Unlock()
		return "", false
	}
	return e.location, true
}

func (r *IPGeoResolver) setCached(key, loc string, ttl time.Duration) {
	now := time.Now().UnixNano()
	exp := now + ttl.Nanoseconds()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.items) >= ipGeoMaxEntries {
		removed := 0
		for k, v := range r.items {
			if now > v.expiresAt {
				delete(r.items, k)
				removed++
			}
			if removed >= 64 {
				break
			}
		}
		if len(r.items) >= ipGeoMaxEntries {
			for k := range r.items {
				delete(r.items, k)
				removed++
				if removed >= 64 {
					break
				}
			}
		}
	}
	r.items[key] = ipGeoEntry{location: loc, expiresAt: exp}
}

func (r *IPGeoResolver) resolveUncached(ctx context.Context, addr netip.Addr) string {
	ip := addr.String()
	if addr.Is4() {
		if loc := r.lookupBaidu(ctx, ip); loc != "" {
			return loc
		}
		if loc := r.lookupPCOnline(ctx, ip); loc != "" {
			return loc
		}
		return r.lookupIPAPI(ctx, ip)
	}
	if loc := r.lookupIPAPI(ctx, ip); loc != "" {
		return loc
	}
	return r.lookupIPWhoIs(ctx, ip)
}

func (r *IPGeoResolver) fetchBody(ctx context.Context, targetURL string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, ipGeoSingleTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "chalaoshi-ipgeo/1.0")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, ipGeoMaxBodyBytes))
}

func (r *IPGeoResolver) lookupBaidu(ctx context.Context, ip string) string {
	if r.baiduBase == "" {
		return ""
	}
	u := fmt.Sprintf("%s?query=%s&co=&resource_id=6006&oe=utf8", r.baiduBase, url.QueryEscape(ip))
	raw, err := r.fetchBody(ctx, u)
	if err != nil {
		return ""
	}
	var payload struct {
		Status string `json:"status"`
		Data   []struct {
			Location string `json:"location"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Status != "0" || len(payload.Data) == 0 {
		return ""
	}
	return normalizeGeoText(payload.Data[0].Location)
}

func (r *IPGeoResolver) lookupPCOnline(ctx context.Context, ip string) string {
	if r.pconlineBase == "" {
		return ""
	}
	u := fmt.Sprintf("%s?ip=%s&json=true", r.pconlineBase, url.QueryEscape(ip))
	raw, err := r.fetchBody(ctx, u)
	if err != nil {
		return ""
	}
	decoded, err := io.ReadAll(transform.NewReader(strings.NewReader(string(raw)), simplifiedchinese.GB18030.NewDecoder()))
	if err != nil {
		return ""
	}
	var payload struct {
		Pro  string `json:"pro"`
		City string `json:"city"`
		Addr string `json:"addr"`
	}
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return ""
	}
	text := normalizeGeoText(payload.Addr)
	if text == "" {
		text = normalizeGeoText(payload.Pro + payload.City)
	}
	text = strings.ReplaceAll(text, "移通", "移动")
	return text
}

func (r *IPGeoResolver) lookupIPAPI(ctx context.Context, ip string) string {
	if r.ipAPIBase == "" {
		return ""
	}
	u := fmt.Sprintf("%s/%s?lang=zh-CN&fields=status,country,regionName,city,isp", strings.TrimRight(r.ipAPIBase, "/"), url.PathEscape(ip))
	raw, err := r.fetchBody(ctx, u)
	if err != nil {
		return ""
	}
	var payload struct {
		Status     string `json:"status"`
		Country    string `json:"country"`
		RegionName string `json:"regionName"`
		City       string `json:"city"`
		ISP        string `json:"isp"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Status != "success" {
		return ""
	}
	return formatStructuredGeo(payload.Country, payload.RegionName, payload.City, payload.ISP)
}

func (r *IPGeoResolver) lookupIPWhoIs(ctx context.Context, ip string) string {
	if r.ipWhoIsBase == "" {
		return ""
	}
	u := fmt.Sprintf("%s/%s", strings.TrimRight(r.ipWhoIsBase, "/"), url.PathEscape(ip))
	raw, err := r.fetchBody(ctx, u)
	if err != nil {
		return ""
	}
	var payload struct {
		Success    bool   `json:"success"`
		Country    string `json:"country"`
		Region     string `json:"region"`
		City       string `json:"city"`
		Connection struct {
			ISP string `json:"isp"`
		} `json:"connection"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || !payload.Success {
		return ""
	}
	return formatStructuredGeo(payload.Country, payload.Region, payload.City, payload.Connection.ISP)
}

func formatStructuredGeo(country, region, city, isp string) string {
	country = strings.TrimSpace(country)
	region = strings.TrimSpace(region)
	city = strings.TrimSpace(city)
	isp = simplifyISP(isp)

	var placeParts []string
	if country != "" && country != "中国" && !strings.EqualFold(country, "China") {
		placeParts = append(placeParts, country)
	}
	if region != "" && !samePlace(region, country) {
		placeParts = append(placeParts, region)
	}
	if city != "" && !samePlace(city, region) && !samePlace(city, country) {
		placeParts = append(placeParts, city)
	}
	if len(placeParts) == 0 && country != "" {
		placeParts = append(placeParts, country)
	}

	place := strings.Join(placeParts, " ")
	if isp != "" && place != "" {
		return normalizeGeoText(place + " " + isp)
	}
	if place != "" {
		return normalizeGeoText(place)
	}
	return normalizeGeoText(isp)
}

func samePlace(a, b string) bool {
	na := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(a), "省"), "市")
	nb := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(b), "省"), "市")
	return na != "" && strings.EqualFold(na, nb)
}

func simplifyISP(isp string) string {
	s := strings.TrimSpace(isp)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "cernet"):
		return "教育网"
	case strings.Contains(lower, "china mobile"):
		return "移动"
	case strings.Contains(lower, "china telecom") || strings.Contains(lower, "chinanet"):
		return "电信"
	case strings.Contains(lower, "china unicom") || strings.Contains(lower, "cncgroup"):
		return "联通"
	case strings.Contains(lower, "alibaba") || strings.Contains(lower, "aliyun"):
		return "阿里云"
	case strings.Contains(lower, "tencent"):
		return "腾讯云"
	default:
		return s
	}
}

func normalizeGeoText(s string) string {
	fields := strings.Fields(strings.TrimSpace(s))
	return strings.Join(fields, " ")
}
