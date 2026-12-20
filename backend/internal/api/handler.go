package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/config"
	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/internal/syncer"
	"chalaoshi-backend/internal/upstream"
)

type Server struct {
	cfg       config.Config
	db        *store.Store
	cache     *cache.MultiCache
	up        *upstream.Client
	syncer    *syncer.Syncer
	turnstile *security.TurnstileVerifier
	zjuIP     *security.IPAllowlist
	campusKey []byte
	channel   *security.ChannelGuard
	readRL    *cache.RateLimiter
	writeRL   *cache.RateLimiter
	eventCh   chan telemetryEvent
	bgSem     chan struct{}
	startedAt time.Time
}

func NewServer(
	cfg config.Config,
	db *store.Store,
	mc *cache.MultiCache,
	up *upstream.Client,
	syn *syncer.Syncer,
	campusKey string,
) *Server {
	s := &Server{
		cfg:       cfg,
		db:        db,
		cache:     mc,
		up:        up,
		syncer:    syn,
		turnstile: security.NewTurnstileVerifier(cfg.TurnstileSecret),
		zjuIP:     security.NewZJUAllowlist(cfg.ZJUExtraCIDRs, cfg.AllowLoopbackWrite),
		campusKey: []byte(campusKey),
		channel:   security.NewChannelGuard(cfg.VoterSalt),
		readRL:    cache.NewRateLimiter(50000, time.Minute),
		writeRL:   cache.NewRateLimiter(20000, time.Minute),
		eventCh:   make(chan telemetryEvent, 2048),
		bgSem:     make(chan struct{}, 32),
		startedAt: time.Now(),
	}
	s.startTelemetryWorker()
	return s
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// --- V1 Compatible Endpoints ---
	mux.HandleFunc("GET /api", s.handleAPIIndex)
	mux.HandleFunc("GET /api/search", s.withReadLimit(s.handleV1Search))
	mux.HandleFunc("GET /api/teacher/{tid}", s.withReadLimit(s.handleV1Teacher))
	mux.HandleFunc("GET /api/comments/{tid}", s.withReadLimit(s.handleV1Comments))
	mux.HandleFunc("GET /api/gpa", s.withReadLimit(s.handleV1GPA))
	mux.HandleFunc("GET /api/recent", s.withReadLimit(s.handleRecent))
	mux.HandleFunc("GET /api/health", s.withReadLimit(s.handleHealth))

	// --- V2 Enhanced Read Endpoints ---
	mux.HandleFunc("GET /api/v2/config", s.withReadLimit(s.handleV2Config))
	mux.HandleFunc("GET /api/v2/announcements", s.withReadLimit(s.handleV2Announcements))
	mux.HandleFunc("GET /api/v2/discover", s.withReadLimit(s.handleV2Discover))
	mux.HandleFunc("GET /api/v2/suggest", s.withReadLimit(s.handleV2Suggest))
	mux.HandleFunc("GET /api/v2/teachers", s.withReadLimit(s.handleV2ListTeachers))
	mux.HandleFunc("GET /api/v2/teachers/{tid}", s.withReadLimit(s.handleV2TeacherDetail))
	mux.HandleFunc("GET /api/v2/teachers/{tid}/comments", s.withReadLimit(s.handleV2Comments))
	mux.HandleFunc("GET /api/v2/courses", s.withReadLimit(s.handleV2ListCourses))
	mux.HandleFunc("GET /api/v2/courses/{name}", s.withReadLimit(s.handleV2CourseDetail))
	mux.HandleFunc("GET /api/v2/compare", s.withReadLimit(s.handleV2Compare))

	// --- On-Demand Upstream Sync (Read-Rate-Limited) ---
	mux.HandleFunc("POST /api/v2/teachers/{tid}/sync", s.withReadLimit(s.handleV2SyncTeacher))
	mux.HandleFunc("POST /api/v2/courses/{name}/sync", s.withReadLimit(s.handleV2SyncCourse))

	// --- Internal Encrypted Write Channel (Not Exposed as Public API) ---
	mux.HandleFunc("GET /api/_i/boot", s.withReadLimit(s.handleInternalBoot))
	mux.HandleFunc("POST /api/_i/dispatch", s.withWriteLimit(s.handleInternalDispatch))

	// --- Hidden Admin Operations Console API (Cookie-Signed Session Required) ---
	mux.HandleFunc("POST /api/_ops/login", s.handleAdminLogin)
	mux.HandleFunc("POST /api/_ops/logout", s.handleAdminLogout)
	mux.HandleFunc("GET /api/_ops/me", s.handleAdminMe)
	mux.HandleFunc("GET /api/_ops/overview", s.withAdminAuth(s.handleAdminOverview))
	mux.HandleFunc("POST /api/_ops/cache/flush", s.withAdminAuth(s.handleAdminCacheFlush))
	mux.HandleFunc("GET /api/_ops/submissions", s.withAdminAuth(s.handleAdminListSubmissions))
	mux.HandleFunc("POST /api/_ops/submissions/{id}/approve", s.withAdminAuth(s.handleAdminApproveSubmission))
	mux.HandleFunc("POST /api/_ops/submissions/{id}/reject", s.withAdminAuth(s.handleAdminRejectSubmission))
	mux.HandleFunc("GET /api/_ops/teachers", s.withAdminAuth(s.handleAdminListTeachers))
	mux.HandleFunc("POST /api/_ops/teachers", s.withAdminAuth(s.handleAdminCreateTeacher))
	mux.HandleFunc("POST /api/_ops/teachers/{tid}", s.withAdminAuth(s.handleAdminUpdateTeacher))
	mux.HandleFunc("DELETE /api/_ops/teachers/{tid}", s.withAdminAuth(s.handleAdminDeleteTeacher))
	mux.HandleFunc("GET /api/_ops/comments", s.withAdminAuth(s.handleAdminListComments))
	mux.HandleFunc("POST /api/_ops/comments/{id}/status", s.withAdminAuth(s.handleAdminSetCommentStatus))
	mux.HandleFunc("DELETE /api/_ops/comments/{id}", s.withAdminAuth(s.handleAdminDeleteComment))
	mux.HandleFunc("GET /api/_ops/courses", s.withAdminAuth(s.handleAdminListCourses))
	mux.HandleFunc("POST /api/_ops/courses", s.withAdminAuth(s.handleAdminCreateCourse))
	mux.HandleFunc("DELETE /api/_ops/courses/{id}", s.withAdminAuth(s.handleAdminDeleteCourse))
	mux.HandleFunc("GET /api/_ops/announcements", s.withAdminAuth(s.handleAdminListAnnouncements))
	mux.HandleFunc("POST /api/_ops/announcements", s.withAdminAuth(s.handleAdminCreateAnnouncement))
	mux.HandleFunc("POST /api/_ops/announcements/{id}", s.withAdminAuth(s.handleAdminUpdateAnnouncement))
	mux.HandleFunc("DELETE /api/_ops/announcements/{id}", s.withAdminAuth(s.handleAdminDeleteAnnouncement))

	// Catch-all for unknown /api/*
	mux.HandleFunc("/api/", s.withReadLimit(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, http.StatusNotFound, "not_found", "未找到该 API 端点")
	}))

	// Skills static directory (preserve course-schedule-planner skill)
	if s.cfg.SkillsDir != "" {
		if st, err := os.Stat(s.cfg.SkillsDir); err == nil && st.IsDir() {
			mux.Handle("/skills/", http.StripPrefix("/skills/", http.FileServer(http.Dir(s.cfg.SkillsDir))))
		}
	}

	// Optional SPA static serving (single-binary deployment)
	if s.cfg.StaticDir != "" {
		mux.HandleFunc("GET /robots.txt", s.robots)
		mux.HandleFunc("GET /sitemap.xml", s.withReadLimit(s.sitemap))
		mux.Handle("/", s.spaHandler(s.cfg.StaticDir))
	}

	// recover (outermost, so even a panic in CORS/timeout/gzip is a clean 500) -> CORS -> request
	// deadline -> gzip -> routes.
	return s.recoverMiddleware(s.corsMiddleware(timeoutMiddleware(gzipMiddleware(mux))))
}

