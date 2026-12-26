import { memo } from 'react';
import { ArrowUpRight } from 'lucide-react';
import { Link } from 'react-router-dom';
import { gpaColor } from '../lib/colorScale';
import { useTheme } from '../lib/theme';
import type { CourseHit } from '../lib/types';

function formatCredits(credits?: number | null): string {
  if (credits == null || !Number.isFinite(credits)) return '';
  return `${credits.toFixed(1)}学分`;
}

function CourseGrid({ courses }: { courses: CourseHit[] }) {
  const { dark } = useTheme();
  return (
    <div className="course-grid">
      {courses.map((course) => {
        const metaParts: string[] = [];
        if (course.credits != null) metaParts.push(formatCredits(course.credits));
        if (course.generalGroup) {
          metaParts.push(course.generalGroup);
        } else if (course.college) {
          metaParts.push(course.college);
        }
        const badgeTag = course.certTypes?.[0] || (course.generalBadge === '通识核心课程' ? '通识核心' : course.programTags?.[0]);
        return (
          <Link key={course.id} to={`/course/${encodeURIComponent(course.name)}`} className="course-chip">
            <span className="course-name">{course.name}</span>
            <ArrowUpRight size={14} />
            {(metaParts.length > 0 || badgeTag) && (
              <span className="course-chip-meta">
                {badgeTag && <span className="course-mini-badge">{badgeTag}</span>}
                <span className="course-chip-meta-text">{metaParts.join(' · ')}</span>
              </span>
            )}
            <span className="course-average tabular" style={{ color: course.avgGpa != null ? gpaColor(course.avgGpa, dark) : undefined }}>
              {course.avgGpa != null ? course.avgGpa.toFixed(2) : '—'}
            </span>
            <span className="course-count">
              {course.gpaTeacherCount && course.gpaTeacherCount > 0
                ? `${course.gpaTeacherCount} 位老师`
                : course.teacherCount > 0
                  ? `${course.teacherCount} 位开课老师`
                  : course.code || '暂无绩点'}
            </span>
          </Link>
        );
      })}
    </div>
  );
}

export default memo(CourseGrid);
