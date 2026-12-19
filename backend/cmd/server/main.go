package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"chalaoshi-backend/internal/api"
	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/config"
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/internal/syncer"
	"chalaoshi-backend/internal/upstream"
	"chalaoshi-backend/migrations"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg := config.Load()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// High-concurrency PostgreSQL connection pool
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("invalid DATABASE_URL: %v", err)
	}
	poolCfg.MaxConns = 40
	poolCfg.MinConns = 4
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	db := store.New(pool)
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}
	if err := db.Migrate(ctx, migrations.InitSQL); err != nil {
		log.Fatalf("migrate postgres: %v", err)
	}
	if rep, err := db.BackfillNormalization(ctx); err != nil {
		log.Printf("[db] normalization backfill warning: %v", err)
	} else if rep.CoursesUpdated > 0 || rep.TeachersUpdated > 0 || rep.TeacherCoursesLink > 0 || rep.TeacherCoursesMerge > 0 || rep.RecentCoursesMerged != 0 {
		log.Printf("[db] normalization backfill: courses=%d teachers=%d linked_tc=%d merged_tc=%d merged_recent=%d",
			rep.CoursesUpdated, rep.TeachersUpdated, rep.TeacherCoursesLink, rep.TeacherCoursesMerge, rep.RecentCoursesMerged)
	}
	if merged, err := db.MergeDuplicateTeachers(ctx, store.ApprovedTeacherMerges); err != nil {
		log.Printf("[db] teacher merge warning: %v", err)
	} else if merged > 0 {
		log.Printf("[db] merged %d approved duplicate teacher pairs into teacher_aliases", merged)
	}
	log.Println("[db] PostgreSQL connected and schema verified")
	var campusKey string
	if err := pool.QueryRow(ctx, "SELECT secret FROM campus_signing_key WHERE singleton").Scan(&campusKey); err != nil {
		log.Fatalf("load campus signing key: %v", err)
	}

	// Optional Redis L2 cache
	var rdb *redis.Client
	if cfg.RedisAddr != "" {
		rdb = redis.NewClient(&redis.Options{
			Addr:     cfg.RedisAddr,
			Password: cfg.RedisPassword,
			DB:       cfg.RedisDB,
			PoolSize: 32,
		})
		if err := rdb.Ping(ctx).Err(); err != nil {
			log.Printf("[cache] Redis unreachable (%v), falling back to L1 in-memory cache", err)
			_ = rdb.Close()
			rdb = nil
		} else {
			log.Printf("[cache] Redis L2 connected at %s", cfg.RedisAddr)
			defer rdb.Close()
		}
	} else {
		log.Println("[cache] Running in high-speed L1 sharded memory cache mode (set REDIS_ADDR for L2)")
	}

	mc := cache.New(16384, rdb)
	up := upstream.NewClient(upstream.Options{
		WebBases:      cfg.WebBases,
		APIBases:      cfg.APIBases,
		FallbackBases: cfg.FallbackBases,
		WorkerBases:   cfg.WorkerBases,
		WorkerToken:   cfg.WorkerToken,
		Timeout:       cfg.UpstreamTimeout,
		Cooldown:      cfg.FailoverCooldown,
		DNS: upstream.DNSOptions{
			Providers:        cfg.UpstreamDNSProviders,
			Refresh:          cfg.UpstreamDNSRefresh,
			HealthInterval:   cfg.UpstreamDNSHealth,
			Timeout:          cfg.UpstreamDNSTimeout,
			Family:           cfg.UpstreamDNSFamily,
			PreferredIPs:     cfg.UpstreamPreferredIPs,
			ProviderCooldown: cfg.UpstreamDNSProviderCooldown,
		},
	})
	defer up.Close()
	syn := syncer.New(up, db, mc, cfg.UpstreamSyncEnable, cfg.SyncStaleAfter, cfg.SyncWorkers)
	defer syn.Close()

	srv := api.NewServer(cfg, db, mc, up, syn, campusKey)
	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	go func() {
		log.Printf("[server] Chalaoshi Go API listening on http://0.0.0.0:%s", cfg.Port)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("[server] Shutting down gracefully...")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	_ = httpSrv.Shutdown(shutCtx)
}
