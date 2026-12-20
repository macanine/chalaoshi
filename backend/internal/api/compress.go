package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	// Bodies smaller than this are not worth the CPU/header overhead of gzip.
	gzipMinSize = 1024
	// Level 5 keeps ~95% of the level-6 ratio at noticeably lower CPU for on-the-fly responses.
	gzipLevel = 5
)

var gzipPool = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, gzipLevel)
	return zw
}}

// compressibleType reports whether a Content-Type is text-like. Already-compressed formats
// (png/jpg/woff2/zip/...) are deliberately excluded.
func compressibleType(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(contentType))
	}
	switch {
	case strings.HasPrefix(mt, "text/"):
		return true
	case strings.HasSuffix(mt, "+json"), strings.HasSuffix(mt, "+xml"):
		return true
	}
	switch mt {
	case "application/json", "application/javascript", "application/x-javascript",
		"application/xml", "application/manifest+json", "image/svg+xml", "application/rss+xml", "application/atom+xml":
		return true
	}
	return false
}

// acceptsGzip parses Accept-Encoding and honours explicit q=0 opt-outs.
func acceptsGzip(r *http.Request) bool {
	for _, header := range r.Header.Values("Accept-Encoding") {
		for _, part := range strings.Split(header, ",") {
			name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") && strings.TrimSpace(name) != "*" {
				continue
			}
			if q, ok := strings.CutPrefix(strings.ReplaceAll(strings.ToLower(params), " ", ""), "q="); ok {
				if v, err := strconv.ParseFloat(q, 64); err == nil && v <= 0 {
					return false
				}
			}
			return true
		}
	}
	return false
}

// gzipMiddleware transparently gzips text-like responses of at least gzipMinSize bytes for
// clients that accept it. It never touches ranged requests, HEAD, 1xx/204/206/304, responses that
// already carry a Content-Encoding (e.g. the pre-compressed static cache), or non-text types.
// Vary: Accept-Encoding is always added so shared caches keep the variants apart.
func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method != http.MethodGet || r.Header.Get("Range") != "" || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		next.ServeHTTP(gw, r)
		// Deliberately not deferred: if the handler panics the buffered bytes must be dropped so
		// the recovery middleware can still answer with a clean 500.
		gw.finish()
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	status  int
	decided bool
	buf     bytes.Buffer
	zw      *gzip.Writer
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.decided || g.status != 0 {
		return
	}
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		g.ResponseWriter.WriteHeader(code) // informational, final status still to come
		return
	}
	g.status = code
	h := g.Header()
	switch {
	case code == http.StatusNoContent, code == http.StatusNotModified, code == http.StatusPartialContent,
		h.Get("Content-Encoding") != "":
		g.passthrough()
	case h.Get("Content-Length") != "":
		if n, err := strconv.ParseInt(h.Get("Content-Length"), 10, 64); err == nil && n < gzipMinSize {
			g.passthrough()
		}
	}
	if !g.decided {
		if ct := h.Get("Content-Type"); ct != "" && !compressibleType(ct) {
			g.passthrough()
		}
	}
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.decided {
		if g.status == 0 {
			g.WriteHeader(http.StatusOK)
		}
	}
	if g.decided {
		if g.zw != nil {
			return g.zw.Write(p)
		}
		return g.ResponseWriter.Write(p)
	}
	if g.Header().Get("Content-Type") == "" {
		// Mirror net/http's sniffing so the compress/skip decision sees the real type.
		g.Header().Set("Content-Type", http.DetectContentType(p))
		if !compressibleType(g.Header().Get("Content-Type")) {
			g.passthrough()
			return g.ResponseWriter.Write(p)
		}
	}
	g.buf.Write(p)
	if g.buf.Len() >= gzipMinSize {
		g.startGzip()
	}
	return len(p), nil
}

// passthrough commits to an uncompressed response and flushes anything buffered.
func (g *gzipResponseWriter) passthrough() {
	g.decided = true
	if g.status == 0 {
		g.status = http.StatusOK
	}
	g.ResponseWriter.WriteHeader(g.status)
	if g.buf.Len() > 0 {
		_, _ = g.ResponseWriter.Write(g.buf.Bytes())
		g.buf.Reset()
	}
}

func (g *gzipResponseWriter) startGzip() {
	g.decided = true
	h := g.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	if etag := h.Get("ETag"); etag != "" && !strings.HasPrefix(etag, "W/") {
		h.Set("ETag", "W/"+etag) // the bytes differ from the identity representation
	}
	g.ResponseWriter.WriteHeader(g.status)
	g.zw = gzipPool.Get().(*gzip.Writer)
	g.zw.Reset(g.ResponseWriter)
	_, _ = g.zw.Write(g.buf.Bytes())
	g.buf.Reset()
}

func (g *gzipResponseWriter) Flush() {
	if !g.decided {
		if g.status == 0 {
			g.status = http.StatusOK
		}
		if g.buf.Len() >= gzipMinSize {
			g.startGzip()
		} else {
			g.passthrough()
		}
	}
	if g.zw != nil {
		_ = g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// finish completes the response after the handler returned normally.
func (g *gzipResponseWriter) finish() {
	if g.zw != nil {
		_ = g.zw.Close()
		g.zw.Reset(io.Discard) // drop the reference to this response before pooling
		gzipPool.Put(g.zw)
		g.zw = nil
		return
	}
	if !g.decided && g.status != 0 {
		g.passthrough() // small body (or header-only response): send as-is
	}
}