// background runs fn on a short-lived goroutine with its own 2s deadline, for best-effort
// bookkeeping (view counters, "recent" lists) that must not delay or fail the response. Work is
// dropped when too many such jobs are already in flight, so a slow database cannot make the
// process accumulate unbounded goroutines.
func (s *Server) background(fn func(ctx context.Context)) {
	select {
	case s.bgSem <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-s.bgSem }()
		defer func() { _ = recover() }()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		fn(ctx)
	}()
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", s.cfg.CORSOrigin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, X-Client-FP, X-Turnstile-Token")
		w.Header().Set("Access-Control-Max-Age", "86400")
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/skills/") {
			w.Header().Set("X-Robots-Tag", "noindex, nosnippet")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withReadLimit(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := security.ClientIP(r, s.cfg.TrustProxy)
		if ok, retry := s.readRL.Allow("r:"+ip, s.cfg.RateLimitReadPM); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			s.writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":      fmt.Sprintf("请求过于频繁，请在 %d 秒后重试", retry),
				"code":       "rate_limited",
				"retryAfter": retry,
			})
			return
		}
		h(w, r)
	}
}

func (s *Server) withWriteLimit(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := security.ClientIP(r, s.cfg.TrustProxy)
		if s.cfg.ZJUWriteOnly && !s.verifyCampus(w, r, s.zjuIP.Allows(ip)) {
			s.writeJSON(w, http.StatusForbidden, map[string]any{
				"error":    "请先连接浙大校园网或 ZJU VPN 完成一次认证，之后本浏览器可在校外提交。",
				"code":     "zju_campus_ip_required",
				"clientIp": ip,
			})
			return
		}
		fp := strings.TrimSpace(r.Header.Get("X-Client-FP"))
		key := "w:" + ip
		if fp != "" {
			if len(fp) > 64 {
				fp = fp[:64]
			}
			key += ":" + fp
		}
		if ok, retry := s.writeRL.Allow(key, s.cfg.RateLimitWritePM); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			s.writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":      fmt.Sprintf("提交过于频繁，请在 %d 秒后重试", retry),
				"code":       "rate_limited",
				"retryAfter": retry,
			})
			return
		}
		h(w, r)
	}
}

