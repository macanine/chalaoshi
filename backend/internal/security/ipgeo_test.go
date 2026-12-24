package security

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestIPGeoResolverSpecialAndCache(t *testing.T) {
	var hits atomic.Int32
	baiduSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"0","data":[{"location":"浙江省杭州市   移动"}]}`))
	}))
	defer baiduSrv.Close()

	res := &IPGeoResolver{
		client:    baiduSrv.Client(),
		baiduBase: baiduSrv.URL,
		items:     make(map[string]ipGeoEntry),
	}

	ctx := context.Background()
	if got := res.Lookup(ctx, "127.0.0.1"); got != "本地回环" {
		t.Fatalf("loopback = %q, want 本地回环", got)
	}
	if got := res.Lookup(ctx, "10.196.1.2"); got != "局域网" {
		t.Fatalf("private = %q, want 局域网", got)
	}
	if got := res.Lookup(ctx, "2001:da8:e000:88::11"); got != "浙江省杭州市 浙江大学教育网" {
		t.Fatalf("cernet2 = %q", got)
	}
	if got := res.Lookup(ctx, "invalid-ip"); got != "" {
		t.Fatalf("invalid = %q, want empty", got)
	}

	got1 := res.Lookup(ctx, "39.174.132.73")
	if got1 != "浙江省杭州市 移动" {
		t.Fatalf("first lookup = %q, want 浙江省杭州市 移动", got1)
	}
	got2 := res.Lookup(ctx, "39.174.132.73")
	if got2 != got1 {
		t.Fatalf("cached lookup = %q, want %q", got2, got1)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 upstream call due to cache, got %d", hits.Load())
	}
}

func TestIPGeoResolverFallbackAndIPv6(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()

	pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		utf8JSON := `{"ip":"39.174.132.73","pro":"浙江省","city":"杭州市","addr":"浙江省杭州市 移通"}`
		gbkBytes, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(utf8JSON))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(gbkBytes)
	}))
	defer pconlineSrv.Close()

	ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","country":"中国","regionName":"浙江","city":"杭州","isp":"China Telecom"}`))
	}))
	defer ipAPISrv.Close()

	res := &IPGeoResolver{
		client:       pconlineSrv.Client(),
		baiduBase:    failSrv.URL,
		pconlineBase: pconlineSrv.URL,
		ipAPIBase:    ipAPISrv.URL,
		items:        make(map[string]ipGeoEntry),
	}

	ctx := context.Background()
	if got := res.Lookup(ctx, "39.174.132.73"); got != "浙江省杭州市 移动" {
		t.Fatalf("pconline fallback = %q, want 浙江省杭州市 移动", got)
	}
	if got := res.Lookup(ctx, "240e:390:1234::1"); got != "浙江 杭州 电信" {
		t.Fatalf("ipv6 lookup = %q, want 浙江 杭州 电信", got)
	}
}
