package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"chalaoshi-backend/internal/security"
	"chalaoshi-backend/internal/store"
)

const adminCookieName = "cl_ops_sess"

type telemetryEvent struct {
	kind        string
	key         string
	label       string
	visitorHash string
}

func (s *Server) startTelemetryWorker() {
	go func() {
		for ev := range s.eventCh {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			s.db.RecordAccessEvent(ctx, ev.kind, ev.key, ev.label, ev.visitorHash)
			cancel()
		}
	}()
}

// recordEvent pushes an analytics event asynchronously without blocking the HTTP response.
func (s *Server) recordEvent(r *http.Request, kind, key, label string) {
	if s.eventCh == nil {
		return
	}
	ev := telemetryEvent{
		kind:        kind,
		key:         key,
		label:       label,
		visitorHash: s.voterHash(r),
	}
	select {
	case s.eventCh <- ev:
	default:
		// Drop gracefully if burst buffer is full
	}
}

func (s *Server) adminSigningKey() []byte {
	h := sha256.Sum256([]byte("chalaoshi-ops-v1:" + s.cfg.VoterSalt + ":" + s.cfg.AdminPassword))
	return h[:]
}

func (s *Server) issueAdminCookie(w http.ResponseWriter, r *http.Request) {
	exp := time.Now().Add(24 * time.Hour).Unix()
	payload := fmt.Sprintf("ops:%d", exp)
	mac := hmac.New(sha256.New, s.adminSigningKey())
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	val := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig

	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     adminCookieName,
		Value:    val,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
		MaxAge:   86400,
	})
}

func (s *Server) isAdminAuthenticated(r *http.Request) bool {
	c, err := r.Cookie(adminCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 2 {
		return false
	}
	rawPayload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.adminSigningKey())
	mac.Write(rawPayload)
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expectedSig)) != 1 {
		return false
	}
	fields := strings.Split(string(rawPayload), ":")
	if len(fields) != 2 || fields[0] != "ops" {
		return false
	}
	exp, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return true
}

func (s *Server) withAdminAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.isAdminAuthenticated(r) {
			s.writeError(w, http.StatusUnauthorized, "admin_unauthorized", "请先验证管理员口令")
			return
		}
		h(w, r)
	}
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	if ok, retry := s.writeRL.Allow("opslogin:"+ip, 10); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		s.writeError(w, http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("尝试次数过多，请 %d 秒后重试", retry))
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "请求无效")
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Password), []byte(s.cfg.AdminPassword)) != 1 {
		s.writeError(w, http.StatusUnauthorized, "invalid_password", "管理员口令错误")
		return
	}
	s.issueAdminCookie(w, r)
	s.writeJSON(w, http.StatusOK, map[string]any{"authenticated": true})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     adminCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
		MaxAge:   -1,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminMe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.isAdminAuthenticated(r) {
		s.writeError(w, http.StatusUnauthorized, "admin_unauthorized", "未登录")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"authenticated": true})
}

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	ov, err := s.db.GetAdminOverview(r.Context())
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "overview_failed", "加载看板统计失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"overview": ov,
		"system": map[string]any{
			"uptimeSec":        int64(time.Since(s.startedAt).Seconds()),
			"zjuWriteOnly":     s.cfg.ZJUWriteOnly,
			"turnstileEnabled": s.turnstile.Enabled(),
			"redisEnabled":     s.cfg.RedisAddr != "",
			"readLimitPM":      s.cfg.RateLimitReadPM,
			"writeLimitPM":     s.cfg.RateLimitWritePM,
			"upstreamSync":     s.syncer.Enabled(),
		},
	})
}

func (s *Server) handleAdminCacheFlush(w http.ResponseWriter, r *http.Request) {
	s.cache.DeletePrefix(r.Context(), "")
	if s.search != nil {
		s.search.MarkDirty()
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Moderation Queue ---

func (s *Server) handleAdminListSubmissions(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = "pending"
	}
	limit := parseIntParam(r.URL.Query().Get("limit"), 50, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 100000)

	items, total, err := s.db.ListSubmissions(r.Context(), status, limit, offset)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "list_failed", "读取审核队列失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"submissions": items,
		"total":       total,
	})
}

