import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { AnimatePresence, motion, useMotionTemplate, useMotionValue, useSpring } from 'motion/react';
import {
  ArrowUpRight,
  BookOpen,
  Building2,
  Flame,
  Plus,
  Search,
  Trophy,
  X,
} from 'lucide-react';
import { api } from '../lib/api';
import { prefetchTeacherPage } from '../lib/boot';
import { gpaColor } from '../lib/colorScale';
import { usePageMeta } from '../lib/pageMeta';
import { useTheme } from '../lib/theme';
import CourseGrid from '../components/CourseGrid';
import { HeroBrandLockup } from '../components/BrandMark';
import HeroHorizon from '../components/HeroHorizon';
import TeacherCard from '../components/TeacherCard';
import ScoreBadge from '../components/ScoreBadge';
import CustomSelect from '../components/CustomSelect';
import HighlightText from '../components/HighlightText';
import { CardGridSkeleton } from '../components/Skeletons';
import { ErrorState } from '../components/StateViews';

type DiscoverTab = 'top' | 'discussed' | 'courses' | 'colleges';

type DropItem =
  | { kind: 'teacher'; key: string; tid: string; title: string; sub: string; score: string }
  | { kind: 'course'; key: string; name: string; title: string; sub: string }
  | { kind: 'college'; key: string; name: string; title: string };

const SEARCH_PAGE_SIZE = 24;

// Survives unmounts so coming back from a teacher/course page restores the tab the visitor was browsing.
let lastDiscoverTab: DiscoverTab = 'top';

function EmptyHint({ text }: { text: string }) {
  return (
    <div className="panel" style={{ textAlign: 'center', padding: '28px 16px', fontSize: 14, color: 'var(--ink-muted)' }}>
      {text}
    </div>
  );
}

/**
 * The search input and its suggestion dropdown own all per-keystroke state, so typing never
 * re-renders the result grid or discover lists living in HomePage.
 */
