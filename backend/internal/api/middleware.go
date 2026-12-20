package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"chalaoshi-backend/internal/store"
)

// requestTimeout caps total handler time. It is deliberately below the http.Server WriteTimeout
// (30s) so a stuck dependency yields a clean JSON 504 instead of a connection that silently dies.
const requestTimeout = 25 * time.Second

// trackWriter remembers whether the response has started, which is what decides whether the
// recovery middleware can still send a clean 500.
type trackWriter struct {
	http.ResponseWriter
	wrote bool
}

func (t *trackWriter) WriteHeader(code int) {
	if code >= 200 {
		t.wrote = true
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *trackWriter) Write(p []byte) (int, error) {
	t.wrote = true
	return t.ResponseWriter.Write(p)
}

func (t *trackWriter) Flush() {
	t.wrote = true
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (t *trackWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

func isAPIPath(p string) bool { return p == "/api" || strings.HasPrefix(p, "/api/") }

// recoverMiddleware turns a handler panic into the stable JSON 500 for /api (plain text elsewhere)
// instead of a dropped connection. If the response has already started it aborts the connection so
// the client sees a failure rather than a silently truncated body.
func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tw := &trackWriter{ResponseWriter: w}
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			log.Printf("[api] panic serving %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
			if tw.wrote {
				panic(http.ErrAbortHandler)
			}
			w.Header().Del("Content-Encoding")
			w.Header().Del("Content-Length")
			w.Header().Set("Cache-Control", "no-store")
			if isAPIPath(r.URL.Path) {
				s.writeError(w, http.StatusInternalServerError, "internal_error", "服务器内部错误")
				return
			}
			http.Error(w, "服务器内部错误", http.StatusInternalServerError)
		}()
		next.ServeHTTP(tw, r)
	})
}

// timeoutMiddleware bounds the request context. Everything downstream (DB, Redis, upstream) honours
// it, so a stalled dependency cannot pin a goroutine, a pool connection or a client forever.
func timeoutMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// classifyError maps an internal error to the stable client-facing error triple. Only
// store.ValidationError messages are user-safe; driver/SQL text is never echoed.
func classifyError(err error) (status int, code, msg string, logIt bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "timeout", "请求超时，请稍后重试", true
	case errors.Is(err, context.Canceled):
		return 499, "canceled", "请求已取消", false // client went away; nobody reads this
	default:
		return http.StatusInternalServerError, "internal_error", "服务器内部错误", true
	}
}

// writeMutationError reports a failed write. Validation messages from the store are user-facing
// (400, endpoint-specific code); anything else is logged and reported generically.
func (s *Server) writeMutationError(w http.ResponseWriter, code string, err error) {
	if store.IsValidation(err) {
		s.writeError(w, http.StatusBadRequest, code, err.Error())
		return
	}
	status, ecode, msg, logIt := classifyError(err)
	if logIt {
		log.Printf("[api] %s: %v", code, err)
	}
	s.writeError(w, status, ecode, msg)
}
