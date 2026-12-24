import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { AnimatePresence, motion, useMotionTemplate, useMotionValue, useSpring } from 'motion/react';
import { Plus, Search, X } from 'lucide-react';
import { api, isNotFound } from '../lib/api';
import { prefetchTeacherPage } from '../lib/boot';
import { usePageMeta } from '../lib/pageMeta';
import { gpaColor, gpaNum, scaleColor, splitGpaDisplay } from '../lib/colorScale';
import { useTheme } from '../lib/theme';
import { HeroBrandLockup } from '../components/BrandMark';
import CourseGrid from '../components/CourseGrid';
import HeroHorizon from '../components/HeroHorizon';
import HighlightText from '../components/HighlightText';
import ScoreBadge from '../components/ScoreBadge';
import AddEntityModal from '../components/AddEntityModal';
import { CourseGridSkeleton } from '../components/Skeletons';
import { ErrorState } from '../components/StateViews';

type RowSort = 'gpa' | 'score' | 'count';

/**
 * Isolated course search box owning all per-keystroke state so typing never re-renders
 * the 36-card CourseGrid or the GPA leaderboard below.
 */
function CourseSearchBox({ selectedCourse }: { selectedCourse: string }) {
  const navigate = useNavigate();
  const wrapRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const composingRef = useRef(false);

  const [query, setQuery] = useState(selectedCourse);
  const [debounced, setDebounced] = useState(selectedCourse);
  const [dropdownOpen, setDropdownOpen] = useState(false);
  const [activeIdx, setActiveIdx] = useState(-1);

  useEffect(() => {
    setQuery(selectedCourse);
    setDebounced(selectedCourse);
    setDropdownOpen(false);
    setActiveIdx(-1);
  }, [selectedCourse]);

  useEffect(() => {
    if (composingRef.current) return;
    const trimmed = query.trim();
    if (!trimmed) {
      setDebounced('');
      setActiveIdx(-1);
      return;
    }
    const t = setTimeout(() => {
      setDebounced(trimmed);
      setActiveIdx(-1);
    }, 100);
    return () => clearTimeout(t);
  }, [query]);

  useEffect(() => {
    function handleOutside(e: MouseEvent) {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setDropdownOpen(false);
      }
    }
    document.addEventListener('mousedown', handleOutside);
    return () => document.removeEventListener('mousedown', handleOutside);
  }, []);

  const {
    data: suggestCourses,
    isFetching: suggestLoading,
    isError: suggestError,
    error: suggestErr,
    refetch: refetchSuggest,
  } = useQuery({
    queryKey: ['courses-suggest', debounced],
    queryFn: ({ signal }) => api.listCourses(debounced, 12, { signal }),
    enabled: dropdownOpen && debounced.length > 0,
    placeholderData: keepPreviousData,
    staleTime: 60 * 1000,
  });

  const courseSuggestList = suggestCourses?.courses ?? [];

  function pickCourse(name: string) {
    setDropdownOpen(false);
    inputRef.current?.blur();
    navigate(`/course/${encodeURIComponent(name)}`);
  }

  function onInputKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    if (!dropdownOpen || !debounced) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      setDropdownOpen(false);
      setActiveIdx(-1);
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (courseSuggestList.length > 0) {
        setActiveIdx((i) => (i + 1) % courseSuggestList.length);
      }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (courseSuggestList.length > 0) {
        setActiveIdx((i) => (i <= 0 ? courseSuggestList.length - 1 : i - 1));
      }
    } else if (e.key === 'Home') {
      e.preventDefault();
      if (courseSuggestList.length > 0) setActiveIdx(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      if (courseSuggestList.length > 0) setActiveIdx(courseSuggestList.length - 1);
    } else if (e.key === 'Enter' && activeIdx >= 0 && courseSuggestList[activeIdx]) {
      e.preventDefault();
      pickCourse(courseSuggestList[activeIdx].name);
    }
  }

  return (
    <div
      className="super-search-wrap"
      ref={wrapRef}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
          setDropdownOpen(false);
        }
      }}
    >
      <form
        className="super-search-box"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          if (activeIdx >= 0 && courseSuggestList[activeIdx]) {
            pickCourse(courseSuggestList[activeIdx].name);
            return;
          }
          const trimmed = query.trim();
          if (!trimmed) return;
          // If the query matches an alias/abbreviation (e.g. "毛概" -> 毛泽东思想...), open the top matched canonical course!
          if (courseSuggestList.length > 0 && courseSuggestList[0].name !== trimmed) {
            const exact = courseSuggestList.find((c) => c.name.toLowerCase() === trimmed.toLowerCase());
            pickCourse((exact ?? courseSuggestList[0]).name);
            return;
          }
          pickCourse(trimmed);
        }}
      >
        <Search size={18} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
        <input
          ref={inputRef}
          className="super-search-input"
          type="search"
          enterKeyHint="search"
          value={query}
          onFocus={() => setDropdownOpen(true)}
          onKeyDown={onInputKeyDown}
          onChange={(e) => {
            setQuery(e.target.value);
            setDropdownOpen(true);
          }}
          onCompositionStart={() => {
            composingRef.current = true;
          }}
          onCompositionEnd={(e) => {
            composingRef.current = false;
            const val = e.currentTarget.value;
            setQuery(val);
            setDebounced(val.trim());
          }}
          placeholder="搜课程或简称，如微甲、毛概、ADS…"
          aria-label="搜索课程绩点"
          autoComplete="off"
          spellCheck={false}
        />
        {query && (
          <button
            type="button"
            className="icon-btn"
            aria-label="清除搜索"
            style={{ width: 30, height: 30, border: 'none', background: 'transparent' }}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setQuery('');
              setDebounced('');
              setDropdownOpen(false);
              setActiveIdx(-1);
              if (selectedCourse) navigate('/course');
              inputRef.current?.focus();
            }}
          >
            <X size={15} />
          </button>
        )}
        <button type="submit" className="btn btn-primary search-submit-btn">
          查绩点
        </button>
      </form>

      <AnimatePresence>
        {dropdownOpen && debounced && (
          <motion.div
            className="search-dropdown"
            role="listbox"
            style={{ transformOrigin: 'top center' }}
            initial={{ opacity: 0, y: -6, scale: 0.986 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -5, scale: 0.988 }}
            transition={{ duration: 0.14, ease: [0.22, 1, 0.36, 1] }}
          >
            {courseSuggestList.length === 0 && suggestError ? (
              <ErrorState compact error={suggestErr} onRetry={() => void refetchSuggest()} retrying={suggestLoading} />
            ) : suggestLoading && courseSuggestList.length === 0 ? (
              <div style={{ padding: '10px 12px', display: 'flex', flexDirection: 'column', gap: 10 }}>
                {[0, 1, 2].map((i) => (
                  <div key={i} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <div className="skeleton" style={{ width: 150, height: 14 }} />
                    <div className="skeleton" style={{ width: 64, height: 14 }} />
                  </div>
                ))}
              </div>
            ) : courseSuggestList.length > 0 ? (
              <>
                <div className="search-dropdown-body">
                  <div className="dropdown-group-label">匹配课程</div>
                  {courseSuggestList.map((c, idx) => (
                    <button
                      key={c.id}
                      type="button"
                      role="option"
                      aria-selected={idx === activeIdx}
                      className={`dropdown-item ${idx === activeIdx ? 'selected' : ''}`}
                      onMouseDown={(e) => e.preventDefault()}
                      onMouseEnter={() => setActiveIdx(idx)}
                      onClick={() => pickCourse(c.name)}
                    >
                      <div className="dropdown-item-title" style={{ minWidth: 0 }}>
                        <HighlightText text={c.name} query={debounced} />
                      </div>
                      <span
                        className="tabular"
                        style={{
                          fontSize: 12,
                          color: 'var(--ink-muted)',
                          flexShrink: 0,
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 6,
                        }}
                      >
                        {idx === activeIdx && <span className="dropdown-enter-kbd">↵</span>}
                        {c.variantCount && c.variantCount > 1 ? (
                          <span className="course-variant-pill">{c.variantCount}版本</span>
                        ) : null}
                        {c.teacherCount} 师{c.avgGpa != null ? ` · ${c.avgGpa.toFixed(2)}` : ''}
                      </span>
                    </button>
                  ))}
                </div>
                <div className="search-dropdown-foot">
                  <span>↑↓ 选择 · Enter 直达</span>
                  <span>共匹配 {courseSuggestList.length} 门课程</span>
                </div>
              </>
            ) : (
              <div style={{ padding: '16px 12px', textAlign: 'center', fontSize: 13, color: 'var(--ink-muted)' }}>
                按回车直接查询「{debounced}」绩点
              </div>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

export default function CoursesPage() {
  const { name: paramName } = useParams();
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { dark } = useTheme();
  const qc = useQueryClient();

  const queryCourse = (searchParams.get('course') || '').trim();
  const selectedCourse = (paramName || queryCourse).trim();
  const [rowSort, setRowSort] = useState<RowSort>('gpa');
  const [rowFilter, setRowFilter] = useState('');
  const [addModalOpen, setAddModalOpen] = useState(false);

  // Canonicalize legacy client-side `/course?course=X` links to `/course/X`.
  useEffect(() => {
    if (!paramName && queryCourse) {
      navigate(`/course/${encodeURIComponent(queryCourse)}`, { replace: true });
    }
  }, [paramName, queryCourse, navigate]);

  // Reset inline leaderboard filter when switching courses.
  useEffect(() => {
    setRowFilter('');
  }, [selectedCourse]);

  const rawX = useMotionValue(50);
  const rawY = useMotionValue(42);
  const smoothX = useSpring(rawX, { stiffness: 90, damping: 26, mass: 0.8 });
  const smoothY = useSpring(rawY, { stiffness: 90, damping: 26, mass: 0.8 });
  const spotlightBg = useMotionTemplate`radial-gradient(540px circle at ${smoothX}% ${smoothY}%, var(--accent-soft), transparent 72%)`;

  const { data: recent } = useQuery({
    queryKey: ['recent'],
    queryFn: ({ signal }) => api.getRecent({ signal }),
    staleTime: 30 * 1000,
  });

  const {
    data: courseList,
    isError: courseListError,
    error: courseListErr,
    isFetching: courseListFetching,
    refetch: refetchCourseList,
  } = useQuery({
    queryKey: ['courses-list', ''],
    queryFn: ({ signal }) => api.listCourses('', 36, { signal }),
    enabled: !selectedCourse,
    staleTime: 60 * 1000,
  });

  const {
    data: detail,
    isLoading: detailLoading,
    error: detailError,
    isFetching: detailFetching,
    refetch: refetchDetail,
  } = useQuery({
    queryKey: ['course', selectedCourse],
    queryFn: ({ signal }) => api.getCourseDetail(selectedCourse, { signal }),
    enabled: Boolean(selectedCourse),
    staleTime: 60 * 1000,
  });
  const detailMissing = !detail && isNotFound(detailError);
  const detailFailed = !detail && Boolean(detailError) && !detailMissing;

  const displayCourse = detail?.course || selectedCourse;
  const variantCount = detail?.variants?.length ?? 0;

  usePageMeta(
    displayCourse ? `${displayCourse} 课程绩点与任课教师 · 浙江大学 · 查老师 Pro` : '浙江大学课程绩点查询 · 查老师 Pro',
    displayCourse
      ? `查看浙江大学《${displayCourse}》不同任课教师的历史平均绩点、标准差、样本量与匿名教评。`
      : '按课程查询浙大不同任课教师的历史平均绩点、标准差和样本量，结合匿名评价辅助选课。'
  );

  const sortedRows = useMemo(() => {
    if (!detail?.rows) return [];
    const sorted = [...detail.rows].sort((a, b) => {
      if (rowSort === 'score') return (b.scoreNum ?? -1) - (a.scoreNum ?? -1);
      if (rowSort === 'count') return b.sampleCount - a.sampleCount;
      return gpaNum(b.gpa) - gpaNum(a.gpa);
    });
    const seen = new Map<string, number>();
    return sorted.map((row, rank) => {
      const base = `${row.tid || row.teacher}|${row.variant ?? ''}`;
      const n = seen.get(base) ?? 0;
      seen.set(base, n + 1);
      return { row, rank: rank + 1, key: n ? `${base}#${n}` : base };
    });
  }, [detail, rowSort]);

  const visibleRows = useMemo(() => {
    const kw = rowFilter.trim().toLowerCase();
    if (!kw) return sortedRows;
    return sortedRows.filter(
      ({ row }) =>
        row.teacher.toLowerCase().includes(kw) ||
        (row.college && row.college.toLowerCase().includes(kw))
    );
  }, [sortedRows, rowFilter]);

  const { minG, rangeG } = useMemo(() => {
    const nums = sortedRows.map(({ row }) => gpaNum(row.gpa)).filter((n) => n >= 0);
    const lo = nums.length ? Math.min(...nums) : 0;
    const hi = nums.length ? Math.max(...nums) : 0;
    return { minG: lo, rangeG: hi - lo };
  }, [sortedRows]);

  function onHeroPointerMove(e: React.PointerEvent<HTMLElement>) {
    const rect = e.currentTarget.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    rawX.set(((e.clientX - rect.left) / rect.width) * 100);
    rawY.set(((e.clientY - rect.top) / rect.height) * 100);
  }

  return (
    <div className="home-root">
      <section
        className={`hero-stage ${selectedCourse ? 'hero-compact' : 'hero-landing'}`}
        onPointerMove={!selectedCourse ? onHeroPointerMove : undefined}
      >
        {!selectedCourse && (
          <motion.div className="hero-spotlight" style={{ background: spotlightBg }} aria-hidden="true" />
        )}
        <div className="container hero-content">
          {!selectedCourse && <HeroBrandLockup title="查绩点" />}

          <CourseSearchBox selectedCourse={selectedCourse} />

          {!selectedCourse && recent && recent.courses.length > 0 && (
            <div className="recent-strip">
              <span className="recent-strip-label">热门课程</span>
              {recent.courses.slice(0, 6).map((item, idx) => (
                <Link
                  key={`${item.course}-${idx}`}
                  to={`/course/${encodeURIComponent(item.course)}`}
                  className="chip recent-chip"
                >
                  {item.course}
                </Link>
              ))}
            </div>
          )}
        </div>
        {!selectedCourse && <HeroHorizon label="探索热门课程绩点" />}
      </section>

      {selectedCourse ? (
        <section className="container">
          <div className="panel" style={{ marginTop: 8 }}>
            <div className="course-detail-head">
              <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, minWidth: 0, flexWrap: 'wrap' }}>
                <h1 className="section-title" style={{ fontSize: 18 }}>
                  {displayCourse}
                </h1>
                {detail && (
                  <span className="tabular" style={{ fontSize: 12.5, color: 'var(--ink-muted)' }}>
                    {variantCount > 1 ? `${sortedRows.length} 条记录` : `${sortedRows.length} 位老师`}
                  </span>
                )}
                {variantCount > 1 && (
                  <span
                    className="course-variant-pill"
                    title={`已归并上游不同符号版本：${detail!.variants!.join(' / ')}`}
                  >
                    已归并 {variantCount} 版本
                  </span>
                )}
              </div>

              <div className="course-detail-controls">
                <div className="discover-tabs-pill compact-tabs">
                  {(
                    [
                      { id: 'gpa', label: '均绩' },
                      { id: 'score', label: '评分' },
                      { id: 'count', label: '样本' },
                    ] as const
                  ).map((s) => (
                    <button
                      key={s.id}
                      type="button"
                      className={`nav-pill ${rowSort === s.id ? 'active' : ''}`}
                      aria-pressed={rowSort === s.id}
                      onClick={() => setRowSort(s.id)}
                    >
                      {s.label}
                    </button>
                  ))}
                </div>
                <button type="button" className="btn btn-ghost btn-sm" onClick={() => setAddModalOpen(true)}>
                  <Plus size={13.5} /> 上报绩点
                </button>
              </div>
            </div>

            {sortedRows.length >= 10 && (
              <div className="course-row-filter">
                <Search size={13.5} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                <input
                  type="search"
                  enterKeyHint="search"
                  value={rowFilter}
                  onChange={(e) => setRowFilter(e.target.value)}
                  placeholder={`在 ${sortedRows.length} 位任课老师中快速定位…`}
                  aria-label="筛选该课程任课老师"
                />
                {rowFilter && (
                  <button
                    type="button"
                    aria-label="清除老师筛选"
                    onClick={() => setRowFilter('')}
                  >
                    <X size={13} />
                  </button>
                )}
              </div>
            )}

            {detailLoading ? (
              <div aria-busy="true" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {[0, 1, 2, 3].map((i) => (
                  <div key={i} className="skeleton" style={{ height: 54, borderRadius: 12 }} />
                ))}
              </div>
            ) : detailFailed ? (
              <ErrorState error={detailError} onRetry={() => void refetchDetail()} retrying={detailFetching} />
            ) : sortedRows.length === 0 ? (
              <div style={{ textAlign: 'center', padding: '36px 16px' }}>
                <p style={{ margin: '0 0 14px', color: 'var(--ink-muted)' }}>暂无该课程绩点记录。</p>
                <button type="button" className="btn btn-accent btn-sm" onClick={() => setAddModalOpen(true)}>
                  <Plus size={14} /> 上报首个绩点
                </button>
              </div>
            ) : visibleRows.length === 0 ? (
              <div style={{ textAlign: 'center', padding: '28px 16px', fontSize: 13.5, color: 'var(--ink-muted)' }}>
                未找到包含「{rowFilter.trim()}」的任课老师
              </div>
            ) : (
              <div className="gpa-list">
                {visibleRows.map(({ row, rank, key }) => {
                  const gVal = gpaNum(row.gpa);
                  const gColor =
                    rangeG > 0 && gVal >= 0
                      ? scaleColor((gVal - minG) / rangeG, dark)
                      : gpaColor(row.gpa, dark);
                  const targetHref = row.tid
                    ? `/teacher/${row.tid}`
                    : `/?q=${encodeURIComponent(row.teacher)}`;

                  const { main: gpaMain, std: gpaStd } = splitGpaDisplay(row.gpa);

                  return (
                    <Link
                      className="gpa-row"
                      to={targetHref}
                      key={key}
                      onMouseEnter={() => {
                        if (row.tid) prefetchTeacherPage(qc, row.tid);
                      }}
                      onFocus={() => {
                        if (row.tid) prefetchTeacherPage(qc, row.tid);
                      }}
                    >
                      <span className={`rank-num ${rank <= 3 ? 'top' : ''}`}>{rank}</span>

                      <div className="gpa-row-info">
                        <div className="gpa-row-title">
                          <span className="gpa-row-teacher">
                            <HighlightText text={row.teacher} query={rowFilter} />
                          </span>
                          {row.college && <span className="gpa-row-college">{row.college}</span>}
                          {row.variant && (
                            <span className="course-variant-pill" title={`上游原课程名：${row.variant}`}>
                              {row.variant}
                            </span>
                          )}
                        </div>
                        <div className="gpa-row-meta">
                          <span className="tabular">{row.count ? `${row.count} 人` : '样本未知'}</span>
                          {row.rollCallRate !== '数据不足' && <span>点名 {row.rollCallRate}</span>}
                          {row.score !== 'N/A' && (
                            <span className="gpa-row-mobile-score tabular">评分 {row.score}</span>
                          )}
                          {row.commentCount > 0 && (
                            <span className="gpa-row-desktop-comments tabular">{row.commentCount} 评</span>
                          )}
                        </div>
                      </div>

                      <div className="gpa-row-score">
                        {row.score !== 'N/A' && <ScoreBadge score={row.score} size="sm" />}
                      </div>

                      <div className="gpa-row-gpa">
                        <div className="gpa-row-gpa-val tabular" style={{ color: gColor || 'var(--ink-muted)' }}>
                          {gpaMain}
                        </div>
                        {gpaStd && <div className="gpa-row-gpa-std tabular">{gpaStd}</div>}
                      </div>
                    </Link>
                  );
                })}
              </div>
            )}
          </div>
        </section>
      ) : (
        <section id="discover" className="container discover-section">
          <div className="section-header" style={{ marginBottom: 14 }}>
            <h2 className="section-title">热门课程绩点</h2>
            <button
              type="button"
              className="btn btn-ghost btn-sm discover-add"
              aria-label="新增课程或报绩点"
              onClick={() => setAddModalOpen(true)}
            >
              <Plus size={16} /><span>新增课程 / 报绩点</span>
            </button>
          </div>

          {courseList ? (
            <CourseGrid courses={courseList.courses} />
          ) : courseListError ? (
            <ErrorState error={courseListErr} onRetry={() => void refetchCourseList()} retrying={courseListFetching} />
          ) : (
            <CourseGridSkeleton />
          )}
        </section>
      )}

      <AddEntityModal
        open={addModalOpen}
        initialTab="course"
        presetCourse={selectedCourse || undefined}
        onClose={() => setAddModalOpen(false)}
      />
    </div>
  );
}
