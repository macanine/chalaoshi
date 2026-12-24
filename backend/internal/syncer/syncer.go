package syncer

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/internal/upstream"
)

type taskKind int

const (
	taskTeacher taskKind = iota
	taskComments
	taskCourseGPA
	taskTeacherByName
)

type task struct {
	kind   taskKind
	tid    int64
	course string
	name   string
}

// Syncer runs bounded background workers for bidirectional upstream synchronization:
// - Teacher synced -> pulls teacher detail + comments AND enqueues unsynced courses' GPA tables.
// - Course synced  -> pulls course GPA rows AND enqueues unlinked/unsynced teachers by name.
type Syncer struct {
	up         *upstream.Client
	db         *store.Store
	cache      *cache.MultiCache
	onMutate   func()
	enabled    bool
	staleAfter time.Duration

	queue   chan task
	mu      sync.Mutex // guards pending and closed
	pending map[string]struct{}
	closed  bool
	wg      sync.WaitGroup
}

func New(up *upstream.Client, db *store.Store, c *cache.MultiCache, enabled bool, staleAfter time.Duration, workers int) *Syncer {
	if workers < 1 {
		workers = 2
	}
	s := &Syncer{
		up:         up,
		db:         db,
		cache:      c,
		enabled:    enabled,
		staleAfter: staleAfter,
		queue:      make(chan task, 512),
		pending:    make(map[string]struct{}),
	}
	if enabled {
		for i := 0; i < workers; i++ {
			s.wg.Add(1)
			go s.worker()
		}
	}
	return s
}

func (s *Syncer) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	// Flip the flag under the same lock enqueue() sends under, so no producer (including the
	// workers themselves, which enqueue follow-up tasks) can send on the closed channel.
	s.closed = true
	close(s.queue)
	s.mu.Unlock()
	s.wg.Wait()
}

// SetOnMutate registers a hook invoked after upstream sync writes new teacher/course rows.
func (s *Syncer) SetOnMutate(fn func()) {
	s.onMutate = fn
}

func (s *Syncer) notifyMutated() {
	if s.onMutate != nil {
		s.onMutate()
	}
}

func (s *Syncer) Enabled() bool { return s.enabled }

func (s *Syncer) IsStale(lastSynced *time.Time) bool {
	if !s.enabled {
		return false
	}
	if lastSynced == nil {
		return true
	}
	return time.Since(*lastSynced) > s.staleAfter
}

func (s *Syncer) EnqueueTeacher(tid int64) {
	if !s.enabled || tid >= 1000000 {
		return
	}
	s.enqueue(fmt.Sprintf("t:%d", tid), task{kind: taskTeacher, tid: tid})
}

func (s *Syncer) EnqueueComments(tid int64) {
	if !s.enabled || tid >= 1000000 {
		return
	}
	s.enqueue(fmt.Sprintf("c:%d", tid), task{kind: taskComments, tid: tid})
}

func (s *Syncer) EnqueueCourseGPA(course string) {
	course = strings.TrimSpace(course)
	if !s.enabled || course == "" {
		return
	}
	s.enqueue("g:"+course, task{kind: taskCourseGPA, course: course})
}

func (s *Syncer) EnqueueTeacherByName(name string) {
	name = strings.TrimSpace(name)
	if !s.enabled || name == "" {
		return
	}
	s.enqueue("tn:"+name, task{kind: taskTeacherByName, name: name})
}

func (s *Syncer) enqueue(key string, t task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if _, exists := s.pending[key]; exists {
		return
	}
	// Non-blocking send, so holding the lock here is cheap.
	select {
	case s.queue <- t:
		s.pending[key] = struct{}{}
	default: // queue full: drop, a later request will re-enqueue
	}
}

