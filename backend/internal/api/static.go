package api

import (
	"bytes"
	"compress/gzip"
	"errors"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Files larger than this (or beyond maxStaticEntries) are served straight from disk.
	maxStaticFileBytes = 4 << 20
	maxStaticEntries   = 512
	// index.html is re-stat'ed at most this often; a changed mtime/size triggers a reload.
	indexRecheck = time.Second
)

// extraTypes pins the types the OS mime tables (and Go's tiny builtin table) often lack, since
// the static responses are sent with nosniff.
var extraTypes = map[string]string{
	".webmanifest": "application/manifest+json",
	".map":         "application/json",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".ico":         "image/x-icon",
	".txt":         "text/plain; charset=utf-8",
}

// indexFile keeps index.html in memory and reloads it when its mtime/size changes, so page
// requests never read the disk. If the file disappears mid-deploy the last good copy keeps
// serving.
type indexFile struct {
	path string

	mu      sync.Mutex
	data    []byte
	modTime time.Time
	size    int64
	checked time.Time
}

func newIndexFile(p string) *indexFile { return &indexFile{path: p} }

// get returns the shared template bytes; callers must treat them as read-only (bytes.Replace
// returns a copy, which is how servePage uses it).
func (f *indexFile) get() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	if f.data != nil && now.Sub(f.checked) < indexRecheck {
		return f.data, nil
	}
	f.checked = now
	info, err := os.Stat(f.path)
	if err != nil || info.IsDir() {
		if f.data != nil {
			return f.data, nil
		}
		if err == nil {
			err = errors.New("index.html is a directory")
		}
		return nil, err
	}
	if f.data != nil && info.ModTime().Equal(f.modTime) && info.Size() == f.size {
		return f.data, nil
	}
	data, err := os.ReadFile(f.path)
	if err != nil {
		if f.data != nil {
			return f.data, nil
		}
		return nil, err
	}
	f.data, f.modTime, f.size = data, info.ModTime(), info.Size()
	return f.data, nil
}

// staticFile is one cached static asset plus its (optional) gzip variant.
type staticFile struct {
	modTime time.Time
	size    int64
	ctype   string
	etag    string
	raw     []byte
	gz      []byte // nil when not compressible or not worth it
}

// staticCache holds small static files (the SPA bundle is a few MB at most) in memory with a
// pre-computed gzip variant, so assets cost neither a disk read nor per-request compression.
type staticCache struct {
	mu    sync.RWMutex
	files map[string]*staticFile
}

func newStaticCache() *staticCache { return &staticCache{files: make(map[string]*staticFile)} }

func (c *staticCache) load(urlPath, fullPath string, info os.FileInfo) *staticFile {
	c.mu.RLock()
	sf := c.files[urlPath]
	c.mu.RUnlock()
	if sf != nil && sf.size == info.Size() && sf.modTime.Equal(info.ModTime()) {
		return sf
	}
	if info.Size() > maxStaticFileBytes {
		return nil
	}
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(fullPath))
	ctype := extraTypes[ext]
	if ctype == "" {
		ctype = mime.TypeByExtension(ext) // may depend on the host's mime tables (minimal images ship none)
	}
	if ctype == "" {
		ctype = http.DetectContentType(raw)
	}
	sf = &staticFile{
		modTime: info.ModTime(),
		size:    int64(len(raw)),
		ctype:   ctype,
		etag:    `"` + strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" + strconv.Itoa(len(raw)) + `"`,
		raw:     raw,
	}
	if len(raw) >= gzipMinSize && compressibleType(ctype) {
		var buf bytes.Buffer
		if zw, zErr := gzip.NewWriterLevel(&buf, gzip.BestCompression); zErr == nil {
			_, _ = zw.Write(raw)
			if zw.Close() == nil && buf.Len() < len(raw)*9/10 {
				sf.gz = buf.Bytes()
			}
		}
	}
	c.mu.Lock()
	if _, exists := c.files[urlPath]; exists || len(c.files) < maxStaticEntries {
		c.files[urlPath] = sf
	}
	c.mu.Unlock()
	return sf
}

// staticCacheControl returns the Cache-Control for a static URL path.
//
//   - /assets/* is content-hashed by Vite: cache for a year, immutable.
//   - HTML must always revalidate so a deploy is picked up immediately.
//   - other images/fonts are stable enough for a week; everything else (manifest, sw, robots)
//     revalidates (cheap 304 via Last-Modified/ETag).
func staticCacheControl(clean string) string {
	switch {
	case strings.HasPrefix(clean, "/assets/"):
		return "public, max-age=31536000, immutable"
	case strings.HasSuffix(clean, ".html"):
		return "no-cache"
	}
	switch strings.ToLower(path.Ext(clean)) {
	case ".png", ".ico", ".svg", ".jpg", ".jpeg", ".webp", ".avif", ".gif", ".woff", ".woff2":
		return "public, max-age=604800"
	}
	return "no-cache"
}

func (c *staticCache) serve(w http.ResponseWriter, r *http.Request, urlPath string, sf *staticFile) {
	h := w.Header()
	h.Set("Content-Type", sf.ctype)
	h.Set("Cache-Control", staticCacheControl(urlPath))
	h.Set("X-Content-Type-Options", "nosniff")
	body, etag := sf.raw, sf.etag
	if sf.gz != nil && acceptsGzip(r) && r.Header.Get("Range") == "" {
		h.Set("Content-Encoding", "gzip")
		body, etag = sf.gz, strings.TrimSuffix(sf.etag, `"`)+`-gz"`
	}
	h.Set("ETag", etag)
	ensureVaryAcceptEncoding(h)
	http.ServeContent(w, r, "", sf.modTime, bytes.NewReader(body))
}

func ensureVaryAcceptEncoding(h http.Header) {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

func notFoundAsset(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	// Never let a CDN cache a 404 for a hashed asset: during a rolling deploy the file may appear a
	// few seconds later, and a cached 404 would keep breaking lazy chunk imports.
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("asset not found\n"))
}

// spaHandler serves the built SPA: real files from staticDir (cached, pre-compressed), a plain
// 404 for missing /assets/* (never the HTML shell, which would break dynamic imports with a MIME
// error after a deploy) and index.html + SEO/boot injection for every other route.
func (s *Server) spaHandler(staticDir string) http.Handler {
	absRoot, err := filepath.Abs(staticDir)
	if err != nil {
		absRoot = staticDir
	}
	fs := http.FileServer(http.Dir(absRoot))
	files := newStaticCache()
	index := newIndexFile(filepath.Join(absRoot, "index.html"))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		target := filepath.Join(absRoot, filepath.FromSlash(clean))
		if rel, relErr := filepath.Rel(absRoot, target); relErr == nil && !strings.HasPrefix(rel, "..") {
			if info, statErr := os.Stat(target); statErr == nil && !info.IsDir() {
				if clean != "/index.html" {
					if sf := files.load(clean, target, info); sf != nil {
						files.serve(w, r, clean, sf)
						return
					}
				}
				w.Header().Set("Cache-Control", staticCacheControl(clean))
				fs.ServeHTTP(w, r)
				return
			}
		}
		if clean == "/assets" || strings.HasPrefix(clean, "/assets/") {
			notFoundAsset(w)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		s.servePage(w, r, index)
	})
}