func (s *Server) verifyTurnstile(r *http.Request, bodyToken string) (bool, string) {
	if !s.turnstile.Enabled() {
		return true, ""
	}
	token := strings.TrimSpace(bodyToken)
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-Turnstile-Token"))
	}
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	return s.turnstile.Verify(r.Context(), token, ip)
}

func (s *Server) voterHash(r *http.Request) string {
	if voter, _ := s.campusCredential(r); voter != "" {
		return voter
	}
	return security.VoterHash(r, s.cfg.VoterSalt, s.cfg.TrustProxy)
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) writeError(w http.ResponseWriter, status int, code, msg string) {
	s.writeJSON(w, status, map[string]any{
		"error": msg,
		"code":  code,
	})
}

func (s *Server) handleUpstreamError(w http.ResponseWriter, err error) {
	var uErr *upstream.UpstreamError
	if errors.As(err, &uErr) {
		status := http.StatusBadGateway
		if uErr.Code == "teacher_not_found" || uErr.UpstreamStatus == 404 {
			status = http.StatusNotFound
		}
		resp := map[string]any{
			"error": uErr.Message,
			"code":  uErr.Code,
		}
		if uErr.UpstreamStatus != 0 {
			resp["upstreamStatus"] = uErr.UpstreamStatus
		}
		if len(uErr.Attempts) > 0 {
			resp["upstreamAttempts"] = uErr.Attempts
		}
		s.writeJSON(w, status, resp)
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "not_found", "未找到对应记录")
		return
	}
	status, code, msg, logIt := classifyError(err)
	if logIt {
		log.Printf("[api] request failed: %v", err)
	}
	s.writeError(w, status, code, msg)
}

// --- V1 Endpoints (100% Backward Compatible) ---

func (s *Server) handleAPIIndex(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"name":    "chalaoshi-pro-api",
		"brand":   "查老师 Pro",
		"version": "2.0",
		"endpoints": []map[string]string{
			{"method": "GET", "path": "/api/search?q=<名字或拼音>", "returns": "教师候选列表: tid / 姓名 / 学院 / 评分"},
			{"method": "GET", "path": "/api/teacher/<tid>", "returns": "老师详情: 评分 / 打分人数 / 点名率 / 课程绩点 / 评论数"},
			{"method": "GET", "path": "/api/comments/<tid>?sort=time|rate&limit=20&offset=0", "returns": "评论列表(带 total)"},
			{"method": "GET", "path": "/api/gpa?course=<课程名>", "returns": "该课全体任课老师的平均绩点±标准差与人数"},
			{"method": "GET", "path": "/api/recent", "returns": "全站最近成功访问的老师与课程"},
			{"method": "GET", "path": "/api/health", "returns": "服务健康状态"},
			{"method": "GET", "path": "/api/v2/suggest?q=<关键词>", "returns": "融合联想: 老师+课程+学院"},
			{"method": "GET", "path": "/api/v2/discover", "returns": "首页发现流"},
			{"method": "GET", "path": "/api/v2/courses/<课程名>", "returns": "关联老师详情的课程绩点排行"},
			{"method": "GET", "path": "/api/v2/announcements", "returns": "全站最新通知列表"},
		},
	})
}

func (s *Server) handleV1Search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		s.writeError(w, http.StatusBadRequest, "missing_param", "缺少参数 q")
		return
	}
	if len([]rune(q)) > 40 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "搜索关键词过长")
		return
	}

	teachers, err := s.searchTeachersLocalFirst(r.Context(), q)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.recordEvent(r, "search", q, q)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"query":    q,
		"teachers": store.NonNilTeacherHits(teachers),
	})
}

func (s *Server) searchTeachersLocalFirst(ctx context.Context, q string) ([]store.TeacherHit, error) {
	cacheKey := "search:" + strings.ToLower(q)
	return cache.GetOrLoad(ctx, s.cache, cacheKey, 45*time.Second, 5*time.Minute, func(ctx context.Context) ([]store.TeacherHit, error) {
		localHits, err := s.db.SearchTeachers(ctx, store.SearchFilter{Query: q, Limit: 40})
		if err != nil {
			return nil, err
		}
		if len(localHits) > 0 {
			return localHits, nil
		}
		// Cold miss in local DB -> fallback to upstream search and persist hits
		if s.syncer.Enabled() {
			if _, upErr := s.syncer.SyncSearchNow(ctx, q); upErr == nil {
				return s.db.SearchTeachers(ctx, store.SearchFilter{Query: q, Limit: 40})
			} else if len(localHits) == 0 {
				return nil, upErr
			}
		}
		return localHits, nil
	})
}

