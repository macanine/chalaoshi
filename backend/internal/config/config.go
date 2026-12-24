package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                        string
	DatabaseURL                 string
	RedisAddr                   string
	RedisPassword               string
	RedisDB                     int
	WebBases                    []string
	APIBases                    []string
	FallbackBases               []string
	WorkerBases                 []string
	WorkerToken                 string
	UpstreamTimeout             time.Duration
	FailoverCooldown            time.Duration
	UpstreamDNSProviders        []string
	UpstreamDNSRefresh          time.Duration
	UpstreamDNSHealth           time.Duration
	UpstreamDNSTimeout          time.Duration
	UpstreamDNSFamily           string
	UpstreamDNSProviderCooldown time.Duration
	UpstreamPreferredIPs        []string
	UpstreamSyncEnable          bool
	SyncStaleAfter              time.Duration
	SyncWorkers                 int
	RateLimitReadPM             int
	RateLimitWritePM            int
	TurnstileSecret             string
	TurnstileSiteKey            string
	VoterSalt                   string
	CORSOrigin                  string
	StaticDir                   string
	SiteURL                     string
	SkillsDir                   string
	TrustProxy                  bool
	ZJUWriteOnly                bool
	ZJUExtraCIDRs               []string
	AllowLoopbackWrite          bool
	AdminPassword               string
}

func Load() Config {
	return Config{
		Port:                        envStr("PORT", "8080"),
		DatabaseURL:                 envStr("DATABASE_URL", "postgres://localhost:5432/chalaoshi?sslmode=disable"),
		RedisAddr:                   envStr("REDIS_ADDR", ""),
		RedisPassword:               envStr("REDIS_PASSWORD", ""),
		RedisDB:                     envInt("REDIS_DB", 0, 0, 15),
		WebBases:                    parseList(envStr("CHALAOSHI_WEB_BASE", "https://dahua309.uk,https://chalaoshi.de,https://c.1.2.0.c.f.f.0.7.0.0.6.2.ip6.arpa,https://chalaoshi.f.c.9.0.9.1.0.0.0.7.4.0.1.0.0.2.ip6.arpa")),
		APIBases:                    parseList(envStr("CHALAOSHI_API_BASE", "https://api.chalaoshi.de,https://api.dahua309.uk")),
		FallbackBases:               parseList(envStr("CHALAOSHI_FALLBACK", "")),
		WorkerBases:                 parseList(strings.TrimSpace(os.Getenv("CHALAOSHI_WORKER_BASE"))),
		WorkerToken:                 strings.TrimSpace(os.Getenv("CHALAOSHI_WORKER_TOKEN")),
		UpstreamTimeout:             time.Duration(envInt("CHALAOSHI_TIMEOUT_MS", 8000, 3000, 120000)) * time.Millisecond,
		FailoverCooldown:            time.Duration(envInt("FAILOVER_COOLDOWN_MS", 60000, 0, 3600000)) * time.Millisecond,
		UpstreamDNSProviders:        parseList(envStr("UPSTREAM_DNS_PROVIDERS", "https://dns.alidns.com/resolve,https://doh.pub/dns-query,https://cloudflare-dns.com/dns-query,https://dns.google/resolve")),
		UpstreamDNSRefresh:          time.Duration(envInt("UPSTREAM_DNS_REFRESH_MS", 300000, 30000, 3600000)) * time.Millisecond,
		UpstreamDNSHealth:           time.Duration(envInt("UPSTREAM_DNS_HEALTH_MS", 120000, 15000, 1800000)) * time.Millisecond,
		UpstreamDNSTimeout:          time.Duration(envInt("UPSTREAM_DNS_TIMEOUT_MS", 1800, 500, 15000)) * time.Millisecond,
		UpstreamDNSFamily:           envStr("UPSTREAM_DNS_FAMILY", "ipv4"),
		UpstreamDNSProviderCooldown: time.Duration(envInt("UPSTREAM_DNS_PROVIDER_COOLDOWN_MS", 120000, 5000, 3600000)) * time.Millisecond,
		UpstreamPreferredIPs:        parseList(envStr("UPSTREAM_PREFERRED_IPS", "104.16.1.1,104.16.80.1,104.17.0.1")),
		UpstreamSyncEnable:          envBool("UPSTREAM_SYNC_ENABLED", true),
		SyncStaleAfter:              time.Duration(envInt("SYNC_STALE_HOURS", 168, 1, 8760)) * time.Hour,
		SyncWorkers:                 envInt("SYNC_WORKERS", 4, 1, 32),
		RateLimitReadPM:             envInt("RATE_LIMIT_READ_PER_MIN", 180, 0, 10000),
		RateLimitWritePM:            envInt("RATE_LIMIT_WRITE_PER_MIN", 20, 0, 1000),
		TurnstileSecret:             strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),
		TurnstileSiteKey:            strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		VoterSalt:                   envStr("VOTER_HASH_SALT", "chalaoshi-local-dev-salt-change-in-prod"),
		CORSOrigin:                  envStr("CORS_ORIGIN", "*"),
		StaticDir:                   strings.TrimSpace(os.Getenv("STATIC_DIR")),
		SiteURL:                     strings.TrimRight(envStr("SITE_URL", ""), "/"),
		SkillsDir:                   envStr("SKILLS_DIR", "../public/skills"),
		TrustProxy:                  envBool("TRUST_PROXY", false),
		ZJUWriteOnly:                envBool("ZJU_IP_ONLY_WRITE", false),
		ZJUExtraCIDRs:               parseList(envStr("ZJU_ALLOWED_CIDRS", "")),
		AllowLoopbackWrite:          envBool("ALLOW_LOOPBACK_WRITE", false),
		AdminPassword:               envStr("ADMIN_PASSWORD", "chalaoshi-pro-ops"),
	}
}

func envStr(key, def string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	return v
}

func envInt(key string, def, min, max int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		return def
	}
	return n
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return def
	}
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

func parseList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimRight(strings.TrimSpace(p), "/")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
