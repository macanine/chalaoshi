package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"chalaoshi-backend/internal/security"
)

const campusCookie = "cl_campus_v1"
const campusLifetime = 365 * 24 * time.Hour

func (s *Server) campusSignature(payload, fingerprint string) string {
	mac := hmac.New(sha256.New, s.campusKey)
	mac.Write([]byte("campus-v1:" + payload + ":" + fingerprint))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) campusCredential(r *http.Request) (string, int64) {
	cookie, err := r.Cookie(campusCookie)
	if err != nil || len(s.campusKey) == 0 {
		return "", 0
	}
	payload, signature, ok := strings.Cut(cookie.Value, ".")
	if !ok || !hmac.Equal([]byte(signature), []byte(s.campusSignature(payload, r.Header.Get("X-Client-FP")))) {
		return "", 0
	}
	voter, timestamp, ok := strings.Cut(payload, ":")
	expires, err := strconv.ParseInt(timestamp, 10, 64)
	if !ok || err != nil || expires <= time.Now().Unix() {
		return "", 0
	}
	return voter, expires
}

func (s *Server) verifyCampus(w http.ResponseWriter, r *http.Request, onCampus bool) bool {
	voter, expires := s.campusCredential(r)
	if voter == "" && !onCampus {
		return false
	}
	fp := r.Header.Get("X-Client-FP")
	if !s.cfg.ZJUWriteOnly || len(fp) < 16 || len(fp) > 128 || fp == "anon-session-fallback" || len(s.campusKey) == 0 {
		return onCampus
	}
	now := time.Now()
	if voter == "" {
		voter = security.VoterHash(r, s.cfg.VoterSalt, s.cfg.TrustProxy)
	} else if expires > now.Add(campusLifetime-30*24*time.Hour).Unix() {
		return true
	}
	expiry := now.Add(campusLifetime)
	payload := voter + ":" + strconv.FormatInt(expiry.Unix(), 10)
	http.SetCookie(w, &http.Cookie{
		Name: campusCookie, Value: payload + "." + s.campusSignature(payload, fp),
		Path: "/api", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || (s.cfg.TrustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")),
		MaxAge: int(campusLifetime.Seconds()), Expires: expiry,
	})
	return true
}