func (s *Server) loadTeacherLocalFirst(ctx context.Context, tid int64, viewerHash string) (*store.TeacherDetailV2, error) {
	detail, err := s.db.GetTeacherDetail(ctx, tid, viewerHash)
	if err == nil {
		if (!detail.DetailSynced && tid < 1000000) || s.syncer.IsStale(detail.LastSyncedAt) {
			// Local-first: return the stored record immediately and refresh quietly in the background.
			s.syncer.EnqueueTeacher(tid)
		}
		return detail, nil
	}

	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	// Not in local DB yet -> try upstream once if valid upstream tid
	if tid < 1000000 && s.syncer.Enabled() {
		if sErr := s.syncer.SyncTeacherNow(ctx, tid, false); sErr != nil {
			return nil, sErr
		}
		return s.db.GetTeacherDetail(ctx, tid, viewerHash)
	}
	return nil, store.ErrNotFound
}

func (s *Server) handleV1Teacher(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)

	detail, err := cache.GetOrLoad(r.Context(), s.cache, fmt.Sprintf("teacher:%d:v1", tid), 45*time.Second, 5*time.Minute, func(ctx context.Context) (*store.TeacherDetailV2, error) {
		return s.loadTeacherLocalFirst(ctx, tid, "")
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}

	s.recordEvent(r, "teacher", detail.TID, detail.Name)
	name, college := detail.Name, detail.College
	s.background(func(ctx context.Context) {
		s.db.IncrementTeacherView(ctx, tid)
		s.db.RecordRecentTeacher(ctx, tid, name, college)
	})

	s.writeJSON(w, http.StatusOK, (&store.TeacherDetailV1{
		TID:          detail.TID,
		Name:         detail.Name,
		College:      detail.College,
		Score:        detail.Score,
		RatingCount:  strconv.Itoa(detail.RatingCount),
		RollCallRate: detail.RollCallRate,
		CommentCount: strconv.Itoa(detail.CommentCount),
		Courses:      detail.Courses,
	}).Normalize())
}

func (s *Server) handleV1Comments(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	sort := r.URL.Query().Get("sort")
	if sort != "rate" {
		sort = "time"
	}
	limit := parseIntParam(r.URL.Query().Get("limit"), 20, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 100000)

	// Ensure comments are synced at least once for upstream teachers
	if err := s.ensureCommentsSynced(r.Context(), tid); err != nil {
		// If upstream fails, still return whatever we have locally
	}

	items, total, err := s.db.GetComments(r.Context(), store.CommentFilter{
		TID:    tid,
		Sort:   sort,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}

	v1 := make([]store.CommentV1, 0, len(items))
	for _, c := range items {
		v1 = append(v1, store.CommentV1{
			ID:      strconv.FormatInt(c.ID, 10),
			Content: c.Content,
			Likes:   c.NetVotes,
			Date:    c.Date,
		})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"tid":      strconv.FormatInt(tid, 10),
		"sort":     sort,
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"comments": v1,
	})
}

func (s *Server) ensureCommentsSynced(ctx context.Context, tid int64) error {
	if tid >= 1000000 || !s.syncer.Enabled() {
		return nil
	}
	// Checked at most once a minute per teacher: this runs on every comments page request and the
	// result only decides whether to enqueue a (deduplicated) background sync.
	_, err := cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("sync:chk:%d", tid), time.Minute, 0, func(ctx context.Context) (bool, error) {
		commentsSynced, lastSyncedAt, err := s.db.GetTeacherSyncState(ctx, tid)
		if err != nil {
			return false, err
		}
		if !commentsSynced || s.syncer.IsStale(lastSyncedAt) {
			s.syncer.EnqueueComments(tid)
		}
		return true, nil
	})
	return err
}

func (s *Server) handleV1GPA(w http.ResponseWriter, r *http.Request) {
	course := strings.TrimSpace(r.URL.Query().Get("course"))
	if course == "" {
		s.writeError(w, http.StatusBadRequest, "missing_param", "缺少参数 course")
		return
	}
	if len([]rune(course)) > 80 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "课程名过长")
		return
	}

	detail, err := s.loadCourseDetailLocalFirst(r.Context(), course)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	if len(detail.Rows) > 0 {
		course := detail.Course
		s.background(func(ctx context.Context) { s.db.RecordRecentCourse(ctx, course) })
	}

	v1 := make([]store.GPARowV1, 0, len(detail.Rows))
	for _, row := range detail.Rows {
		v1 = append(v1, store.GPARowV1{
			Teacher: row.TeacherName,
			GPA:     row.GPA,
			Count:   row.Count,
		})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"course": detail.Course,
		"rows":   v1,
	})
}

