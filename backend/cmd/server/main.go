package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"chalaoshi-backend/internal/api"
	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/config"
	"chalaoshi-backend/internal/search"
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/internal/syncer"
	"chalaoshi-backend/internal/upstream"
	"chalaoshi-backend/migrations"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	// Deferred first so it runs last, after every cleanup: a failed listener must still exit
	// non-zero (systemd Restart=on-failure, container orchestrators).
	exitCode := 0
	defer func() {
		if exitCode != 0 {
			os.Exit(exitCode)
		}
	}()
	cfg := config.Load()

	// Startup steps get their own budgets: a slow backfill must not eat the time needed to connect
	// or to load the campus signing key (which used to turn a slow start into a fatal one).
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
	poolCfg.MaxConnLifetimeJitter = 5 * time.Minute // avoid all connections recycling at once
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second
	poolCfg.ConnConfig.ConnectTimeout = 5 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	db := store.New(pool)
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}
	for i, sqlText := range migrations.All() {
		if err := db.Migrate(ctx, sqlText); err != nil {
			log.Fatalf("migrate postgres (step %d): %v", i+1, err)
		}
	}
	maintCtx, maintCancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer maintCancel()
	if merged, err := db.MergeDuplicateTeachers(maintCtx, store.ApprovedTeacherMerges); err != nil {
		log.Printf("[db] teacher merge warning: %v", err)
	} else if merged > 0 {
		log.Printf("[db] merged %d approved duplicate teacher pairs into teacher_aliases", merged)
	}
	if rep, err := db.BackfillNormalization(maintCtx); err != nil {
		log.Printf("[db] normalization backfill warning: %v", err)
	} else if rep.CoursesUpdated > 0 || rep.TeachersUpdated > 0 || rep.TeacherCoursesLink > 0 || rep.TeacherCoursesMerge > 0 || rep.RecentCoursesMerged != 0 {
		log.Printf("[db] normalization backfill: courses=%d teachers=%d linked_tc=%d merged_tc=%d merged_recent=%d",
			rep.CoursesUpdated, rep.TeachersUpdated, rep.TeacherCoursesLink, rep.TeacherCoursesMerge, rep.RecentCoursesMerged)
	}
	log.Println("[db] PostgreSQL connected and schema verified")
	var campusKey string
	keyCtx, keyCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer keyCancel()
	if err := pool.QueryRow(keyCtx, "SELECT secret FROM campus_signing_key WHERE singleton").Scan(&campusKey); err != nil {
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
			// L2 is an accelerator, never a dependency: fail fast instead of stalling requests.
			DialTimeout:  time.Second,
			ReadTimeout:  500 * time.Millisecond,
			WriteTimeout: 500 * time.Millisecond,
			PoolTimeout:  500 * time.Millisecond,
			MaxRetries:   1,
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

	eng := search.New(db)
	syn.SetOnMutate(eng.MarkDirty)
	if err := eng.RefreshNow(ctx); err != nil {
		log.Printf("[search] initial snapshot warning (will retry in background): %v", err)
		eng.MarkDirty()
	}
	eng.Start(5 * time.Minute)
	defer eng.Close()

	srv := api.NewServer(cfg, db, mc, eng, up, syn, campusKey)
	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    64 << 10, // default is 1 MiB; real requests (cookies + proxy headers) are far smaller
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("[server] Chalaoshi Go API listening on http://0.0.0.0:%s", cfg.Port)
		serveErr <- httpSrv.ListenAndServe()
	}()

	stop, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()
	select {
	case err := <-serveErr:
		// Listener failed (e.g. port in use). Return through the deferred cleanups below.
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[server] http server error: %v", err)
			exitCode = 1
			return
		}
	case <-stop.Done():
	}
	log.Println("[server] Shutting down gracefully...")
	// Stop accepting, let in-flight requests finish; only then do the deferred closers (syncer,
	// upstream, redis, pool) run, so no handler ever races a closed dependency.
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutCancel()
	if err := httpSrv.Shutdown(shutCtx); err != nil {
		log.Printf("[server] graceful shutdown incomplete: %v", err)
		_ = httpSrv.Close()
	}
}