func (s *Syncer) worker() {
	defer s.wg.Done()
	for t := range s.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var key string
		switch t.kind {
		case taskTeacher:
			key = fmt.Sprintf("t:%d", t.tid)
			if err := s.SyncTeacherNow(ctx, t.tid, true); err != nil {
				log.Printf("[syncer] teacher %d failed: %v", t.tid, err)
			}
		case taskComments:
			key = fmt.Sprintf("c:%d", t.tid)
			if err := s.SyncCommentsNow(ctx, t.tid); err != nil {
				log.Printf("[syncer] comments %d failed: %v", t.tid, err)
			}
		case taskCourseGPA:
			key = "g:" + t.course
			if err := s.SyncCourseGPANow(ctx, t.course); err != nil {
				log.Printf("[syncer] gpa %q failed: %v", t.course, err)
			}
		case taskTeacherByName:
			key = "tn:" + t.name
			if hits, err := s.SyncSearchNow(ctx, t.name); err == nil {
				for _, h := range hits {
					if h.Name == t.name {
						s.EnqueueTeacher(h.TID)
					}
				}
			}
		}
		cancel()

		s.mu.Lock()
		delete(s.pending, key)
		s.mu.Unlock()
		time.Sleep(180 * time.Millisecond)
	}
}

func (s *Syncer) SyncTeacherNow(ctx context.Context, tid int64, includeComments bool) error {
	if !s.enabled || tid >= 1000000 {
		return nil
	}
	if s.db.ResolveTeacherTID(ctx, tid) != tid {
		return nil
	}
	detail, err := s.up.TeacherDetail(ctx, tid)
	if err != nil {
		return err
	}
	if err := s.db.UpsertTeacherDetail(ctx, detail); err != nil {
		return err
	}
	if includeComments {
		if detail.CommentCount > 0 {
			if comments, cErr := s.up.Comments(ctx, tid, "time"); cErr == nil {
				_ = s.db.UpsertUpstreamComments(ctx, tid, comments)
			}
		} else {
			s.db.MarkCommentsSynced(ctx, tid)
		}
	}
	// Bidirectional cross-sync: enqueue GPA table sync for courses taught by this teacher
	for _, c := range detail.Courses {
		if _, synced, err := s.db.GetCourseTeachers(ctx, c.Name); err == nil && !synced {
			s.EnqueueCourseGPA(c.Name)
		}
	}
	if s.cache != nil {
		s.cache.DeletePrefix(ctx, fmt.Sprintf("teacher:%d", tid))
		s.cache.DeletePrefix(ctx, fmt.Sprintf("comments:%d", tid))
	}
	s.notifyMutated()
	return nil
}

func (s *Syncer) SyncCommentsNow(ctx context.Context, tid int64) error {
	if !s.enabled || tid >= 1000000 {
		return nil
	}
	if s.db.ResolveTeacherTID(ctx, tid) != tid {
		return nil
	}
	comments, err := s.up.Comments(ctx, tid, "time")
	if err != nil {
		return err
	}
	if err := s.db.UpsertUpstreamComments(ctx, tid, comments); err != nil {
		return err
	}
	if s.cache != nil {
		s.cache.DeletePrefix(ctx, fmt.Sprintf("comments:%d", tid))
		s.cache.DeletePrefix(ctx, fmt.Sprintf("teacher:%d", tid))
	}
	return nil
}

func (s *Syncer) SyncCourseGPANow(ctx context.Context, course string) error {
	if !s.enabled || course == "" {
		return nil
	}
	rows, err := s.up.CourseGPA(ctx, course)
	if err != nil {
		return err
	}
	if err := s.db.UpsertCourseGPARows(ctx, course, rows); err != nil {
		return err
	}
	// Bidirectional cross-sync: discover & pull any unlinked teachers in this GPA table
	linkedRows, _, err := s.db.GetCourseTeachers(ctx, course)
	if err == nil {
		for _, r := range linkedRows {
			if r.TID == "" && r.TeacherName != "" {
				s.EnqueueTeacherByName(r.TeacherName)
			}
		}
	}
	if s.cache != nil {
		s.cache.DeletePrefix(ctx, "gpa:"+course)
		s.cache.DeletePrefix(ctx, "course:"+course)
		if ck := normalize.CourseCanonicalKey(course); ck != "" {
			s.cache.DeletePrefix(ctx, "course:"+ck)
		}
	}
	s.notifyMutated()
	return nil
}

func (s *Syncer) SyncSearchNow(ctx context.Context, q string) ([]upstream.TeacherHit, error) {
	if !s.enabled || q == "" {
		return nil, nil
	}
	hits, err := s.up.SearchTeachers(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		_ = s.db.UpsertTeacherHit(ctx, h)
	}
	if len(hits) > 0 {
		s.notifyMutated()
	}
	return hits, nil
}