func (s *Server) loadCourseDetailLocalFirst(ctx context.Context, course string) (store.CourseDetail, error) {
	ck := normalize.CourseCanonicalKey(course)
	if ck == "" {
		ck = course
	}
	cacheKey := "course:" + ck
	return cache.GetOrLoad(ctx, s.cache, cacheKey, 60*time.Second, 15*time.Minute, func(ctx context.Context) (store.CourseDetail, error) {
		detail, synced, err := s.db.GetCourseDetail(ctx, course)
		if err != nil {
			return store.CourseDetail{}, err
		}
		if synced || len(detail.Rows) > 0 {
			if !synced && s.syncer.Enabled() {
				s.syncer.EnqueueCourseGPA(course)
			}
			return detail, nil
		}
		if s.syncer.Enabled() {
			if sErr := s.syncer.SyncCourseGPANow(ctx, course); sErr == nil {
				fresh, _, fErr := s.db.GetCourseDetail(ctx, course)
				return fresh, fErr
			} else {
				return store.CourseDetail{}, sErr
			}
		}
		return detail, nil
	})
}

func (s *Server) handleRecent(w http.ResponseWriter, r *http.Request) {
	res, err := cache.GetOrLoad(r.Context(), s.cache, "recent", 15*time.Second, 60*time.Second, func(ctx context.Context) (store.RecentQueries, error) {
		return s.db.GetRecentQueries(ctx), nil
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, res.Normalize())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbOK := s.db.Ping(r.Context()) == nil
	// Counts come from the shared 30s stats cache: health is polled (container healthchecks,
	// monitors) and must not run five table scans per call.
	var stats store.SiteStats
	if dbOK {
		stats, _ = s.siteStats(r.Context())
	}
	resp := map[string]any{
		"ok":          dbOK,
		"uptimeSec":   int(time.Since(s.startedAt).Seconds()),
		"db":          dbOK,
		"stats":       stats,
		"syncEnabled": s.syncer.Enabled(),
		"upstream":    s.up.Status(),
	}
	if r.URL.Query().Get("probe") == "1" {
		probeCtx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		_, err := s.up.SearchTeachers(probeCtx, "翁恺")
		resp["probe"] = map[string]any{"ok": err == nil}
		if err != nil {
			resp["probe"] = map[string]any{"ok": false, "error": err.Error()}
		}
	}
	status := http.StatusOK
	if !dbOK {
		status = http.StatusServiceUnavailable // so container/LB health checks actually notice
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, status, resp)
}

func (s *Server) siteStats(ctx context.Context) (store.SiteStats, error) {
	return cache.GetOrLoad(ctx, s.cache, "stats", 30*time.Second, 2*time.Minute, s.db.GetStats)
}

func (s *Server) handleV2Config(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	stats, _ := s.siteStats(r.Context())
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	onCampus := s.zjuIP.Allows(ip)
	verified := s.verifyCampus(w, r, onCampus)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"turnstileEnabled":    s.turnstile.Enabled(),
		"turnstileSiteKey":    s.cfg.TurnstileSiteKey,
		"syncEnabled":         s.syncer.Enabled(),
		"campusWriteRequired": s.cfg.ZJUWriteOnly,
		"isZjuCampus":         onCampus,
		"campusVerified":      verified,
		"clientIp":            ip,
		"stats":               stats,
	})
}

func (s *Server) handleV2Announcements(w http.ResponseWriter, r *http.Request) {
	items, err := cache.GetOrLoad(r.Context(), s.cache, "announcements", 60*time.Second, 5*time.Minute, func(ctx context.Context) ([]store.Announcement, error) {
		return s.db.ListAnnouncements(ctx, 10)
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"announcements": store.NonNilAnnouncements(items),
	})
}

func (s *Server) handleV2Discover(w http.ResponseWriter, r *http.Request) {
	res, err := cache.GetOrLoad(r.Context(), s.cache, "discover", 30*time.Second, 3*time.Minute, func(ctx context.Context) (*store.DiscoverResult, error) {
		return s.db.GetDiscover(ctx)
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	if res == nil {
		res = &store.DiscoverResult{}
	}
	s.writeJSON(w, http.StatusOK, res.Normalize())
}

func (s *Server) handleV2Suggest(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	college := strings.TrimSpace(r.URL.Query().Get("college"))
	sort := strings.TrimSpace(r.URL.Query().Get("sort"))
	minScore, _ := strconv.ParseFloat(r.URL.Query().Get("minScore"), 64)
	limit := parseIntParam(r.URL.Query().Get("limit"), 12, 1, 50)

	if len([]rune(q)) > 60 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "搜索关键词过长")
		return
	}
	if len([]rune(college)) > 60 || len(sort) > 24 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "筛选参数过长")
		return
	}

	teachers, err := s.searchTeachersCached(r.Context(), store.SearchFilter{
		Query:    q,
		College:  college,
		Sort:     sort,
		MinScore: minScore,
		Limit:    limit,
	}, q != "" && college == "" && minScore == 0)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}

	courses, err := s.searchCoursesCached(r.Context(), q, 8)
	if err != nil {
		courses = []store.CourseHit{}
	}

	collegesAll, _ := cache.GetOrLoad(r.Context(), s.cache, "colleges", 2*time.Minute, 10*time.Minute, func(ctx context.Context) ([]store.CollegeStat, error) {
		return s.db.GetColleges(ctx)
	})
	matchedColleges := make([]string, 0, 5)
	if q != "" {
		ql := strings.ToLower(q)
		for _, c := range collegesAll {
			if strings.Contains(strings.ToLower(c.Name), ql) {
				matchedColleges = append(matchedColleges, c.Name)
				if len(matchedColleges) >= 5 {
					break
				}
			}
		}
	}

	if q != "" {
		s.recordEvent(r, "search", q, q)
	}
	s.writeJSON(w, http.StatusOK, (&store.SuggestResult{
		Teachers: teachers,
		Courses:  courses,
		Colleges: matchedColleges,
	}).Normalize())
}

