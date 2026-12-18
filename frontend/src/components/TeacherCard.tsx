import { Link } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Sparkles } from 'lucide-react';
import type { TeacherHit } from '../lib/types';
import { api } from '../lib/api';
import ScoreBadge from './ScoreBadge';

export default function TeacherCard({ teacher }: { teacher: TeacherHit }) {
  const qc = useQueryClient();

  function prefetchDetail() {
    void qc.prefetchQuery({
      queryKey: ['teacher', teacher.tid],
      queryFn: () => api.getTeacher(teacher.tid),
      staleTime: 60 * 1000,
    });
  }

  return (
    <div className="teacher-card" onMouseEnter={prefetchDetail} onFocus={prefetchDetail}>
      <Link to={`/teacher/${teacher.tid}`} style={{ display: 'block' }}>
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
