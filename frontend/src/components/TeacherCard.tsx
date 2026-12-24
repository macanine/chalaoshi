import { memo, useEffect, useRef } from 'react';
import { Link } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Sparkles } from 'lucide-react';
import type { TeacherHit } from '../lib/types';
import { prefetchTeacherPage } from '../lib/boot';
import ScoreBadge from './ScoreBadge';

/** Pointer must rest this long before a hover prefetch fires, so sweeping across a grid costs nothing. */
const HOVER_INTENT_MS = 100;

function TeacherCard({ teacher }: { teacher: TeacherHit }) {
  const qc = useQueryClient();
  const hoverTimer = useRef<number | null>(null);
  const tid = teacher.tid;

  function clearHover() {
    if (hoverTimer.current !== null) {
      window.clearTimeout(hoverTimer.current);
      hoverTimer.current = null;
    }
  }

  // Focus / touch are explicit intent: prefetch right away.
  function prefetchNow() {
    clearHover();
    prefetchTeacherPage(qc, tid);
  }

  function onEnter() {
    clearHover();
    hoverTimer.current = window.setTimeout(() => {
      hoverTimer.current = null;
      prefetchTeacherPage(qc, tid);
    }, HOVER_INTENT_MS);
  }

  useEffect(() => clearHover, []);

  return (
    <div
      className="teacher-card"
      onMouseEnter={onEnter}
      onMouseLeave={clearHover}
      onFocus={prefetchNow}
      onTouchStart={prefetchNow}
    >
      <Link to={`/teacher/${teacher.tid}`} className="teacher-card-link">
        <div className="teacher-card-top">
          <div style={{ minWidth: 0 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <span className="teacher-card-name">{teacher.name}</span>
              {teacher.title && <span className="badge badge-neutral">{teacher.title}</span>}
              {teacher.source === 'local' && (
                <span className="badge badge-warm">
                  <Sparkles size={10} /> 新收录
                </span>
              )}
            </div>
            <div className="teacher-card-college">{teacher.college || '浙江大学'}</div>
          </div>
          <ScoreBadge score={teacher.score} size="sm" />
        </div>
      </Link>

      {teacher.topCourses && teacher.topCourses.length > 0 && (
        <div className="teacher-card-courses">
          {teacher.topCourses.slice(0, 2).map((c) => (
            <Link
              key={c}
              to={`/course/${encodeURIComponent(c)}`}
              className="mini-course-tag"
              title={c}
            >
              {c}
            </Link>
          ))}
        </div>
      )}

      <div className="teacher-card-meta tabular">
        <span>
          {teacher.ratingCount ?? 0} 评分 · {teacher.commentCount ?? 0} 评价
        </span>
        {teacher.rollCallRate && teacher.rollCallRate !== '数据不足' && (
          <span style={{ color: 'var(--ink-muted)' }}>点名 {teacher.rollCallRate}</span>
        )}
      </div>
    </div>
  );
}

export default memo(TeacherCard);
