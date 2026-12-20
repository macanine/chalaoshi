package store

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// TeacherMergePair specifies an approved duplicate teacher merge (alias -> canonical).
type TeacherMergePair struct {
	CanonicalTID int64
	AliasTID     int64
	Reason       string
}

// ApprovedTeacherMerges lists the explicitly approved duplicate teacher consolidations.
// (孙洁 5705/6375 is intentionally excluded per user instruction.)
var ApprovedTeacherMerges = []TeacherMergePair{
	{CanonicalTID: 1498, AliasTID: 4963, Reason: "苏振华（传媒与国际文化学院）拆号合并"},
	{CanonicalTID: 2282, AliasTID: 5790, Reason: "王枫（数学科学学院）拆号合并"},
	{CanonicalTID: 160, AliasTID: 6094, Reason: "刘悦（外国语言文化与国际交流学院）空壳归并"},
	{CanonicalTID: 7683, AliasTID: 6356, Reason: "方伟杰（药学院）空壳归并"},
	{CanonicalTID: 7767, AliasTID: 5776, Reason: "汪海峰（新农村发展研究院）空壳归并"},
	{CanonicalTID: 6950, AliasTID: 6535, Reason: "王楠（海洋学院）空壳归并"},
	{CanonicalTID: 6824, AliasTID: 6468, Reason: "陈峰（医学院）空壳归并"},
	{CanonicalTID: 7393, AliasTID: 5965, Reason: "黄昕（医学院）空壳归并"},
	{CanonicalTID: 7278, AliasTID: 7420, Reason: "王燕（环境与资源学院）双空壳归并"},
	// Foreign/English-name teachers split by college rename or casing/whitespace differences
	{CanonicalTID: 3686, AliasTID: 9221, Reason: "Timothy John Osborne（学院更名/全大写）拆号合并"},
	{CanonicalTID: 4865, AliasTID: 9218, Reason: "Mario Circelli（学院更名/全大写）拆号合并"},
	{CanonicalTID: 4319, AliasTID: 9223, Reason: "Zaki Beydoun（学院更名/全大写）拆号合并"},
	{CanonicalTID: 1492, AliasTID: 9288, Reason: "Imran Haider Shamsi（全大写）拆号合并"},
	{CanonicalTID: 5179, AliasTID: 9230, Reason: "Therese Hesketh（全大写）拆号合并"},
	{CanonicalTID: 7105, AliasTID: 9418, Reason: "Horiuchi Toshio（学院更名/全大写）拆号合并"},
	{CanonicalTID: 6126, AliasTID: 8537, Reason: "Thomas Pahtz（全角空格/大小写）拆号合并"},
	{CanonicalTID: 7795, AliasTID: 9365, Reason: "Xin Gu（全大写）拆号合并"},
	{CanonicalTID: 8902, AliasTID: 9364, Reason: "SongHa Joo（空格差异）拆号合并"},
}

// ResolveTeacherTID maps a merged alias tid to its canonical tid.
// Returns the input tid unchanged when no alias exists.
//
// It sits on every teacher page and API request, so it is served from an in-memory copy of the
// (tiny) teacher_aliases table refreshed every aliasTTL; a DB round trip is only the fallback
// when the table cannot be loaded at all.
func (s *Store) ResolveTeacherTID(ctx context.Context, tid int64) int64 {
	if tid <= 0 {
		return tid
	}
	if m, ok := s.aliasMap(ctx); ok {
		if canonical, hit := m[tid]; hit {
			return canonical
		}
		return tid
	}
	var canonical int64
	if err := s.pool.QueryRow(ctx, `SELECT canonical_tid FROM teacher_aliases WHERE alias_tid = $1`, tid).Scan(&canonical); err == nil && canonical > 0 {
		return canonical
	}
	return tid
}

func (s *Store) aliasMap(ctx context.Context) (map[int64]int64, bool) {
	c := &s.aliases
	c.mu.RLock()
	m, fresh := c.m, c.m != nil && time.Since(c.loaded) < aliasTTL
	c.mu.RUnlock()
	if fresh {
		return m, true
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m != nil && time.Since(c.loaded) < aliasTTL { // refreshed while we waited
		return c.m, true
	}
	if time.Now().Before(c.retryAt) { // a refresh just failed: serve stale/fallback, don't pile up
		return c.m, c.m != nil
	}
	next, err := s.loadAliases(ctx)
	if err != nil {
		c.retryAt = time.Now().Add(5 * time.Second)
		return c.m, c.m != nil
	}
	c.m, c.loaded = next, time.Now()
	return next, true
}

func (s *Store) loadAliases(ctx context.Context) (map[int64]int64, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT alias_tid, canonical_tid FROM teacher_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]int64)
	for rows.Next() {
		var alias, canonical int64
		if err := rows.Scan(&alias, &canonical); err != nil {
			return nil, err
		}
		if canonical > 0 {
			out[alias] = canonical
		}
	}
	return out, rows.Err()
}