func (s *Server) handleAdminApproveSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效的工单 ID")
		return
	}
	var body struct {
		ReviewNote string `json:"reviewNote"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body)

	sub, err := s.db.GetSubmission(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "工单不存在")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "db_error", "查询工单失败")
		return
	}
	if sub.Status != "pending" {
		s.writeError(w, http.StatusConflict, "already_reviewed", "该工单已处理")
		return
	}

	var result any
	switch sub.Kind {
	case "teacher":
		var in store.CreateTeacherInput
		if err := json.Unmarshal(sub.Payload, &in); err != nil {
			s.writeError(w, http.StatusBadRequest, "corrupt_payload", "工单数据格式异常")
			return
		}
		detail, existed, err := s.db.CreateTeacher(r.Context(), in)
		if err != nil {
			s.writeMutationError(w, "apply_failed", err)
			return
		}
		result = map[string]any{"teacher": detail, "existed": existed}

	case "profile":
		if sub.TargetTID == nil {
			s.writeError(w, http.StatusBadRequest, "missing_tid", "缺少目标教师 ID")
			return
		}
		var in store.TeacherProfileUpdate
		if err := json.Unmarshal(sub.Payload, &in); err != nil {
			s.writeError(w, http.StatusBadRequest, "corrupt_payload", "工单数据格式异常")
			return
		}
		detail, err := s.db.UpdateTeacherProfile(r.Context(), *sub.TargetTID, in, sub.VoterHash)
		if err != nil {
			s.writeMutationError(w, "apply_failed", err)
			return
		}
		s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", *sub.TargetTID))
		result = map[string]any{"teacher": detail}

	case "course":
		var in struct {
			Name        string   `json:"name"`
			Code        string   `json:"code"`
			College     string   `json:"college"`
			TeacherTID  string   `json:"teacherTid"`
			TeacherName string   `json:"teacherName"`
			GPA         *float64 `json:"gpa"`
		}
		if err := json.Unmarshal(sub.Payload, &in); err != nil {
			s.writeError(w, http.StatusBadRequest, "corrupt_payload", "工单数据格式异常")
			return
		}
		var tidPtr *int64
		if strings.TrimSpace(in.TeacherTID) != "" {
			if tid, err := parseTID(in.TeacherTID); err == nil {
				tidPtr = &tid
			}
		} else if sub.TargetTID != nil {
			tidPtr = sub.TargetTID
		}
		course, err := s.db.CreateOrLinkCourse(r.Context(), in.Name, in.Code, in.College, tidPtr, in.TeacherName, in.GPA, sub.VoterHash)
		if err != nil {
			s.writeMutationError(w, "apply_failed", err)
			return
		}
		s.invalidateCourseCache(r.Context(), in.Name)
		s.invalidateCourseCache(r.Context(), course.Name)
		if tidPtr != nil {
			s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", *tidPtr))
		}
		result = map[string]any{"course": course}

	case "gpa":
		var in struct {
			CourseName  string  `json:"courseName"`
			TeacherName string  `json:"teacherName"`
			TeacherTID  string  `json:"teacherTid"`
			GPA         float64 `json:"gpa"`
		}
		if err := json.Unmarshal(sub.Payload, &in); err != nil {
			s.writeError(w, http.StatusBadRequest, "corrupt_payload", "工单数据格式异常")
			return
		}
		var tidPtr *int64
		if strings.TrimSpace(in.TeacherTID) != "" {
			if tid, err := parseTID(in.TeacherTID); err == nil {
				tidPtr = &tid
			}
		} else if sub.TargetTID != nil {
			tidPtr = sub.TargetTID
		}
		if err := s.db.ReportGPA(r.Context(), in.CourseName, in.TeacherName, tidPtr, in.GPA, sub.VoterHash); err != nil {
			s.writeMutationError(w, "apply_failed", err)
			return
		}
		s.invalidateCourseCache(r.Context(), in.CourseName)
		if tidPtr != nil {
			s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", *tidPtr))
		}
		result = map[string]any{"ok": true}

	default:
		s.writeError(w, http.StatusBadRequest, "unknown_kind", "未知工单类型")
		return
	}

	if err := s.db.MarkSubmissionReviewed(r.Context(), id, "approved", body.ReviewNote); err != nil {
		s.writeError(w, http.StatusInternalServerError, "mark_failed", "更新工单状态失败")
		return
	}
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
}

func (s *Server) handleAdminRejectSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效的工单 ID")
		return
	}
	var body struct {
		ReviewNote string `json:"reviewNote"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body)
	if err := s.db.MarkSubmissionReviewed(r.Context(), id, "rejected", body.ReviewNote); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "工单不存在或已处理")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "reject_failed", "驳回失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Teachers Management ---

func (s *Server) handleAdminListTeachers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	limit := parseIntParam(r.URL.Query().Get("limit"), 30, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 100000)

	items, total, err := s.db.AdminListTeachers(r.Context(), q, source, limit, offset)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "list_failed", "查询教师列表失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"teachers": items, "total": total})
}

func (s *Server) handleAdminCreateTeacher(w http.ResponseWriter, r *http.Request) {
	var in store.CreateTeacherInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数无效")
		return
	}
	detail, existed, err := s.db.CreateTeacher(r.Context(), in)
	if err != nil {
		s.writeMutationError(w, "create_failed", err)
		return
	}
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusCreated, map[string]any{"teacher": detail, "existed": existed})
}

