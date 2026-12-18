'use client';

import Link from 'next/link';
import type { GpaRow } from '@/lib/types';
import { gpaNum, rgbToCss, scaleColor, useThemeScale } from '@/lib/colorScale';
import { label } from '@/lib/apiClient';
import { useHoverPrefetch } from '@/lib/useHoverPrefetch';

/** 单行: 独立组件才能为每行使用 ref(钩子不能写在 map 回调里) */
function GpaRankRow({
  row,
  index,
  color,
}: {
  row: GpaRow;
  index: number;
  color: string | undefined;
}) {
  const v = gpaNum(row.gpa);
  // 点老师名会跳到搜索页并立刻发起一次搜索, 提前预热这条查询
  const searchUrl = `/api/search?q=${encodeURIComponent(row.teacher)}`;
  const ref = useHoverPrefetch<HTMLAnchorElement>(searchUrl, index);

  return (
    <li style={{ animationDelay: `${Math.min(index * 30, 240)}ms` }}>
      <Link
        className="gpa-rank-link"
        href={`/?q=${encodeURIComponent(row.teacher)}`}
        title={`查看 ${label(row.teacher)} 的教评`}
        data-prefetch-url={searchUrl}
        ref={ref}
      >
        <span className={`gpa-rank-pos${index < 3 ? ' top' : ''}`}>{index + 1}</span>
        <span className="gpa-rank-info">
          <span className="gpa-rank-teacher">{row.teacher}</span>
          <span className="gpa-rank-count">{row.count ? `${row.count} 人上报` : '无上报人数'}</span>
        </span>
        <span className={`gpa-rank-val${v < 0 ? ' empty' : ''}`} style={color ? { color } : undefined}>
          {row.gpa || '—'}
        </span>
      </Link>
    </li>
  );
}

export default function GpaTable({ rows, course = '' }: { rows: GpaRow[]; course?: string }) {
  const sorted = [...rows].sort((a, b) => gpaNum(b.gpa) - gpaNum(a.gpa));
  const nums = sorted.map((r) => gpaNum(r.gpa)).filter((n) => n >= 0);
  const max = nums.length ? Math.max(...nums) : null;
  const min = nums.length ? Math.min(...nums) : null;
  const range = max !== null && min !== null ? max - min : 0;

  // 动态色阶: 读取主题 tokens, 按数据区间插值取色
  const stops = useThemeScale();

  const colorFor = (v: number): string | undefined => {
    if (!stops || range <= 0 || max === null || min === null) return undefined;
    return rgbToCss(scaleColor((v - min) / range, stops));
  };

  return (
    <section className="panel">
      <div className="section-head">
        <h2 className="section-title">{course ? `「${course}」任课老师` : '任课老师'}</h2>
        <span className="section-count">{rows.length} 位老师</span>
      </div>
      <span className="visually-hidden">按平均绩点从高到低排列, 点老师名查看其评价</span>

      {sorted.length === 0 ? (
        <p className="results-count">这门课还没有绩点数据。</p>
      ) : (
        <ol className="gpa-rank">
          {sorted.map((r, i) => {
            const v = gpaNum(r.gpa);
            return <GpaRankRow key={`${r.teacher}-${r.gpa}-${i}`} row={r} index={i} color={v >= 0 ? colorFor(v) : undefined} />;
          })}
        </ol>
      )}
    </section>
  );
}