function HomeSearchBox({
  urlQ,
  onSearch,
  onPickCollege,
  onOpenAdd,
}: {
  urlQ: string;
  onSearch: (q: string) => void;
  onPickCollege: (college: string) => void;
  onOpenAdd: (tab: 'teacher' | 'course') => void;
}) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [input, setInput] = useState(urlQ);
  const [debouncedQ, setDebouncedQ] = useState(urlQ);
  const [dropdownOpen, setDropdownOpen] = useState(false);
  const [activeIdx, setActiveIdx] = useState(-1);
  const composingRef = useRef(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    setInput(urlQ);
    setDebouncedQ(urlQ);
  }, [urlQ]);

  useEffect(() => {
    if (composingRef.current) return;
    const trimmed = input.trim();
    if (!trimmed) {
      setDebouncedQ('');
      setActiveIdx(-1);
      return;
    }
    const t = setTimeout(() => {
      setDebouncedQ(trimmed);
      setActiveIdx(-1);
    }, 100);
    return () => clearTimeout(t);
  }, [input]);

  useEffect(() => {
    function handleOutside(e: MouseEvent) {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setDropdownOpen(false);
      }
    }
    document.addEventListener('mousedown', handleOutside);
    return () => document.removeEventListener('mousedown', handleOutside);
  }, []);

  // Shared queryKey ['suggest', debouncedQ, 8] with CommandPalette for shared instant cache.
  const {
    data: suggest,
    isFetching: suggestLoading,
    isError: suggestError,
    error: suggestErr,
    refetch: refetchSuggest,
  } = useQuery({
    queryKey: ['suggest', debouncedQ, 8],
    queryFn: ({ signal }) => api.suggest({ q: debouncedQ, limit: 8 }, { signal }),
    enabled: dropdownOpen && debouncedQ.length > 0,
    placeholderData: keepPreviousData,
    staleTime: 45 * 1000,
  });

  const flatItems = useMemo<DropItem[]>(() => {
    if (!suggest) return [];
    const list: DropItem[] = [];
    for (const t of suggest.teachers.slice(0, 6)) {
      list.push({
        kind: 'teacher',
        key: `t-${t.tid}`,
        tid: t.tid,
        title: t.name,
        sub: `${t.college || '浙江大学'}${t.commentCount ? ` · ${t.commentCount} 评价` : ''}`,
        score: t.score,
      });
    }
    for (const c of suggest.courses.slice(0, 4)) {
      list.push({
        kind: 'course',
        key: `c-${c.id}`,
        name: c.name,
        title: c.name,
        sub: `${c.teacherCount} 位老师${c.avgGpa != null ? ` · 均绩 ${c.avgGpa.toFixed(2)}` : ''}`,
      });
    }
    for (const col of suggest.colleges.slice(0, 3)) {
      list.push({ kind: 'college', key: `col-${col}`, name: col, title: col });
    }
    return list;
  }, [suggest]);

  const groups = useMemo(() => {
    const indexed = flatItems.map((item, idx) => ({ item, idx }));
    return {
      teachers: indexed.filter((x) => x.item.kind === 'teacher'),
      courses: indexed.filter((x) => x.item.kind === 'course'),
      colleges: indexed.filter((x) => x.item.kind === 'college'),
    };
  }, [flatItems]);

  function pickDropItem(item: DropItem) {
    setDropdownOpen(false);
    inputRef.current?.blur();
    if (item.kind === 'teacher') {
      navigate(`/teacher/${item.tid}`);
    } else if (item.kind === 'course') {
      navigate(`/course/${encodeURIComponent(item.name)}`);
    } else {
      setInput('');
      setDebouncedQ('');
      setActiveIdx(-1);
      onPickCollege(item.name);
    }
  }

  function onInputKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    if (!dropdownOpen || !debouncedQ) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      setDropdownOpen(false);
      setActiveIdx(-1);
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (flatItems.length > 0) {
        const next = (activeIdx + 1) % flatItems.length;
        setActiveIdx(next);
        const target = flatItems[next];
        if (target?.kind === 'teacher') prefetchTeacherPage(qc, target.tid);
      }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (flatItems.length > 0) {
        const next = activeIdx <= 0 ? flatItems.length - 1 : activeIdx - 1;
        setActiveIdx(next);
        const target = flatItems[next];
        if (target?.kind === 'teacher') prefetchTeacherPage(qc, target.tid);
      }
    } else if (e.key === 'Home') {
      e.preventDefault();
      if (flatItems.length > 0) setActiveIdx(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      if (flatItems.length > 0) setActiveIdx(flatItems.length - 1);
    } else if (e.key === 'Enter' && activeIdx >= 0 && flatItems[activeIdx]) {
      e.preventDefault();
      pickDropItem(flatItems[activeIdx]);
    }
  }

  function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (activeIdx >= 0 && flatItems[activeIdx]) {
      pickDropItem(flatItems[activeIdx]);
      return;
    }
    setDropdownOpen(false);
    inputRef.current?.blur();
    onSearch(input.trim());
  }

  const showDropdown = dropdownOpen && debouncedQ.length > 0;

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
      <form className="super-search-box" onSubmit={onSubmit} role="search">
        <Search size={18} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
        <input
          ref={inputRef}
          className="super-search-input"
          type="search"
          enterKeyHint="search"
          value={input}
          onFocus={() => setDropdownOpen(true)}
          onKeyDown={onInputKeyDown}
          onChange={(e) => {
            setInput(e.target.value);
            setDropdownOpen(true);
          }}
          onCompositionStart={() => {
            composingRef.current = true;
          }}
          onCompositionEnd={(e) => {
            composingRef.current = false;
            const val = (e.target as HTMLInputElement).value;
            setInput(val);
            setDebouncedQ(val.trim());
          }}
          placeholder="搜老师、拼音、课程或学院…"
          aria-label="全局搜索老师、课程或学院"
          autoComplete="off"
          spellCheck={false}
        />
        {input && (
          <button
            type="button"
            className="icon-btn"
            style={{ width: 30, height: 30, border: 'none', background: 'transparent' }}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setInput('');
              setDebouncedQ('');
              setActiveIdx(-1);
              if (urlQ) onSearch('');
              inputRef.current?.focus();
            }}
            aria-label="清除搜索"
          >
            <X size={15} />
          </button>
        )}
        <button type="submit" className="btn btn-primary search-submit-btn">
          搜索
        </button>
      </form>

      {/* Silky Animated Grouped Autocomplete Dropdown */}
      <AnimatePresence>
        {showDropdown && (
          <motion.div
            className="search-dropdown"
            role="listbox"
            style={{ transformOrigin: 'top center' }}
            initial={{ opacity: 0, y: -6, scale: 0.986 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -5, scale: 0.988 }}
            transition={{ duration: 0.14, ease: [0.22, 1, 0.36, 1] }}
          >
            {flatItems.length === 0 && suggestError ? (
              <ErrorState compact error={suggestErr} onRetry={() => void refetchSuggest()} retrying={suggestLoading} />
            ) : suggestLoading && flatItems.length === 0 ? (
              <div style={{ padding: '10px 12px', display: 'flex', flexDirection: 'column', gap: 10 }}>
                {[0, 1, 2].map((i) => (
                  <div key={i} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <div>
                      <div className="skeleton" style={{ width: 88, height: 14, marginBottom: 6 }} />
                      <div className="skeleton" style={{ width: 150, height: 11 }} />
                    </div>
                    <div className="skeleton" style={{ width: 42, height: 24, borderRadius: 7 }} />
                  </div>
                ))}
              </div>
            ) : flatItems.length === 0 ? (
              <div style={{ padding: '18px 12px', textAlign: 'center', fontSize: 13.5, color: 'var(--ink-muted)' }}>
                暂未找到「{debouncedQ}」，试试拼音或课程简称，或
                <button
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    setDropdownOpen(false);
                    onOpenAdd('teacher');
                  }}
                  style={{
                    border: 'none',
                    background: 'none',
                    color: 'var(--accent)',
                    fontWeight: 600,
                    cursor: 'pointer',
                    marginLeft: 4,
                  }}
                >
                  收录新老师
                </button>
              </div>
            ) : (
              <>
                <div className="search-dropdown-body">
                  {groups.teachers.length > 0 && (
                    <div className="dropdown-section">
                      <div className="dropdown-group-label">老师</div>
                      {groups.teachers.map(({ item, idx }) => (
                        <button
                          key={item.key}
                          type="button"
                          role="option"
                          aria-selected={idx === activeIdx}
                          className={`dropdown-item ${idx === activeIdx ? 'selected' : ''}`}
                          onMouseDown={(e) => e.preventDefault()}
                          onMouseEnter={() => {
                            setActiveIdx(idx);
                            if (item.kind === 'teacher') prefetchTeacherPage(qc, item.tid);
                          }}
                          onClick={() => pickDropItem(item)}
                        >
                          <div style={{ minWidth: 0 }}>
                            <div className="dropdown-item-title">
                              <HighlightText text={item.title} query={debouncedQ} />
                            </div>
                            {'sub' in item && <div className="dropdown-item-sub">{item.sub}</div>}
                          </div>
                          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
                            {idx === activeIdx && <span className="dropdown-enter-kbd">↵</span>}
                            {item.kind === 'teacher' && <ScoreBadge score={item.score} size="sm" />}
                          </div>
                        </button>
                      ))}
                    </div>
                  )}

                  {groups.courses.length > 0 && (
                    <div className="dropdown-section">
                      <div className="dropdown-group-label">课程绩点</div>
                      {groups.courses.map(({ item, idx }) => (
                        <button
                          key={item.key}
                          type="button"
                          role="option"
                          aria-selected={idx === activeIdx}
                          className={`dropdown-item ${idx === activeIdx ? 'selected' : ''}`}
                          onMouseDown={(e) => e.preventDefault()}
                          onMouseEnter={() => setActiveIdx(idx)}
                          onClick={() => pickDropItem(item)}
                        >
                          <div style={{ minWidth: 0 }}>
                            <div className="dropdown-item-title">
                              <HighlightText text={item.title} query={debouncedQ} />
                            </div>
                            {'sub' in item && <div className="dropdown-item-sub">{item.sub}</div>}
                          </div>
                          {idx === activeIdx ? (
                            <span className="dropdown-enter-kbd">↵</span>
                          ) : (
                            <ArrowUpRight size={14} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                          )}
                        </button>
                      ))}
                    </div>
                  )}

                  {groups.colleges.length > 0 && (
                    <div className="dropdown-section">
                      <div className="dropdown-group-label">学院</div>
                      {groups.colleges.map(({ item, idx }) => (
                        <button
                          key={item.key}
                          type="button"
                          role="option"
                          aria-selected={idx === activeIdx}
                          className={`dropdown-item ${idx === activeIdx ? 'selected' : ''}`}
                          onMouseDown={(e) => e.preventDefault()}
                          onMouseEnter={() => setActiveIdx(idx)}
                          onClick={() => pickDropItem(item)}
                        >
                          <div style={{ minWidth: 0 }}>
                            <div className="dropdown-item-title">
                              <HighlightText text={item.title} query={debouncedQ} />
                            </div>
                          </div>
                          {idx === activeIdx ? (
                            <span className="dropdown-enter-kbd">↵</span>
                          ) : (
                            <ArrowUpRight size={14} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                          )}
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <div className="search-dropdown-foot">
                  <span>↑↓ 选择 · Enter 直达</span>
                  <span>按回车查看全部「{debouncedQ}」</span>
                </div>
              </>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

export default function HomePage({ onOpenAdd }: { onOpenAdd: (tab: 'teacher' | 'course') => void }) {
  const [searchParams, setSearchParams] = useSearchParams();
  const { dark } = useTheme();
  usePageMeta(
    '查老师 Pro · 浙江大学匿名教评与选课绩点平台',
    '查询浙江大学教师评价、授课课程、点名情况和历史绩点，按姓名、拼音或学院查找老师，参考同学的匿名选课体验。',
    ['q', 'college', 'sort', 'minScore'].some((key) => searchParams.has(key))
  );

  const urlQ = searchParams.get('q') ?? '';
  const urlCollege = searchParams.get('college') ?? '';
  const urlSort = searchParams.get('sort') ?? 'relevance';
  const urlMinScore = Number(searchParams.get('minScore') ?? '0') || 0;

  const [discoverTab, setDiscoverTabState] = useState<DiscoverTab>(lastDiscoverTab);

  function selectDiscoverTab(tab: DiscoverTab) {
    lastDiscoverTab = tab;
    setDiscoverTabState(tab);
  }

  // Restrained Linear/Apple pointer-following ambient aura on Landing Hero
  const rawX = useMotionValue(50);
  const rawY = useMotionValue(42);
  const smoothX = useSpring(rawX, { stiffness: 90, damping: 26, mass: 0.8 });
  const smoothY = useSpring(rawY, { stiffness: 90, damping: 26, mass: 0.8 });
  const spotlightBg = useMotionTemplate`radial-gradient(520px circle at ${smoothX}% ${smoothY}%, var(--accent-soft), transparent 72%)`;

  function onHeroPointerMove(e: React.PointerEvent<HTMLElement>) {
    const rect = e.currentTarget.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    rawX.set(((e.clientX - rect.left) / rect.width) * 100);
    rawY.set(((e.clientY - rect.top) / rect.height) * 100);
  }

  const {
    data: discover,
    isError: discoverIsError,
    error: discoverError,
    isFetching: discoverFetching,
    refetch: refetchDiscover,
  } = useQuery({
    queryKey: ['discover'],
    queryFn: ({ signal }) => api.getDiscover({ signal }),
    staleTime: 60 * 1000,
  });

  const { data: recent } = useQuery({
    queryKey: ['recent'],
    queryFn: ({ signal }) => api.getRecent({ signal }),
    staleTime: 30 * 1000,
  });

  const isFiltering = Boolean(urlQ || urlCollege || urlMinScore > 0 || urlSort !== 'relevance');
  const hasSecondaryFilters = Boolean(urlCollege || urlMinScore > 0 || urlSort !== 'relevance');

  const {
    data: searchPages,
    isError: searchIsError,
    error: searchError,
    isFetching: searchFetching,
    isFetchingNextPage,
    isPlaceholderData: searchIsPlaceholder,
    hasNextPage,
    fetchNextPage,
    refetch: refetchSearch,
  } = useInfiniteQuery({
    queryKey: ['teachers', urlQ, urlCollege, urlSort, urlMinScore],
    queryFn: ({ pageParam = 0, signal }) =>
      api.listTeachers(
        {
          q: urlQ,
          college: urlCollege,
          sort: urlSort,
          minScore: urlMinScore,
          limit: SEARCH_PAGE_SIZE,
          offset: pageParam,
        },
        { signal }
      ),
    initialPageParam: 0,
    getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.offset + lastPage.teachers.length : undefined),
    enabled: isFiltering,
    placeholderData: keepPreviousData,
    staleTime: 45 * 1000,
  });

  const teachers = useMemo(() => {
    if (!searchPages) return [];
    const seen = new Set<string>();
    const out = [];
    for (const page of searchPages.pages) {
      for (const t of page.teachers) {
        if (!seen.has(t.tid)) {
          seen.add(t.tid);
          out.push(t);
        }
      }
    }
    return out;
  }, [searchPages]);

  const totalTeachers = searchPages?.pages[0]?.total ?? teachers.length;
  const relatedCourses = searchPages?.pages[0]?.courses ?? [];

  function applySearch(next: { q?: string; college?: string; sort?: string; minScore?: number }) {
    const sp = new URLSearchParams(searchParams);
    const setOrDel = (k: string, v: string | number | undefined) => {
      if (v === undefined) return;
      const str = String(v).trim();
      if (!str || str === '0' || str === 'relevance') sp.delete(k);
      else sp.set(k, str);
    };
    setOrDel('q', next.q);
    setOrDel('college', next.college);
    setOrDel('sort', next.sort);
    setOrDel('minScore', next.minScore);
    setSearchParams(sp);
  }

  return (
    <div className="home-root">
      {/* Full-Bleed Edge-to-Edge Hero Stage with Seamless Global Horizon Ripple */}
      <section
        className={`hero-stage ${isFiltering ? 'hero-compact' : 'hero-landing'}`}
        onPointerMove={!isFiltering ? onHeroPointerMove : undefined}
      >
        {!isFiltering && (
          <motion.div
            className="hero-spotlight"
            style={{ background: spotlightBg }}
            aria-hidden="true"
          />
        )}
        <div className="container hero-content">
          {!isFiltering && <HeroBrandLockup />}

          {/* Super Search */}
          <HomeSearchBox
            urlQ={urlQ}
            onSearch={(q) => applySearch({ q })}
            onPickCollege={(college) => applySearch({ q: '', college })}
            onOpenAdd={onOpenAdd}
          />

          {/* Quiet inline recent strip under search */}
          {!isFiltering && recent && recent.teachers.length > 0 && (
            <div className="recent-strip">
              <span className="recent-strip-label">最近常查</span>
              {recent.teachers.slice(0, 7).map((item, idx) => (
                <Link
                  key={`${item.name}-${idx}`}
                  to={item.tid ? `/teacher/${item.tid}` : `/?q=${encodeURIComponent(item.name)}`}
                  className="chip recent-chip"
                >
                  {item.name}
                </Link>
              ))}
            </div>
          )}
        </div>

        {!isFiltering && (
          <HeroHorizon
            label="探索榜单与学院"
            visits={discover?.stats.visits}
            queries={discover?.stats.queries}
          />
        )}
      </section>

      <div className="container">
        {/* Active Search / Filter Results */}
        {isFiltering ? (
          <section style={{ marginTop: 10 }}>
            <div className="filter-bar">
              <div className="filter-bar-scroll">
                {urlQ && (
                  <button type="button" className="chip active filter-query" onClick={() => applySearch({ q: '' })}>
                    {urlQ} <X size={12} />
                  </button>
                )}
                <CustomSelect
                  className="filter-select filter-select-college"
                  value={urlCollege}
                  placeholder="全部学院"
                  searchable
                  ariaLabel="按学院筛选"
                  options={[
                    { value: '', label: '全部学院' },
                    ...(discover?.colleges ?? []).map((c) => ({
                      value: c.name,
                      label: c.name,
                      meta: c.teacherCount,
                    })),
                  ]}
                  onChange={(v) => applySearch({ college: v })}
                />
                <CustomSelect
                  className="filter-select filter-select-sort"
                  value={urlSort}
                  placeholder="综合相关"
                  highlightWhenSet={urlSort !== 'relevance'}
                  ariaLabel="排序方式"
                  options={[
                    { value: 'relevance', label: '综合相关' },
                    { value: 'score_desc', label: '评分最高' },
                    { value: 'comments_desc', label: '评论最多' },
                    { value: 'ratings_desc', label: '人数最多' },
                    { value: 'score_asc', label: '评分最低' },
                  ]}
                  onChange={(v) => applySearch({ sort: v })}
                />
                <button
                  type="button"
                  className={`chip ${urlMinScore >= 8 ? 'active' : ''}`}
                  onClick={() => applySearch({ minScore: urlMinScore >= 8 ? 0 : 8 })}
                >
                  {urlMinScore > 8 ? `${urlMinScore}+ 分` : '高分 8+'}
                </button>
                {hasSecondaryFilters && (
                  <button
                    type="button"
                    className="filter-reset-link"
                    onClick={() => setSearchParams(urlQ ? { q: urlQ } : {})}
                  >
                    重置筛选
                  </button>
                )}
              </div>
              {searchPages && (
                <div className="search-result-summary tabular">
                  共找到 <strong>{totalTeachers}</strong> 位老师
                  {relatedCourses.length > 0 && ` · ${relatedCourses.length} 门相关课程`}
                </div>
              )}
            </div>

            {/* Related Courses Strip when query matches courses (e.g. "微积分", "毛概", "数据结构") */}
            {relatedCourses.length > 0 && (
              <div className="related-courses-strip" aria-label="相关课程绩点">
                <span className="related-courses-label">
                  <BookOpen size={12.5} /> 相关课程绩点
                </span>
                <div className="related-courses-list">
                  {relatedCourses.map((c) => (
                    <Link
                      key={c.id}
                      to={`/course/${encodeURIComponent(c.name)}`}
                      className="related-course-pill"
                    >
                      <span className="related-course-name">
                        <HighlightText text={c.name} query={urlQ} />
                      </span>
                      {c.avgGpa != null && (
                        <span
                          className="related-course-gpa tabular"
                          style={{ color: gpaColor(c.avgGpa, dark) }}
                        >
                          {c.avgGpa.toFixed(2)}
                        </span>
                      )}
                      <span className="related-course-cnt tabular">{c.teacherCount} 师</span>
                    </Link>
                  ))}
                </div>
              </div>
            )}

            {searchPages ? (
              teachers.length > 0 ? (
                <>
                  <div
                    className={`card-grid${searchFetching && searchIsPlaceholder ? ' is-refreshing' : ''}`}
                    aria-busy={searchFetching && searchIsPlaceholder}
                  >
                    {teachers.map((t) => (
                      <TeacherCard key={t.tid} teacher={t} />
                    ))}
                  </div>
                  {hasNextPage && (
                    <div className="load-more-wrap">
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        disabled={isFetchingNextPage}
                        onClick={() => void fetchNextPage()}
                      >
                        {isFetchingNextPage
                          ? '正在加载…'
                          : `加载更多（已显示 ${teachers.length} / ${totalTeachers}）`}
                      </button>
                    </div>
                  )}
                </>
              ) : (
                <div
                  className={`panel${searchFetching && searchIsPlaceholder ? ' is-refreshing' : ''}`}
                  style={{ textAlign: 'center', padding: '40px 20px' }}
                >
                  <p style={{ fontSize: 15.5, fontWeight: 600, margin: '0 0 6px' }}>没有找到匹配的老师</p>
                  <p style={{ fontSize: 13, color: 'var(--ink-muted)', margin: '0 0 16px' }}>
                    试试姓名拼音简拼、同音字、学院简称或直接收录这位老师
                  </p>
                  <button type="button" className="btn btn-accent btn-sm" onClick={() => onOpenAdd('teacher')}>
                    <Plus size={14} /> 收录这位新老师
                  </button>
                </div>
              )
            ) : searchIsError ? (
              <div className="panel">
                <ErrorState error={searchError} onRetry={() => void refetchSearch()} retrying={searchFetching} />
              </div>
            ) : (
              <CardGridSkeleton />
            )}
          </section>
        ) : (
          /* Clean Single-Zone Aligned Discovery Grid */
          <section id="discover" className="discover-section">
            <div className="discover-bar">
              <div className="discover-tabs-scroll">
                <div className="discover-tabs-pill">
                  {(
                    [
                      { id: 'top', label: '高分口碑', icon: Trophy },
                      { id: 'discussed', label: '热议老师', icon: Flame },
                      { id: 'courses', label: '热门课程', icon: BookOpen },
                      { id: 'colleges', label: '学院目录', icon: Building2 },
                    ] as const
                  ).map(({ id, label, icon: Icon }) => {
                    const active = discoverTab === id;
                    return (
                      <button
                        key={id}
                        type="button"
                        className={`nav-pill nav-pill-spring ${active ? 'active' : ''}`}
                        aria-pressed={active}
                        onClick={() => selectDiscoverTab(id)}
                      >
                        {active && (
                          <motion.span
                            layoutId="discover-tab-indicator"
                            className="nav-pill-bg"
                            transition={{ type: 'spring', stiffness: 420, damping: 34 }}
                          />
                        )}
                        <span className="nav-pill-inner">
                          <Icon size={13.5} /> {label}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>

              <button
                type="button"
                className="btn btn-ghost btn-sm discover-add"
                aria-label={discoverTab === 'courses' ? '新增课程' : '收录老师'}
                style={{ flexShrink: 0 }}
                onClick={() => onOpenAdd(discoverTab === 'courses' ? 'course' : 'teacher')}
              >
                <Plus size={16} /><span>{discoverTab === 'courses' ? '新增课程' : '收录老师'}</span>
              </button>
            </div>

            {/* Enter-only fade: no exit phase, so there is never a blank gap or height collapse between tabs. */}
            <div key={discoverTab} className="tab-enter">
              {!discover ? (
                discoverIsError ? (
                  <div className="panel">
                    <ErrorState
                      error={discoverError}
                      onRetry={() => void refetchDiscover()}
                      retrying={discoverFetching}
                    />
                  </div>
                ) : (
                  <CardGridSkeleton />
                )
              ) : discoverTab === 'top' ? (
                discover.topRated.length > 0 ? (
                  <div className="card-grid">
                    {discover.topRated.map((t) => (
                      <TeacherCard key={t.tid} teacher={t} />
                    ))}
                  </div>
                ) : (
                  <EmptyHint text="暂无榜单数据" />
                )
              ) : discoverTab === 'discussed' ? (
                discover.mostCommented.length > 0 ? (
                  <div className="card-grid">
                    {discover.mostCommented.map((t) => (
                      <TeacherCard key={t.tid} teacher={t} />
                    ))}
                  </div>
                ) : (
                  <EmptyHint text="暂无热议老师" />
                )
              ) : discoverTab === 'courses' ? (
                discover.hotCourses.length > 0 ? (
                  <CourseGrid courses={discover.hotCourses} />
                ) : (
                  <EmptyHint text="暂无热门课程" />
                )
              ) : discover.colleges.length === 0 ? (
                <EmptyHint text="暂无学院数据" />
              ) : (
                <div className="panel" style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                  {discover.colleges.map((c) => (
                    <button
                      key={c.name}
                      type="button"
                      className="chip"
                      onClick={() => applySearch({ college: c.name })}
                    >
                      <span>{c.name}</span>
                      <span className="tabular" style={{ color: 'var(--ink-muted)', fontSize: 11.5 }}>
                        {c.teacherCount}
                      </span>
                    </button>
                  ))}
                </div>
              )}
            </div>
          </section>
        )}
      </div>
    </div>
  );
}