func (s *Server) handleAdminUpdateTeacher(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "无效 tid")
		return
	}
	var in store.AdminTeacherEdit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数无效")
		return
	}
	if err := s.db.AdminUpdateTeacher(r.Context(), tid, in); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "未找到该老师")
			return
		}
		s.writeMutationError(w, "update_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteTeacher(w http.ResponseWriter, r *http.Request) {
	tid, err := parseTID(r.PathValue("tid"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "无效 tid")
		return
	}
	if err := s.db.AdminDeleteTeacher(r.Context(), tid); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "未找到该老师")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "delete_failed", "删除失败")
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Comments Moderation ---

func (s *Server) handleAdminListComments(w http.ResponseWriter, r *http.Request) {
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := parseIntParam(r.URL.Query().Get("limit"), 30, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 100000)

	items, total, err := s.db.AdminListComments(r.Context(), filter, q, limit, offset)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "list_failed", "查询评论失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"comments": items, "total": total})
}

func (s *Server) handleAdminSetCommentStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效评论 ID")
		return
	}
	var body struct {
		Status       string `json:"status"`
		ClearReports bool   `json:"clearReports"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数无效")
		return
	}
	tid, err := s.db.AdminSetCommentStatus(r.Context(), id, body.Status, body.ClearReports)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "评论不存在")
			return
		}
		s.writeMutationError(w, "update_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("comments:%d", tid))
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteComment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效评论 ID")
		return
	}
	tid, err := s.db.AdminDeleteComment(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "评论不存在")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "delete_failed", "删除失败")
		return
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("comments:%d", tid))
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Courses Management ---

func (s *Server) handleAdminListCourses(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := parseIntParam(r.URL.Query().Get("limit"), 40, 1, 100)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 100000)

	items, total, err := s.db.AdminListCourses(r.Context(), q, limit, offset)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "list_failed", "查询课程失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"courses": items, "total": total})
}

func (s *Server) handleAdminCreateCourse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string   `json:"name"`
		Code        string   `json:"code"`
		College     string   `json:"college"`
		TeacherTID  string   `json:"teacherTid"`
		TeacherName string   `json:"teacherName"`
		GPA         *float64 `json:"gpa"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数无效")
		return
	}
	var tidPtr *int64
	if strings.TrimSpace(body.TeacherTID) != "" {
		if tid, err := parseTID(body.TeacherTID); err == nil {
			tidPtr = &tid
		}
	}
	course, err := s.db.CreateOrLinkCourse(r.Context(), body.Name, body.Code, body.College, tidPtr, body.TeacherName, body.GPA, "admin")
	if err != nil {
		s.writeMutationError(w, "create_failed", err)
		return
	}
	s.invalidateCourseCache(r.Context(), body.Name)
	s.invalidateCourseCache(r.Context(), course.Name)
	if tidPtr != nil {
		s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", *tidPtr))
	}
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusCreated, map[string]any{"course": course})
}

func (s *Server) handleAdminDeleteCourse(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效课程 ID")
		return
	}
	name, err := s.db.AdminDeleteCourse(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "课程不存在")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "delete_failed", "删除失败")
		return
	}
	s.invalidateCourseCache(r.Context(), name)
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Announcements Management ---

func (s *Server) handleAdminListAnnouncements(w http.ResponseWriter, r *http.Request) {
	items, err := s.db.AdminListAnnouncements(r.Context())
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "list_failed", "加载通知失败")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"announcements": items})
}

func (s *Server) handleAdminCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Level   string `json:"level"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		LinkURL string `json:"linkUrl"`
		Pinned  bool   `json:"pinned"`
		Active  bool   `json:"active"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数无效")
		return
	}
	item, err := s.db.AdminCreateAnnouncement(r.Context(), body.Level, body.Title, body.Body, body.LinkURL, body.Pinned, body.Active)
	if err != nil {
		s.writeMutationError(w, "create_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), "announcements")
	s.writeJSON(w, http.StatusCreated, map[string]any{"announcement": item})
}

func (s *Server) handleAdminUpdateAnnouncement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效通知 ID")
		return
	}
	var body struct {
		Level   string `json:"level"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		LinkURL string `json:"linkUrl"`
		Pinned  bool   `json:"pinned"`
		Active  bool   `json:"active"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数无效")
		return
	}
	if err := s.db.AdminUpdateAnnouncement(r.Context(), id, body.Level, body.Title, body.Body, body.LinkURL, body.Pinned, body.Active); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "通知不存在")
			return
		}
		s.writeMutationError(w, "update_failed", err)
		return
	}
	s.cache.DeletePrefix(r.Context(), "announcements")
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_id", "无效通知 ID")
		return
	}
	if err := s.db.AdminDeleteAnnouncement(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "not_found", "通知不存在")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "delete_failed", "删除失败")
		return
	}
	s.cache.DeletePrefix(r.Context(), "announcements")
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
