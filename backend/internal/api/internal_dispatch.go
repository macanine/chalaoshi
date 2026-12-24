package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"chalaoshi-backend/internal/security"
	"chalaoshi-backend/internal/store"
)

// handleInternalBoot mints a short-lived IP+FP-bound HMAC ticket for the encrypted write channel.
func (s *Server) handleInternalBoot(w http.ResponseWriter, r *http.Request) {
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	fp := strings.TrimSpace(r.Header.Get("X-Client-FP"))
	if len(fp) < 8 || len(fp) > 128 {
		s.writeError(w, http.StatusBadRequest, "invalid_client", "客户端标识无效")
		return
	}
	ticket, exp := s.channel.IssueTicket(ip, fp, 10*time.Minute)
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"t":   ticket,
		"exp": exp,
	})
}

// handleInternalDispatch decrypts and dispatches opaque encrypted write operations.
func (s *Server) handleInternalDispatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ticket string `json:"t"`
		Cipher string `json:"v"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96<<10)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_payload", "请求体无效")
		return
	}

	ip := security.ClientIP(r, s.cfg.TrustProxy)
	fp := strings.TrimSpace(r.Header.Get("X-Client-FP"))
	env, err := s.channel.OpenEnvelope(body.Ticket, body.Cipher, ip, fp)
	if err != nil {
		s.writeError(w, http.StatusForbidden, "invalid_envelope", err.Error())
		return
	}

	switch env.Op {
	case "t.add":
		s.dispatchCreateTeacher(w, r, env.Data)
	case "t.prof":
		s.dispatchUpdateProfile(w, r, env.Data)
	case "t.rate":
		s.dispatchRateTeacher(w, r, env.Data)
	case "c.add":
		s.dispatchCreateCourse(w, r, env.Data)
	case "c.gpa":
		s.dispatchReportGPA(w, r, env.Data)
	case "m.add":
		s.dispatchCreateComment(w, r, env.Data)
	case "m.vote":
		s.dispatchVoteComment(w, r, env.Data)
	case "m.rep":
		s.dispatchReportComment(w, r, env.Data)
	default:
		s.writeError(w, http.StatusBadRequest, "unknown_op", "不支持的操作")
	}
}

func (s *Server) dispatchCreateTeacher(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		store.CreateTeacherInput
		TurnstileToken string `json:"turnstileToken"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 40 {
		s.writeError(w, http.StatusBadRequest, "invalid_name", "请填写有效的老师姓名")
		return
	}
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	sub, err := s.db.CreateSubmission(r.Context(), "teacher", nil, name, body.CreateTeacherInput, ip, s.voterHash(r))
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "submit_failed", "提交审核失败")
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{
		"queued":       true,
		"submissionId": sub.ID,
		"message":      "已提交审核，管理员核验通过后自动收录",
	})
}