// searchTeachersCached is the shared, singleflighted, short-TTL path for interactive teacher
// search/browse (suggest-as-you-type and list endpoints). With upstreamFallback, an empty local
// result triggers one upstream search+persist; the (possibly still empty) result is cached so a
// typo cannot hammer the upstream. Keys live under "search:" so community writes invalidate them.
func (s *Server) searchTeachersCached(ctx context.Context, f store.SearchFilter, upstreamFallback bool) ([]store.TeacherHit, error) {
	key := fmt.Sprintf("search:t:%d:%d:%q:%q:%q:%g:%t", f.Limit, f.Offset, f.Sort, f.College, f.Query, f.MinScore, upstreamFallback)
	hits, err := cache.GetOrLoad(ctx, s.cache, key, 20*time.Second, 0, func(ctx context.Context) ([]store.TeacherHit, error) {
		local, err := s.db.SearchTeachers(ctx, f)
		if err != nil || len(local) > 0 || !upstreamFallback || !s.syncer.Enabled() {
			return local, err
		}
		if _, upErr := s.syncer.SyncSearchNow(ctx, f.Query); upErr != nil {
			return local, nil
		}
		again := f
		again.College, again.MinScore = "", 0
		if fresh, sErr := s.db.SearchTeachers(ctx, again); sErr == nil {
			return fresh, nil
		}
		return local, nil
	})
	return store.NonNilTeacherHits(hits), err
}

func (s *Server) searchCoursesCached(ctx context.Context, q string, limit int) ([]store.CourseHit, error) {
	key := fmt.Sprintf("search:c:%d:%s", limit, q)
	hits, err := cache.GetOrLoad(ctx, s.cache, key, 30*time.Second, 0, func(ctx context.Context) ([]store.CourseHit, error) {
		return s.db.SearchCourses(ctx, q, limit)
	})
	return store.NonNilCourseHits(hits), err
}

func (s *Server) handleV2ListTeachers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	college := strings.TrimSpace(r.URL.Query().Get("college"))
	sort := strings.TrimSpace(r.URL.Query().Get("sort"))
	minScore, _ := strconv.ParseFloat(r.URL.Query().Get("minScore"), 64)
	limit := parseIntParam(r.URL.Query().Get("limit"), 24, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 50000)
	if len([]rune(q)) > 60 || len([]rune(college)) > 60 || len(sort) > 24 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "搜索参数过长")
		return
	}

	teachers, err := s.searchTeachersCached(r.Context(), store.SearchFilter{
		Query:    q,
		College:  college,
		Sort:     sort,
		MinScore: minScore,
		Limit:    limit,
		Offset:   offset,
	}, q != "" && college == "" && minScore == 0 && offset == 0)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"teachers": teachers,
		"limit":    limit,
		"offset":   offset,
	})
}

func (s *Server) handleV2TeacherDetail(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	// The expensive, viewer-independent part is cached briefly (and singleflighted) as a value type
	// so concurrent singleflight waiters never share a pointer; only the viewer's own rating is
	// looked up and attached per request.
	detail, err := cache.GetOrLoad(r.Context(), s.cache, fmt.Sprintf("teacher:%d:v2", tid), 15*time.Second, 0, func(ctx context.Context) (store.TeacherDetailV2, error) {
		v, lErr := s.loadTeacherLocalFirst(ctx, tid, "")
		if lErr != nil {
			return store.TeacherDetailV2{}, lErr
		}
		if v == nil {
			return store.TeacherDetailV2{}, store.ErrNotFound
		}
		return *v.Normalize(), nil
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	detail.ViewerRating = s.db.GetViewerRating(r.Context(), tid, s.voterHash(r))
	s.recordEvent(r, "teacher", detail.TID, detail.Name)
	name, college := detail.Name, detail.College
	s.background(func(ctx context.Context) {
		s.db.IncrementTeacherView(ctx, tid)
		s.db.RecordRecentTeacher(ctx, tid, name, college)
	})
	s.writeJSON(w, http.StatusOK, detail.Normalize())
}

func (s *Server) handleV2Comments(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	_ = s.ensureCommentsSynced(r.Context(), tid)

	sort := r.URL.Query().Get("sort")
	if sort != "rate" {
		sort = "time"
	}
	source := r.URL.Query().Get("source")
	course := strings.TrimSpace(r.URL.Query().Get("course"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	if len([]rune(course)) > 80 || len([]rune(q)) > 60 || len([]rune(tag)) > 24 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "筛选参数过长")
		return
	}
	limit := parseIntParam(r.URL.Query().Get("limit"), 20, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 100000)

	items, total, err := s.db.GetComments(r.Context(), store.CommentFilter{
		TID:        tid,
		Sort:       sort,
		Source:     source,
		CourseName: course,
		Query:      q,
		Tag:        tag,
		Limit:      limit,
		Offset:     offset,
		ViewerHash: s.voterHash(r),
	})
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"tid":      strconv.FormatInt(tid, 10),
		"sort":     sort,
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"comments": store.NormalizeComments(items),
	})
}

