package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/config"
	"chalaoshi-backend/internal/security"
)

func TestCampusAccessAcrossNetworks(t *testing.T) {
	server := &Server{
		cfg:   config.Config{ZJUWriteOnly: true, VoterSalt: "test", RateLimitWritePM: 10},
		zjuIP: security.NewZJUAllowlist(nil, false), campusKey: []byte("fixture"),
		writeRL: cache.NewRateLimiter(20, time.Minute),
	}
	req := httptest.NewRequest("GET", "https://example.test/api/v2/config", nil)
	req.Header.Set("X-Client-FP", "0123456789abcdef")
	req.RemoteAddr = "210.32.10.5:1234"
	original := server.voterHash(req)
	recorder := httptest.NewRecorder()
	if !server.verifyCampus(recorder, req, server.zjuIP.Allows(security.ClientIP(req, false))) {
		t.Fatal("campus IP rejected")
	}
	cookie := recorder.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.MaxAge <= 0 || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("missing persistent cookie protections")
	}
	write := server.withWriteLimit(func(w http.ResponseWriter, r *http.Request) {
		if server.voterHash(r) != original {
			t.Error("anonymous identity changed")
		}
		w.WriteHeader(http.StatusAccepted)
	})
	check := func(expected int) {
		t.Helper()
		response := httptest.NewRecorder()
		write(response, req)
		if response.Code != expected {
			t.Fatalf("expected %d, got %d", expected, response.Code)
		}
	}
	req.RemoteAddr = "192.0.2.1:443"
	req.Header.Set("X-Forwarded-For", "210.32.10.5")
	check(403)
	req.AddCookie(cookie)
	check(202)
	req.Header.Set("X-Client-FP", "different-browser")
	check(403)
	req.Header.Set("X-Client-FP", "0123456789abcdef")
	req.Header.Set("Cookie", campusCookie+"="+cookie.Value+"x")
	check(403)
	payload := original + ":1"
	req.Header.Set("Cookie", campusCookie+"="+payload+"."+server.campusSignature(payload, req.Header.Get("X-Client-FP")))
	check(403)
}
