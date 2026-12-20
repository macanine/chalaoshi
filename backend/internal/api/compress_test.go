package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

func gzipTestHandler(contentType string, body string, status int) http.Handler {
	return gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
}

func TestGzipMiddleware(t *testing.T) {
	big := `{"k":"` + strings.Repeat("abcdefgh", 400) + `"}`
	ae := map[string]string{"Accept-Encoding": "gzip"}

	rec := do(gzipTestHandler("application/json; charset=utf-8", big, 200), "GET", "/", ae)
	if rec.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("big JSON not gzipped: %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); string(got) != big {
		t.Fatal("round trip mismatch")
	}

	cases := []struct {
		name string
		h    http.Handler
		hdr  map[string]string
		meth string
	}{
		{"tiny body", gzipTestHandler("application/json", `{"a":1}`, 200), ae, "GET"},
		{"no accept-encoding", gzipTestHandler("application/json", big, 200), nil, "GET"},
		{"q=0 opt-out", gzipTestHandler("application/json", big, 200), map[string]string{"Accept-Encoding": "gzip;q=0"}, "GET"},
		{"range request", gzipTestHandler("application/json", big, 200), map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"}, "GET"},
		{"head", gzipTestHandler("application/json", big, 200), ae, "HEAD"},
		{"image", gzipTestHandler("image/png", big, 200), ae, "GET"},
		{"304", gzipTestHandler("application/json", "", 304), ae, "GET"},
	}
	for _, c := range cases {
		rec := do(c.h, c.meth, "/", c.hdr)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: unexpectedly compressed", c.name)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s: Vary missing", c.name)
		}
	}

	// Sniffed type (no Content-Type) is text -> compressed; error statuses keep their code.
	sniff := gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, strings.Repeat("hello ", 500))
	}))
	rec = do(sniff, "GET", "/", ae)
	if rec.Code != http.StatusBadGateway || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("sniffed text: code=%d enc=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestAcceptsGzip(t *testing.T) {
	for in, want := range map[string]bool{
		"gzip":               true,
		"br, gzip;q=0.8":     true,
		"GZIP":               true,
		"*":                  true,
		"identity":           false,
		"gzip;q=0":           false,
		"gzip; q=0.0, br":    false,
		"":                   false,
		"deflate, br":        false,
		"x-gzip-ish, gzip;q": true,
	} {
		r, _ := http.NewRequest("GET", "/", nil)
		if in != "" {
			r.Header.Set("Accept-Encoding", in)
		}
		if got := acceptsGzip(r); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", in, got, want)
		}
	}
}