func (s *Server) handleV2ListCourses(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := parseIntParam(r.URL.Query().Get("limit"), 30, 1, 50)
	if len([]rune(q)) > 60 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "搜索关键词过长")
		return
	}
	courses, err := s.searchCoursesCached(r.Context(), q, limit)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"query":   q,
		"courses": courses,
	})
}

func (s *Server) handleV2CourseDetail(w http.ResponseWriter, r *http.Request) {
	course := strings.TrimSpace(r.PathValue("name"))
	if course == "" || len([]rune(course)) > 80 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "课程名无效")
		return
	}
	detail, err := s.loadCourseDetailLocalFirst(r.Context(), course)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.recordEvent(r, "course", detail.Course, detail.Course)
	if len(detail.Rows) > 0 {
		course := detail.Course
		s.background(func(ctx context.Context) { s.db.RecordRecentCourse(ctx, course) })
	}
	s.writeJSON(w, http.StatusOK, detail.Normalize())
}

func (s *Server) handleV2Compare(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("tids"))
	if raw == "" {
		s.writeError(w, http.StatusBadRequest, "missing_param", "请提供 tids 参数")
		return
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 4 {
		parts = parts[:4]
	}
	vh := s.voterHash(r)
	out := make([]*store.TeacherDetailV2, 0, len(parts))
	seen := make(map[int64]bool)
	for _, p := range parts {
		tid, err := parseTID(strings.TrimSpace(p))
		if err != nil {
			continue
		}
		tid = s.db.ResolveTeacherTID(r.Context(), tid)
		if seen[tid] {
			continue
		}
		seen[tid] = true
		if d, err := s.loadTeacherLocalFirst(r.Context(), tid, vh); err == nil {
			out = append(out, d.Normalize())
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"teachers": out,
	})
}

// --- V2 Native Community Write Endpoints ---

func (s *Server) handleV2CreateTeacher(w http.ResponseWriter, r *http.Request) {
	var body struct {
		store.CreateTeacherInput
		TurnstileToken string `json:"turnstileToken"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	detail, existed, err := s.db.CreateTeacher(r.Context(), body.CreateTeacherInput)
	if err != nil {
		s.writeMutationError(w, "create_failed", err)
		return
	}
	s.invalidateGlobalCaches(r.Context())
	status := http.StatusCreated
	if existed {
		status = http.StatusOK
	}
	s.writeJSON(w, status, map[string]any{
		"teacher": detail,
		"existed": existed,
	})
}

func (s *Server) handleV2UpdateTeacherProfile(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	var body struct {
		store.TeacherProfileUpdate
		TurnstileToken string `json:"turnstileToken"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	detail, err := s.db.UpdateTeacherProfile(r.Context(), tid, body.TeacherProfileUpdate, s.voterHash(r))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "teacher_not_found", "未找到该老师")
			return
		}
		s.writeMutationError(w, "update_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleV2SyncTeacher(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	if tid < 1000000 && s.syncer.Enabled() {
		// Coalesce manual refreshes: concurrent and repeated requests within 30s share one upstream
		// sync (failures are not cached, so they can be retried immediately).
		_, err := cache.GetOrLoad(r.Context(), s.cache, fmt.Sprintf("sync:t:%d", tid), 30*time.Second, 0, func(ctx context.Context) (bool, error) {
			return true, s.syncer.SyncTeacherNow(ctx, tid, true)
		})
		if err != nil {
			s.handleUpstreamError(w, err)
			return
		}
	}
	detail, err := s.db.GetTeacherDetail(r.Context(), tid, s.voterHash(r))
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, detail.Normalize())
}

func (s *Server) handleV2SyncCourse(w http.ResponseWriter, r *http.Request) {
	course := strings.TrimSpace(r.PathValue("name"))
	if course == "" || len([]rune(course)) > 80 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "课程名无效")
		return
	}
	if s.syncer.Enabled() {
		ck := normalize.CourseCanonicalKey(course)
		if ck == "" {
			ck = course
		}
		_, err := cache.GetOrLoad(r.Context(), s.cache, "sync:c:"+ck, 30*time.Second, 0, func(ctx context.Context) (bool, error) {
			return true, s.syncer.SyncCourseGPANow(ctx, course)
		})
		if err != nil {
			s.handleUpstreamError(w, err)
			return
		}
	}
	rows, _, err := s.db.GetCourseTeachers(r.Context(), course)
	if err != nil {
		s.handleUpstreamError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"course": course,
		"rows":   store.NonNilCourseRows(rows),
	})
}