func (s *Server) dispatchUpdateProfile(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		TID string `json:"tid"`
		store.TeacherProfileUpdate
		TurnstileToken string `json:"turnstileToken"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	tid, err := parseTID(body.TID)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 无效")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	if ok, msg := s.verifyTurnstile(r, body.TurnstileToken); !ok {
		s.writeError(w, http.StatusForbidden, "turnstile_failed", msg)
		return
	}
	detail, err := s.db.GetTeacherDetail(r.Context(), tid, "")
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "teacher_not_found", "未找到该老师")
			return
		}
		s.writeError(w, http.StatusInternalServerError, "db_error", "查询老师失败")
		return
	}
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	sub, err := s.db.CreateSubmission(r.Context(), "profile", &tid, detail.Name, body.TeacherProfileUpdate, ip, s.voterHash(r))
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "submit_failed", "提交审核失败")
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{
		"queued":       true,
		"submissionId": sub.ID,
		"message":      "档案补充已提交审核，通过后更新",
	})
}

func (s *Server) dispatchRateTeacher(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		TID            string `json:"tid"`
		Score          *int   `json:"score"`
		RollCall       *int   `json:"rollCall"`
		TurnstileToken string `json:"turnstileToken"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	tid, err := parseTID(body.TID)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 无效")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
	if body.Score == nil && body.RollCall == nil {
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
	s.writeJSON(w, http.StatusOK, detail.Normalize())
}

func (s *Server) dispatchCreateCourse(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		Name           string   `json:"name"`
		Code           string   `json:"code"`
		College        string   `json:"college"`
		TeacherTID     string   `json:"teacherTid"`
		TeacherName    string   `json:"teacherName"`
		GPA            *float64 `json:"gpa"`
		TurnstileToken string   `json:"turnstileToken"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 80 {
		s.writeError(w, http.StatusBadRequest, "invalid_name", "请填写有效的课程名称")
		return
	}
	if body.GPA != nil && (*body.GPA < 0 || *body.GPA > 5) {
		s.writeError(w, http.StatusBadRequest, "invalid_gpa", "绩点需在 0.00 ~ 5.00 之间")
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
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	payload := map[string]any{
		"name":        name,
		"code":        strings.TrimSpace(body.Code),
		"college":     strings.TrimSpace(body.College),
		"teacherTid":  strings.TrimSpace(body.TeacherTID),
		"teacherName": strings.TrimSpace(body.TeacherName),
		"gpa":         body.GPA,
	}
	sub, err := s.db.CreateSubmission(r.Context(), "course", tidPtr, name, payload, ip, s.voterHash(r))
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "submit_failed", "提交审核失败")
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{
		"queued":       true,
		"submissionId": sub.ID,
		"message":      "课程 / 绩点已提交审核，通过后上线",
	})
}

func (s *Server) dispatchReportGPA(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		CourseName     string  `json:"courseName"`
		TeacherName    string  `json:"teacherName"`
		TeacherTID     string  `json:"teacherTid"`
		GPA            float64 `json:"gpa"`
		TurnstileToken string  `json:"turnstileToken"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	courseName := strings.TrimSpace(body.CourseName)
	if courseName == "" || body.GPA < 0 || body.GPA > 5 {
		s.writeError(w, http.StatusBadRequest, "invalid_param", "请填写有效课程名与 0~5 绩点")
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
	ip := security.ClientIP(r, s.cfg.TrustProxy)
	payload := map[string]any{
		"courseName":  courseName,
		"teacherName": strings.TrimSpace(body.TeacherName),
		"teacherTid":  strings.TrimSpace(body.TeacherTID),
		"gpa":         body.GPA,
	}
	sub, err := s.db.CreateSubmission(r.Context(), "gpa", tidPtr, courseName, payload, ip, s.voterHash(r))
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "submit_failed", "提交审核失败")
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{
		"queued":       true,
		"submissionId": sub.ID,
		"message":      "绩点上报已提交审核，通过后生效",
	})
}

func (s *Server) dispatchCreateComment(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		TID            string   `json:"tid"`
		CourseName     string   `json:"courseName"`
		Content        string   `json:"content"`
		Tags           []string `json:"tags"`
		Score          *int     `json:"score"`
		RollCall       int      `json:"rollCall"`
		TurnstileToken string   `json:"turnstileToken"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	tid, err := parseTID(body.TID)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_tid", "tid 无效")
		return
	}
	tid = s.db.ResolveTeacherTID(r.Context(), tid)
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
	var updatedTeacher *store.TeacherDetailV2
	if body.Score != nil || body.RollCall != 0 {
		var rcPtr *int
		if body.RollCall != 0 {
			rc := body.RollCall
			rcPtr = &rc
		}
		updatedTeacher, _ = s.db.RateTeacher(r.Context(), tid, vh, body.Score, rcPtr)
	} else {
		updatedTeacher, _ = s.db.GetTeacherDetail(r.Context(), tid, vh)
	}
	if updatedTeacher != nil {
		updatedTeacher.Normalize()
	}
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("teacher:%d", tid))
	s.cache.DeletePrefix(r.Context(), fmt.Sprintf("comments:%d", tid))
	if comment.CourseName != "" {
		s.invalidateCourseCache(r.Context(), comment.CourseName)
	}
	s.invalidateGlobalCaches(r.Context())
	s.writeJSON(w, http.StatusCreated, map[string]any{"comment": comment, "teacher": updatedTeacher})
}

func (s *Server) dispatchVoteComment(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		ID   int64 `json:"id"`
		Vote int   `json:"vote"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.ID <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	likes, dislikes, netVotes, viewerVote, tid, err := s.db.VoteComment(r.Context(), body.ID, s.voterHash(r), body.Vote)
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
		"id":         body.ID,
		"likes":      likes,
		"dislikes":   dislikes,
		"netVotes":   netVotes,
		"viewerVote": viewerVote,
	})
}

func (s *Server) dispatchReportComment(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var body struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.ID <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_json", "参数格式无效")
		return
	}
	tid, err := s.db.ReportComment(r.Context(), body.ID)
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
