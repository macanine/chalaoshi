package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/config"
)

const testIndex = `<!doctype html><html><head><meta name="page-head" /></head><body><div id="root"></div><!--chalaoshi-boot--></body></html>`

func newStaticTestServer(t *testing.T) (*Server, string, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", testIndex)
	write("assets/app-abc123.js", strings.Repeat("export const x = 1;\n", 400)) // compressible, > 1 KiB
	write("assets/tiny-1.js", "x")
	write("icon.png", "\x89PNG\r\n\x1a\n"+strings.Repeat("a", 2000))
	s := &Server{cfg: config.Config{StaticDir: dir}, cache: cache.New(256, nil)}
	return s, dir, s.recoverMiddleware(gzipMiddleware(s.spaHandler(dir)))
}

func do(h http.Handler, method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMissingAssetIs404NotSPA(t *testing.T) {
	_, _, h := newStaticTestServer(t)
	for _, p := range []string{"/assets/missing-deadbeef.js", "/assets/chunks/nope.css", "/assets/"} {
		rec := do(h, "GET", p, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); strings.Contains(ct, "html") {
			t.Fatalf("%s: Content-Type %q must not be HTML", p, ct)
		}
		if strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("%s: SPA shell leaked into a missing-asset response", p)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("%s: Cache-Control %q, want no-store", p, cc)
		}
	}
}

func TestHashedAssetHeadersAndGzip(t *testing.T) {
	_, _, h := newStaticTestServer(t)

	plain := do(h, "GET", "/assets/app-abc123.js", nil)
	if plain.Code != 200 {
		t.Fatalf("status %d", plain.Code)
	}
	if cc := plain.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if plain.Header().Get("Content-Encoding") != "" {
		t.Fatal("identity request must not be compressed")
	}
	if !strings.Contains(plain.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("Vary = %q", plain.Header().Get("Vary"))
	}
	if ct := plain.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("Content-Type = %q", ct)
	}

	gz := do(h, "GET", "/assets/app-abc123.js", map[string]string{"Accept-Encoding": "gzip, br"})
	if gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip, got %q", gz.Header().Get("Content-Encoding"))
	}
	if gz.Body.Len() >= plain.Body.Len() {
		t.Fatalf("gzip body %d not smaller than %d", gz.Body.Len(), plain.Body.Len())
	}
	zr, err := gzip.NewReader(gz.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if !bytes.Equal(got, plain.Body.Bytes()) {
		t.Fatal("gzip body does not decode to the identity body")
	}
	if gz.Header().Get("ETag") == plain.Header().Get("ETag") {
		t.Fatal("gzip and identity variants must not share an ETag")
	}

	// Conditional request revalidates to 304.
	nm := do(h, "GET", "/assets/app-abc123.js", map[string]string{"If-None-Match": plain.Header().Get("ETag")})
	if nm.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match status %d, want 304", nm.Code)
	}

	// Tiny files are never compressed.
	tiny := do(h, "GET", "/assets/tiny-1.js", map[string]string{"Accept-Encoding": "gzip"})
	if tiny.Header().Get("Content-Encoding") != "" {
		t.Fatal("tiny asset must not be compressed")
	}
	// Already-compressed formats are not recompressed.
	img := do(h, "GET", "/icon.png", map[string]string{"Accept-Encoding": "gzip"})
	if img.Header().Get("Content-Encoding") != "" {
		t.Fatal("png must not be gzipped")
	}
	if cc := img.Header().Get("Cache-Control"); cc != "public, max-age=604800" {
		t.Fatalf("icon Cache-Control = %q", cc)
	}
}

func TestStaticRejectsWritesAndTraversal(t *testing.T) {
	_, dir, h := newStaticTestServer(t)
	if rec := do(h, "POST", "/assets/app-abc123.js", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status %d, want 405", rec.Code)
	}
	secret := filepath.Join(filepath.Dir(dir), "secret.txt")
	_ = os.WriteFile(secret, []byte("top secret"), 0o644)
	for _, p := range []string{"/../secret.txt", "/assets/../../secret.txt", "/%2e%2e/secret.txt"} {
		rec := do(h, "GET", p, nil)
		if strings.Contains(rec.Body.String(), "top secret") {
			t.Fatalf("%s leaked a file outside the static root", p)
		}
	}
}

func TestIndexPageNoCacheAndHotReload(t *testing.T) {
	_, _, h := newStaticTestServer(t)
	rec := do(h, "GET", "/docs", nil)
	if rec.Code != 200 {
		t.Fatalf("/docs status %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("HTML Cache-Control = %q, want no-cache", cc)
	}
	if !strings.Contains(rec.Body.String(), "<title>") || !strings.Contains(rec.Body.String(), `class="container ssr-fallback"`) {
		t.Fatal("SEO head / SSR fallback not injected")
	}

	// Unknown route -> 404 status but still the SPA shell for humans.
	nf := do(h, "GET", "/no-such-page", nil)
	if nf.Code != http.StatusNotFound || !strings.Contains(nf.Body.String(), `id="root"`) {
		t.Fatalf("unknown route: %d", nf.Code)
	}
}

func TestIndexFileReloadsOnChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "index.html")
	if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newIndexFile(p)
	got, err := f.get()
	if err != nil || string(got) != "v1" {
		t.Fatalf("first read = %q, %v", got, err)
	}
	// Within the recheck window the cached copy is served without touching the disk.
	_ = os.WriteFile(p, []byte("v2-longer"), 0o644)
	if got, _ := f.get(); string(got) != "v1" {
		t.Fatalf("expected cached v1 inside recheck window, got %q", got)
	}
	f.checked = time.Now().Add(-2 * indexRecheck)
	if got, _ := f.get(); string(got) != "v2-longer" {
		t.Fatalf("expected reload after mtime/size change, got %q", got)
	}
	// File vanishing mid-deploy keeps serving the last good copy.
	_ = os.Remove(p)
	f.checked = time.Now().Add(-2 * indexRecheck)
	if got, err := f.get(); err != nil || string(got) != "v2-longer" {
		t.Fatalf("expected last good copy, got %q, %v", got, err)
	}
	if _, err := newIndexFile(filepath.Join(dir, "absent.html")).get(); err == nil {
		t.Fatal("missing index with no cached copy must error")
	}
}