func (s *Server) handleV2CreateCourse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string   `json:"name"`
		Code           string   `json:"code"`
		College        string   `json:"college"`
		TeacherTID     string   `json:"teacherTid"`
		TeacherName    string   `json:"teacherName"`
		GPA            *float64 `json:"gpa"`
		TurnstileToken string   `json:"turnstileToken"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	var tidPtr *int64
	if strings.TrimSpace(body.TeacherTID) != "" {
		if tid, err := parseTID(body.TeacherTID); err == nil {
			tidPtr = &tid
		}
	}
	course, err := s.db.CreateOrLinkCourse(r.Context(), body.Name, body.Code, body.College, tidPtr, body.TeacherName, body.GPA, s.voterHash(r))
	if err != nil {
		s.writeMutationError(w, "create_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), "course:"+course.Name)
	if tidPtr != nil {
		s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", *tidPtr))
	}
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusCreated, map[string]any{"course": course})
}

func (s *Server) handleV2RateTeacher(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	var body struct {
		Score          *int   `json:"score"`
		RollCall       int    `json:"rollCall"` // -1 no, 0 unchanged, 1 yes
		TurnstileToken string `json:"turnstileToken"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	if body.Score == nil && body.RollCall == 0 {
		s.writeError(w, http.StatusBadRequest, "empty_rating", "请至少选择评分或是否点名")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	detail, err := s.db.RateTeacher(r.Context(), tid, s.voterHash(r), body.Score, body.RollCall)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "teacher_not_found", "未找到该老师")
			return
		}
		s.writeMutationError(w, "rate_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleV2CreateComment(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 必须为正整数")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	var body struct {
		CourseName     string   `json:"courseName"`
		Content        string   `json:"content"`
		Tags           []string `json:"tags"`
		Score          *int     `json:"score"`
		RollCall       int      `json:"rollCall"`
		TurnstileToken string   `json:"turnstileToken"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	vh := s.voterHash(r)
	comment, err := s.db.CreateComment(r.Context(), tid, body.CourseName, body.Content, body.Tags, vh)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "teacher_not_found", "未找到该老师")
			return
		}
		s.writeMutationError(w, "comment_failed", err)
		return
	}
	// Optionally apply inline score/roll-call rating along with comment
	var updatedTeacher *store.TeacherDetailV2
	if body.Score != nil || body.RollCall != 0 {
		updatedTeacher, _ = s.db.RateTeacher(r.Context(), tid, vh, body.Score, body.RollCall)
	} else {
		updatedTeacher, _ = s.db.GetTeacherDetail(r.Context(), tid, vh)
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("comments:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"comment": comment,
		"teacher": updatedTeacher,
	})
}

func (s *Server) handleV2VoteComment(w http.ResponseWriter, r *http.Request) {
	cid, err := parseTID(r.PathValue("id"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "评论 ID 无效")
		return
	}
	var body struct {
		Vote int `json:"vote"` // -1, 0, 1
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	likes, dislikes, netVotes, viewerVote, tid, err := s.db.VoteComment(r.Context(), cid, s.voterHash(r), body.Vote)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "comment_not_found", "评论不存在")
			return
		}
		s.writeMutationError(w, "vote_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("comments:%d", tid))
	s.writeJSON(w, http.StatusOK, map[string]any{
		"id":         cid,
		"likes":      likes,
		"dislikes":   dislikes,
		"netVotes":   netVotes,
		"viewerVote": viewerVote,
	})
}

func (s *Server) handleV2ReportComment(w http.ResponseWriter, r *http.Request) {
	cid, err := parseTID(r.PathValue("id"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "评论 ID 无效")
		return
	}
	tid, err := s.db.ReportComment(r.Context(), cid)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "comment_not_found", "评论不存在")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "report_failed", "举报失败")
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("comments:%d", tid))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleV2ReportGPA(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CourseName     string  `json:"courseName"`
		TeacherName    string  `json:"teacherName"`
		TeacherTID     string  `json:"teacherTid"`
		GPA            float64 `json:"gpa"`
		TurnstileToken string  `json:"turnstileToken"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求体格式无效")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	var tidPtr *int64
	if strings.TrimSpace(body.TeacherTID) != "" {
		if tid, err := parseTID(body.TeacherTID); err == nil {
			tidPtr = &tid
		}
	}
	if err := s.db.ReportGPA(r.Context(), body.CourseName, body.TeacherName, tidPtr, body.GPA, s.voterHash(r)); err != nil {
		s.writeMutationError(w, "gpa_report_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), "course:"+body.CourseName)
	if tidPtr != nil {
		s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", *tidPtr))
	}
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) invalidateGlobalCaches(ctx context.Context) {
	s.cache.Delete(ctx, "discover", "stats", "colleges", "recent")
	s.cache.DeletePrefix(ctx, "search:")
	s.cache.DeletePrefix(ctx, "page:")
}

func parseTID(raw string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || v <= 0 {
		return 0, errors.New("invalid id")
	}
	return v, nil
}

func parseIntParam(raw string, def, min, max int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}
