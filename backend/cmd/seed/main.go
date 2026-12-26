package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"chalaoshi-backend/internal/config"
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/internal/upstream"
	"chalaoshi-backend/migrations"

	"github.com/jackc/pgx/v5/pgxpool"
)

// globalPacer enforces a smooth request rate across all workers and supports
// coordinated global backoff whenever upstream returns HTTP 429.
type globalPacer struct {
	interval    time.Duration
	mu          sync.Mutex
	nextAllowed time.Time
}

func newGlobalPacer(rps float64) *globalPacer {
	if rps <= 0 {
		rps = 4.0
	}
	return &globalPacer{
		interval: time.Duration(float64(time.Second) / rps),
	}
}

func (p *globalPacer) Wait(ctx context.Context) error {
	p.mu.Lock()
	now := time.Now()
	target := p.nextAllowed
	if target.Before(now) {
		target = now
	}
	p.nextAllowed = target.Add(p.interval)
	p.mu.Unlock()

	wait := time.Until(target)
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (p *globalPacer) Backoff(d time.Duration) {
	p.mu.Lock()
	until := time.Now().Add(d)
	if until.After(p.nextAllowed) {
		p.nextAllowed = until
	}
	p.mu.Unlock()
}

func main() {
	startTID := flag.Int64("start-tid", 1, "start teacher ID for full scan")
	endTID := flag.Int64("end-tid", 11200, "end teacher ID for full scan")
	workers := flag.Int("workers", 6, "concurrent crawler workers")
	rps := flag.Float64("rps", 5.0, "global max upstream requests per second (keeps 429 near zero)")
	skipCourses := flag.Bool("skip-courses", false, "skip Phase 2 course GPA crawl")
	retryErrors := flag.Bool("retry-errors", false, "only retry teachers with error checkpoints missing comments (ordered by comment count desc)")
	flag.Parse()

	cfg := config.Load()
	ctx := context.Background()

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("invalid DATABASE_URL: %v", err)
	}
	poolCfg.MaxConns = 24
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	db := store.New(pool)
	if err := db.Migrate(ctx, migrations.InitSQL); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	// cooldown=0 so a single 429 triggers coordinated backoff instead of circuit-breaking all workers
	up := upstream.NewClient(upstream.Options{
		WebBases:      cfg.WebBases,
		APIBases:      cfg.APIBases,
		FallbackBases: cfg.FallbackBases,
		WorkerBases:   cfg.WorkerBases,
		WorkerToken:   cfg.WorkerToken,
		Timeout:       15 * time.Second,
		Cooldown:      0,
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

	pacer := newGlobalPacer(*rps)
	started := time.Now()

	fetchDetailWithRetry := func(tid int64) (*upstream.TeacherDetail, error) {
		var lastErr error
		for attempt := 0; attempt < 5; attempt++ {
			if err := pacer.Wait(ctx); err != nil {
				return nil, err
			}
			d, err := up.TeacherDetail(ctx, tid)
			if err == nil {
				return d, nil
			}
			lastErr = err
			var uErr *upstream.UpstreamError
			if errors.As(err, &uErr) {
				if uErr.UpstreamStatus == 404 || uErr.Code == "teacher_not_found" {
					return nil, err
				}
				if uErr.UpstreamStatus == 429 {
					backoff := time.Duration(2<<attempt) * time.Second
					if backoff > 20*time.Second {
						backoff = 20 * time.Second
					}
					pacer.Backoff(backoff)
					continue
				}
			}
			time.Sleep(time.Duration(attempt+1) * time.Second)
		}
		return nil, lastErr
	}

	fetchCommentsWithRetry := func(tid int64) ([]upstream.Comment, error) {
		var lastErr error
		for attempt := 0; attempt < 5; attempt++ {
			if err := pacer.Wait(ctx); err != nil {
				return nil, err
			}
			c, err := up.Comments(ctx, tid, "time")
			if err == nil {
				return c, nil
			}
			lastErr = err
			var uErr *upstream.UpstreamError
			if errors.As(err, &uErr) {
				if uErr.UpstreamStatus == 404 {
					return nil, nil
				}
				if uErr.UpstreamStatus == 429 {
					backoff := time.Duration(2<<attempt) * time.Second
					if backoff > 20*time.Second {
						backoff = 20 * time.Second
					}
					pacer.Backoff(backoff)
					continue
				}
			}
			time.Sleep(time.Duration(attempt+1) * time.Second)
		}
		return nil, lastErr
	}

	var todo []int64
	if *retryErrors {
		rows, err := pool.Query(ctx, `
			SELECT t.tid
			FROM teachers t
			JOIN crawl_checkpoints cc ON cc.tid = t.tid
			WHERE cc.status = 'error'
			  AND t.upstream_comment_count > 0
			  AND NOT EXISTS (SELECT 1 FROM comments c WHERE c.tid = t.tid)
			ORDER BY t.upstream_comment_count DESC, t.tid ASC
		`)
		if err != nil {
			log.Fatalf("load error checkpoints: %v", err)
		}
		for rows.Next() {
			var tid int64
			if err := rows.Scan(&tid); err == nil {
				todo = append(todo, tid)
			}
		}
		rows.Close()
		log.Printf("[fullcrawl] Retry-errors mode: %d teachers with error checkpoints & missing comments | workers=%d rps=%.1f",
			len(todo), *workers, *rps)
	} else {
		doneTIDs, err := db.LoadCompletedCrawlTIDs(ctx)
		if err != nil {
			log.Fatalf("load checkpoints: %v", err)
		}

		todo = make([]int64, 0, *endTID-*startTID+1)
		for tid := *startTID; tid <= *endTID; tid++ {
			if !doneTIDs[tid] {
				todo = append(todo, tid)
			}
		}

		log.Printf("[fullcrawl] Phase 1: Teacher full scan [%d..%d] | already done: %d | remaining: %d | workers=%d rps=%.1f",
			*startTID, *endTID, len(doneTIDs), len(todo), *workers, *rps)
	}

	var (
		processed     atomic.Int64
		foundTeachers atomic.Int64
		notFoundCount atomic.Int64
		errCount      atomic.Int64
		savedComments atomic.Int64
	)

	jobs := make(chan int64, 128)
	var wg sync.WaitGroup
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for tid := range jobs {
				if *retryErrors {
					comments, cErr := fetchCommentsWithRetry(tid)
					if cErr != nil {
						var uErr *upstream.UpstreamError
						if errors.As(cErr, &uErr) && uErr.UpstreamStatus == 404 {
							db.MarkCommentsSynced(ctx, tid)
							db.MarkCrawlCheckpoint(ctx, tid, "ok")
							notFoundCount.Add(1)
						} else {
							errCount.Add(1)
						}
					} else {
						if len(comments) > 0 {
							if uErr := db.UpsertUpstreamComments(ctx, tid, comments); uErr == nil {
								savedComments.Add(int64(len(comments)))
								foundTeachers.Add(1)
								db.MarkCrawlCheckpoint(ctx, tid, "ok")
							} else {
								errCount.Add(1)
							}
						} else {
							db.MarkCommentsSynced(ctx, tid)
							db.MarkCrawlCheckpoint(ctx, tid, "ok")
						}
					}
				} else {
					detail, fetchErr := fetchDetailWithRetry(tid)
					if fetchErr != nil {
						var uErr *upstream.UpstreamError
						if errors.As(fetchErr, &uErr) && (uErr.UpstreamStatus == 404 || uErr.Code == "teacher_not_found") {
							db.MarkCrawlCheckpoint(ctx, tid, "not_found")
							notFoundCount.Add(1)
						} else {
							db.MarkCrawlCheckpoint(ctx, tid, "error")
							errCount.Add(1)
						}
					} else {
						if err := db.UpsertTeacherDetail(ctx, detail); err != nil {
							errCount.Add(1)
						} else {
							foundTeachers.Add(1)
							if detail.CommentCount > 0 {
								comments, cErr := fetchCommentsWithRetry(tid)
								if cErr == nil {
									if len(comments) > 0 {
										if uErr := db.UpsertUpstreamComments(ctx, tid, comments); uErr == nil {
											savedComments.Add(int64(len(comments)))
										}
									} else {
										db.MarkCommentsSynced(ctx, tid)
									}
									db.MarkCrawlCheckpoint(ctx, tid, "ok")
								} else {
									db.MarkCrawlCheckpoint(ctx, tid, "error")
									errCount.Add(1)
								}
							} else {
								db.MarkCommentsSynced(ctx, tid)
								db.MarkCrawlCheckpoint(ctx, tid, "ok")
							}
						}
					}
				}

				n := processed.Add(1)
				if n%50 == 0 || n == int64(len(todo)) {
					elapsed := time.Since(started).Round(time.Second)
					rate := float64(n) / time.Since(started).Seconds()
					log.Printf("[fullcrawl] Phase 1: %d/%d (%.1f%%) | found=%d 404=%d err=%d comments=%d | %.1f tid/s | elapsed=%s",
						n, len(todo), float64(n)*100/float64(max(1, len(todo))),
						foundTeachers.Load(), notFoundCount.Load(), errCount.Load(), savedComments.Load(),
						rate, elapsed)
				}
			}
		}()
	}

	for _, tid := range todo {
		jobs <- tid
	}
	close(jobs)
	wg.Wait()

	// Phase 2: Crawl GPA tables for ALL discovered unique courses
	if !*skipCourses {
		courses, err := db.ListUnsyncedCourseNames(ctx)
		if err != nil {
			log.Printf("[fullcrawl] list unsynced courses failed: %v", err)
		} else {
			log.Printf("[fullcrawl] Phase 2: Crawling GPA tables for %d unsynced courses...", len(courses))
			var cDone, cErrs atomic.Int64
			cJobs := make(chan string, 128)
			var cWg sync.WaitGroup
			for i := 0; i < *workers; i++ {
				cWg.Add(1)
				go func() {
					defer cWg.Done()
					for cname := range cJobs {
						var rows []upstream.GPARow
						var gErr error
						for attempt := 0; attempt < 5; attempt++ {
							if err := pacer.Wait(ctx); err != nil {
								break
							}
							rows, gErr = up.CourseGPA(ctx, cname)
							if gErr == nil {
								break
							}
							var uErr *upstream.UpstreamError
							if errors.As(gErr, &uErr) {
								if uErr.UpstreamStatus == 404 {
									break
								}
								if uErr.UpstreamStatus == 429 {
									pacer.Backoff(time.Duration(2<<attempt) * time.Second)
									continue
								}
							}
							time.Sleep(time.Duration(attempt+1) * time.Second)
						}
						if gErr == nil {
							_ = db.UpsertCourseGPARows(ctx, cname, rows)
						} else {
							cErrs.Add(1)
						}
						n := cDone.Add(1)
						if n%100 == 0 || n == int64(len(courses)) {
							log.Printf("[fullcrawl] Phase 2: courses %d/%d (%.1f%%) | err=%d",
								n, len(courses), float64(n)*100/float64(max(1, len(courses))), cErrs.Load())
						}
					}
				}()
			}
			for _, cname := range courses {
				cJobs <- cname
			}
			close(cJobs)
			cWg.Wait()
		}
	}

	linked, _ := db.LinkAllTeacherCourses(ctx)
	stats, _ := db.GetStats(ctx)
	log.Printf("[fullcrawl] COMPLETE in %s! Linked %d additional teacher-course rows.", time.Since(started).Round(time.Second), linked)
	log.Printf("[fullcrawl] Final Local DB Totals -> Teachers: %d | Courses: %d | Comments: %d | Ratings: %d",
		stats.Teachers, stats.Courses, stats.Comments, stats.Ratings)
}