// isTeacherAlias reports whether tid has been merged into another canonical teacher.
func isTeacherAlias(ctx context.Context, q querier, tid int64) bool {
	var canonical int64
	return q.QueryRow(ctx, `SELECT canonical_tid FROM teacher_aliases WHERE alias_tid = $1`, tid).Scan(&canonical) == nil && canonical > 0
}

// MergeDuplicateTeachers idempotently merges each approved (alias -> canonical) pair inside its
// own transaction, recording a permanent redirect row in teacher_aliases before removing the
// duplicate teachers row. All courses, comments, ratings, GPA reports, and views are preserved.
func (s *Store) MergeDuplicateTeachers(ctx context.Context, pairs []TeacherMergePair) (int, error) {
	merged := 0
	for _, p := range pairs {
		if p.CanonicalTID <= 0 || p.AliasTID <= 0 || p.CanonicalTID == p.AliasTID {
			continue
		}
		did, err := s.mergeOneTeacherPair(ctx, p)
		if err != nil {
			return merged, err
		}
		if did {
			merged++
		}
	}
	return merged, nil
}

func (s *Store) mergeOneTeacherPair(ctx context.Context, p TeacherMergePair) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	// Already recorded as an alias -> skip (idempotent).
	var existing int64
	if err := tx.QueryRow(ctx, `SELECT canonical_tid FROM teacher_aliases WHERE alias_tid = $1`, p.AliasTID).Scan(&existing); err == nil {
		return false, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}

	type tSnap struct {
		upScore     *float64
		upCount     int
		upRoll      *float64
		upComm      int
		locScoreSum float64
		locCount    int
		locRollYes  int
		locRollNo   int
		locComm     int
		views       int64
		detSynced   bool
		commSynced  bool
	}
	loadSnap := func(tid int64) (tSnap, bool, error) {
		var sn tSnap
		err := tx.QueryRow(ctx, `
			SELECT
				upstream_score, upstream_rating_count, upstream_roll_call_rate, upstream_comment_count,
				local_score_sum, local_rating_count, local_roll_call_yes, local_roll_call_no, local_comment_count,
				view_count, detail_synced, comments_synced
			FROM teachers WHERE tid = $1 FOR UPDATE
		`, tid).Scan(
			&sn.upScore, &sn.upCount, &sn.upRoll, &sn.upComm,
			&sn.locScoreSum, &sn.locCount, &sn.locRollYes, &sn.locRollNo, &sn.locComm,
			&sn.views, &sn.detSynced, &sn.commSynced,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return sn, false, nil
		}
		return sn, err == nil, err
	}

	// Lock in deterministic tid order to avoid deadlocks.
	firstTID, secondTID := p.CanonicalTID, p.AliasTID
	if secondTID < firstTID {
		firstTID, secondTID = secondTID, firstTID
	}
	sn1, ok1, err := loadSnap(firstTID)
	if err != nil {
		return false, err
	}
	sn2, ok2, err := loadSnap(secondTID)
	if err != nil {
		return false, err
	}
	if !ok1 || !ok2 {
		return false, nil
	}
	keep, drop := sn1, sn2
	if firstTID != p.CanonicalTID {
		keep, drop = sn2, sn1
	}

	// Weighted merge of upstream baseline metrics.
	mergedUpCount := keep.upCount + drop.upCount
	var mergedUpScore *float64
	if keep.upScore != nil && keep.upCount > 0 && drop.upScore != nil && drop.upCount > 0 {
		v := math.Round(((*keep.upScore*float64(keep.upCount)+*drop.upScore*float64(drop.upCount))/float64(mergedUpCount))*100) / 100
		mergedUpScore = &v
	} else if keep.upScore != nil && keep.upCount > 0 {
		v := *keep.upScore
		mergedUpScore = &v
	} else if drop.upScore != nil && drop.upCount > 0 {
		v := *drop.upScore
		mergedUpScore = &v
	} else if keep.upScore != nil {
		v := *keep.upScore
		mergedUpScore = &v
	} else if drop.upScore != nil {
		v := *drop.upScore
		mergedUpScore = &v
	}

	var mergedUpRoll *float64
	if keep.upRoll != nil && keep.upCount > 0 && drop.upRoll != nil && drop.upCount > 0 {
		v := math.Round(((*keep.upRoll*float64(keep.upCount)+*drop.upRoll*float64(drop.upCount))/float64(mergedUpCount))*10) / 10
		mergedUpRoll = &v
	} else if keep.upRoll != nil {
		v := *keep.upRoll
		mergedUpRoll = &v
	} else if drop.upRoll != nil {
		v := *drop.upRoll
		mergedUpRoll = &v
	}

	// Migrate child records from alias_tid -> canonical_tid.
	if _, err := tx.Exec(ctx, `UPDATE comments SET tid = $1 WHERE tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE teacher_courses SET teacher_tid = $1 WHERE teacher_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE gpa_reports SET teacher_tid = $1 WHERE teacher_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE submissions SET target_tid = $1 WHERE target_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	// Preserve unique (tid, voter_hash) ratings without error on overlap.
	if _, err := tx.Exec(ctx, `
		INSERT INTO teacher_ratings (tid, voter_hash, score, roll_call, created_at, updated_at)
		SELECT $1, voter_hash, score, roll_call, created_at, updated_at
		FROM teacher_ratings WHERE tid = $2
		ON CONFLICT (tid, voter_hash) DO NOTHING
	`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM teacher_ratings WHERE tid = $1`, p.AliasTID); err != nil {
		return false, err
	}

	// Merge recent_queries teacher entry if present.
	aliasKey := strconv.FormatInt(p.AliasTID, 10)
	canonKey := strconv.FormatInt(p.CanonicalTID, 10)
	var rqName, rqCollege string
	var rqHits int64
	var rqLast time.Time
	if qErr := tx.QueryRow(ctx, `
		SELECT name, college, hit_count, last_hit_at
		FROM recent_queries WHERE kind = 'teacher' AND item_key = $1
	`, aliasKey).Scan(&rqName, &rqCollege, &rqHits, &rqLast); qErr == nil {
		if _, err := tx.Exec(ctx, `
			INSERT INTO recent_queries (kind, item_key, tid, name, college, hit_count, last_hit_at)
			VALUES ('teacher', $1, $2, $3, $4, $5, $6)
			ON CONFLICT (kind, item_key) DO UPDATE SET
				hit_count = recent_queries.hit_count + EXCLUDED.hit_count,
				last_hit_at = GREATEST(recent_queries.last_hit_at, EXCLUDED.last_hit_at)
		`, canonKey, p.CanonicalTID, rqName, rqCollege, rqHits, rqLast); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM recent_queries WHERE kind = 'teacher' AND item_key = $1`, aliasKey); err != nil {
			return false, err
		}
	}

	// Flatten any existing alias chains that pointed at alias_tid.
	if _, err := tx.Exec(ctx, `UPDATE teacher_aliases SET canonical_tid = $1 WHERE canonical_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}

	// Compute merged comment count & effective display metrics.
	var dbUpComm, dbLocComm int
	_ = tx.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE source = 'upstream' AND status = 'visible'),
			COUNT(*) FILTER (WHERE source = 'local' AND status = 'visible')
		FROM comments WHERE tid = $1
	`, p.CanonicalTID).Scan(&dbUpComm, &dbLocComm)

	mergedUpComm := keep.upComm + drop.upComm
	if dbUpComm > mergedUpComm {
		mergedUpComm = dbUpComm
	}
	mergedLocSum := keep.locScoreSum + drop.locScoreSum
	mergedLocCount := keep.locCount + drop.locCount
	mergedLocYes := keep.locRollYes + drop.locRollYes
	mergedLocNo := keep.locRollNo + drop.locRollNo
	mergedLocComm := keep.locComm + drop.locComm
	if dbLocComm > mergedLocComm {
		mergedLocComm = dbLocComm
	}

	effScore, effCount, effRoll, effComm := computeEffective(
		mergedUpScore, mergedUpCount, mergedUpRoll, mergedUpComm,
		mergedLocSum, mergedLocCount, mergedLocYes, mergedLocNo, mergedLocComm,
	)

	// Record permanent alias redirect and remove the duplicate teachers row.
	if _, err := tx.Exec(ctx, `
		INSERT INTO teacher_aliases (alias_tid, canonical_tid, reason)
		VALUES ($1, $2, $3)
	`, p.AliasTID, p.CanonicalTID, p.Reason); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM teachers WHERE tid = $1`, p.AliasTID); err != nil {
		return false, err
	}

	_, err = tx.Exec(ctx, `
		UPDATE teachers SET
			upstream_score = $2,
			upstream_rating_count = $3,
			upstream_roll_call_rate = $4,
			upstream_comment_count = $5,
			local_score_sum = $6,
			local_rating_count = $7,
			local_roll_call_yes = $8,
			local_roll_call_no = $9,
			local_comment_count = $10,
			effective_score = $11,
			effective_rating_count = $12,
			effective_roll_call_rate = $13,
			effective_comment_count = $14,
			view_count = $15,
			detail_synced = $16,
			comments_synced = $17,
			updated_at = now()
		WHERE tid = $1
	`, p.CanonicalTID,
		mergedUpScore, mergedUpCount, mergedUpRoll, mergedUpComm,
		mergedLocSum, mergedLocCount, mergedLocYes, mergedLocNo, mergedLocComm,
		effScore, effCount, effRoll, effComm,
		keep.views+drop.views,
		keep.detSynced || drop.detSynced,
		keep.commSynced && drop.commSynced && (dbUpComm >= mergedUpComm),
	)
	if err != nil {
		return false, err
	}

	return true, tx.Commit(ctx)
}
