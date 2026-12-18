import Link from 'next/link';
import type { TeacherHit } from '@/lib/types';
import { useHoverPrefetch } from '@/lib/useHoverPrefetch';
import ScoreBadge from './ScoreBadge';

export default function TeacherCard({ teacher, index = 0 }: { teacher: TeacherHit; index?: number }) {
  const detailUrl = `/api/teacher/${teacher.tid}`;
  // 悬停/聚焦时预取详情数据, 点击后直接命中 clientCache 渲染成品, 而不是先看骨架屏再等 3 至 7 秒。
  // 只对列表最前面的几张生效(见 lib/prefetch.ts 的配额), 后面的等真正点击时再取。
  const ref = useHoverPrefetch<HTMLAnchorElement>(detailUrl, index);

  return (
    <Link className="teacher-card" href={`/teacher/${teacher.tid}`} data-prefetch-url={detailUrl} ref={ref}>
      <div>
        <div className="teacher-card-name">{teacher.name}</div>
        <div className="teacher-card-college">{teacher.college || '—'}</div>
      </div>
      <ScoreBadge score={teacher.score} />
    </Link>
  );
}
