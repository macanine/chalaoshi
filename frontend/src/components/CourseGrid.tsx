import { memo } from 'react';
import { ArrowUpRight } from 'lucide-react';
import { Link } from 'react-router-dom';
import { gpaColor } from '../lib/colorScale';
import { useTheme } from '../lib/theme';
import type { CourseHit } from '../lib/types';

function CourseGrid({ courses }: { courses: CourseHit[] }) {
  const { dark } = useTheme();
  return (
    <div className="course-grid">
      {courses.map((course) => (
        <Link key={course.id} to={`/course/${encodeURIComponent(course.name)}`} className="course-chip">
          <span className="course-name">{course.name}</span>
          <ArrowUpRight size={14} />
          <span className="course-average tabular" style={{ color: course.avgGpa != null ? gpaColor(course.avgGpa, dark) : undefined }}>
            {course.avgGpa != null ? course.avgGpa.toFixed(2) : '—'}
          </span>
          <span className="course-count">{course.teacherCount} 位老师</span>
        </Link>
      ))}
    </div>
  );
}

export default memo(CourseGrid);
