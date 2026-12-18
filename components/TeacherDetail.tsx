'use client';

import { useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import CommentSection from './CommentSection';
import type { CourseGpa, TeacherDetail as TeacherDetailData } from '@/lib/types';
import { apiError, isTeacherDetail, label, readJson } from '@/lib/apiClient';
import { gpaNum, rgbToCss, scaleColor, scoreNum, scoreT, useThemeScale, type Rgb } from '@/lib/colorScale';
import { clientCacheGet, clientCacheSet } from '@/lib/clientCache';
import { prefetch } from '@/lib/prefetch';
import { useHoverPrefetch } from '@/lib/useHoverPrefetch';

type State =
  | { status: 'loading' }
  | { status: 'ready'; d: TeacherDetailData }
  | { status: 'error'; message: string; is404: boolean };

const CACHE_TTL_MS = 5 * 60 * 1000;

function BackBar() {
  const router = useRouter();

  function goBack() {
    if (window.history.length > 1) {
      window.history.back();
      return;
    }
    router.push('/');
  }

  return (
    <button className="back-bar" type="button" onClick={goBack} aria-label="返回上一页">
      <span className="back-bar-icon" aria-hidden="true">←</span>
      <span>返回上一页</span>
    </button>
  );
}

/** 课程 chip: 一律新标签页打开, 不会再回到本页, 所以悬停和按下都值得预取。 */
function CourseChip({
  course,
  index,
  relT,
  stops,
}: {
  course: CourseGpa;
  index: number;
  relT: number | null;
  stops: Rgb[] | null;
}) {
  const gpaUrl = `/api/gpa?course=${encodeURIComponent(course.name)}`;
  const ref = useHoverPrefetch<HTMLAnchorElement>(gpaUrl, index);
  const chipColor = stops && relT !== null ? rgbToCss(scaleColor(relT, stops)) : undefined;

  return (
    <Link
      className="course-chip course-chip-link"
      href={`/course?course=${encodeURIComponent(course.name)}`}
      target="_blank"
      rel="noreferrer"
      title={`新标签页查「${label(course.name)}」的绩点`}
      data-prefetch-url={gpaUrl}
      ref={ref}
      onPointerDown={() => prefetch(gpaUrl)}
    >
      <span className="course-chip-name">{course.name}</span>
      <span className="course-chip-gpa" style={chipColor ? { color: chipColor } : undefined}>
        {course.gpa}
      </span>
      {course.count && <span className="course-chip-count">{course.count} 人</span>}
    </Link>
  );
}

export default function TeacherDetail({ tid }: { tid: string }) {
  // 惰性初始化: 命中缓存(含 lib/prefetch.ts 的悬停预取)时首帧就渲染成品内容,
  // 否则会先闪一帧骨架屏再切到数据。服务端渲染时 clientCache 为空, 仍是 loading。
  const [state, setState] = useState<State>(() => {
    const cached = clientCacheGet<TeacherDetailData>(`teacher:${tid}`);
    return cached ? { status: 'ready', d: cached } : { status: 'loading' };
  });
  const stops = useThemeScale();

  useEffect(() => {
    let alive = true;
    // 在 effect 作用域里声明: fetch 在异步分支里才发起, 清理函数也要能拿到它
    let controller: AbortController | null = null;
    const key = `teacher:${tid}`;

    (async () => {
      const cached = clientCacheGet<TeacherDetailData>(key);
      if (cached) {
        setState({ status: 'ready', d: cached });
        document.title = `${cached.name} · ${cached.college} · 查老师`;
        return;
      }
      setState({ status: 'loading' });
      // 控制器在真正发请求时才创建: 命中缓存时创建再 abort 只是白做一次
      controller = new AbortController();
      try {
        const res = await fetch(`/api/teacher/${tid}`, { signal: controller.signal });
        const data = await readJson(res);
        if (!alive) return;
        if (!res.ok) {
          setState({ status: 'error', message: apiError(data, '加载失败'), is404: res.status === 404 });
          return;
        }
        if (!isTeacherDetail(data)) {
          setState({ status: 'error', message: '服务返回了无效的老师数据', is404: false });
          return;
        }
        clientCacheSet(key, data, CACHE_TTL_MS);
        setState({ status: 'ready', d: data });
        document.title = `${data.name} · ${data.college} · 查老师`;
        window.dispatchEvent(new Event('recent-queries-updated'));
      } catch (err) {
        if (!alive) return;
        if (err instanceof DOMException && err.name === 'AbortError') return;
        setState({ status: 'error', message: '网络异常, 请重试', is404: false });
      }
    })();

    return () => {
      alive = false;
      // 只有请求仍在途且马上不会再被复用(切换 tid / 真离开)时才中断。
      // 不做「页面卸载一律 abort」: 那样连预取刚拿到的响应也会被掐断, 预取就白做了;
      // 让在途请求自然完成即可, 客户端缓存与浏览器缓存都会留下结果。
      if (document.visibilityState !== 'hidden') controller?.abort();
    };
  }, [tid]);

  if (state.status === 'loading') {
    return (
      <>
        <BackBar />
        <div aria-busy="true" aria-label="加载老师详情">
          <section className="panel" aria-hidden="true">
            <div className="teacher-header-top">
              <div style={{ flex: 1 }}>
                {/* 姓名条按真实中文名宽度(2-4字)定宽, 不要用百分比——在宽容器里会撑得巨大 */}
                <div className="skeleton" style={{ width: 100, height: 32 }} />
                <div className="skeleton" style={{ width: 190, height: 18, marginTop: 10 }} />
              </div>
              <div className="skeleton" style={{ width: 72, height: 56, borderRadius: 12 }} />
            </div>
            <div className="stats">
              {[0, 1, 2].map((i) => (
                <div className="stat" key={i}>
                  <div className="skeleton" style={{ width: 48, height: 22 }} />
                  <div className="skeleton" style={{ width: 60, height: 14, marginTop: 6 }} />
                </div>
              ))}
            </div>
          </section>
          <section className="panel" aria-hidden="true">
            <div className="skeleton" style={{ width: 120, height: 20, marginBottom: 14 }} />
            <div className="course-grid">
              {[0, 1, 2, 3].map((i) => (
                <div className="skeleton" key={i} style={{ height: 90, borderRadius: 10 }} />
              ))}
            </div>
          </section>
        </div>
      </>
    );
  }

  if (state.status === 'error') {
    return (
      <>
        <BackBar />
        <section className="empty panel">
          <h1>{state.is404 ? '没有找到这位老师' : '出错了'}</h1>
          <p>
            {state.is404
              ? '该老师可能不存在或已被删除。'
              : '可能是上游 chalaoshi.de 暂时无法访问(需要科学上网或域名已更换)。'}
          </p>
          <p style={{ color: 'var(--muted)', fontSize: 13 }}>{state.message}</p>
          <p>
            <Link className="btn" href="/">
              返回搜索
            </Link>
          </p>
        </section>
      </>
    );
  }

  const d = state.d;

  // 综合评分: 0-10 分制绝对动态色
  const scoreTVal = scoreT(d.score);
  const scoreColor = stops && scoreTVal !== null ? rgbToCss(scaleColor(scoreTVal, stops)) : undefined;

  // 各课程绩点: 相对本老师全部课程的区间取色(同一色阶, 便于对比给分)
  const courseGpaNums = d.courses.map((c) => gpaNum(c.gpa)).filter((n) => n >= 0);
  const courseMin = courseGpaNums.length ? Math.min(...courseGpaNums) : null;
  const courseMax = courseGpaNums.length ? Math.max(...courseGpaNums) : null;
  const courseRange = courseMin !== null && courseMax !== null ? courseMax - courseMin : 0;

  return (
    <>
      <BackBar />

      <section className="panel">
        <div className="teacher-header-top">
          <div>
            <h1 className="teacher-name">{d.name}</h1>
            <p className="teacher-college">{d.college}</p>
          </div>
          <div className="teacher-score">
            <span
              className={`score-big${scoreNum(d.score) === null ? ' na' : ''}`}
              style={scoreColor ? { color: scoreColor } : undefined}
            >
              {d.score}
            </span>
            <span className="teacher-score-label">综合评分</span>
          </div>
        </div>

        <div className="stats">
          <div className="stat">
            <span className="stat-num">{d.ratingCount}</span>
            <span className="stat-label">人参与评分</span>
          </div>
          <div className="stat">
            <span className="stat-num">{d.rollCallRate}</span>
            <span className="stat-label">认为老师会点名</span>
          </div>
          <div className="stat">
            <span className="stat-num">{d.commentCount}</span>
            <span className="stat-label">条评论</span>
          </div>
        </div>
      </section>

      {d.courses.length > 0 && (
        <section className="panel">
          <h2 className="section-title">课程绩点</h2>
          <span className="visually-hidden">格式: 平均绩点 / 人数</span>
          <div className="course-grid">
            {d.courses.map((c, i) => (
              <CourseChip
                key={c.name}
                course={c}
                index={i}
                relT={
                  stops && courseRange > 0 && courseMin !== null && gpaNum(c.gpa) >= 0
                    ? (gpaNum(c.gpa) - courseMin) / courseRange
                    : null
                }
                stops={stops}
              />
            ))}
          </div>
        </section>
      )}

      <CommentSection key={tid} tid={tid} />
    </>
  );
}
