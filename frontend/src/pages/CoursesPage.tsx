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
import SectionList, { formatShortRecentBadge, isActiveTerm } from '../components/SectionList';
import AddEntityModal from '../components/AddEntityModal';
import { CourseGridSkeleton } from '../components/Skeletons';
import { ErrorState } from '../components/StateViews';

type RowSort = 'gpa' | 'score' | 'count';

type CatalogPreset = {
  id: string;
  label: string;
  params?: { category?: string; badge?: string; cert?: string; tag?: string };
};

const CATALOG_PRESETS: readonly CatalogPreset[] = [
  { id: 'hot', label: '热门' },
  { id: 'core', label: '通识核心', params: { badge: '通识核心' } },
  { id: 'ge_elec', label: '通识选修', params: { category: '通识选修' } },
  { id: 'ge_req', label: '通识必修', params: { category: '通识必修' } },
  { id: 'pe', label: '体育', params: { category: '体育课程' } },
  { id: 'major_base', label: '专业基础', params: { category: '专业基础' } },
  { id: 'cert_art', label: '美育', params: { cert: '美育' } },
  { id: 'cert_labor', label: '劳育', params: { cert: '劳育' } },
  { id: 'cert_psy', label: '心育', params: { cert: '心理健康' } },
  { id: 'cert_inno', label: '双创', params: { cert: '创新创业' } },
  { id: 'intl', label: '国际化', params: { tag: '国际化' } },
  { id: 'chu', label: '竺院', params: { tag: '竺院' } },
];

const CATALOG_PAGE_SIZE = 36;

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
          placeholder="搜课程名、代码或简称，如微甲、毛概…"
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
                        {c.code && <span className="dropdown-item-code tabular">{c.code}</span>}
                        {c.certTypes && c.certTypes[0] && (
                          <span className="course-mini-badge">{c.certTypes[0]}</span>
                        )}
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
                        {c.credits != null && <span>{c.credits.toFixed(1)}分</span>}
                        {c.variantCount && c.variantCount > 1 ? (
                          <span className="course-variant-pill">{c.variantCount}版本</span>
                        ) : null}
                        {c.teacherCount > 0 ? `${c.teacherCount} 师` : ''}
                        {c.avgGpa != null ? ` · ${c.avgGpa.toFixed(2)}` : ''}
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
  const [detailTab, setDetailTab] = useState<'gpa' | 'sections'>('gpa');
  const [addModalOpen, setAddModalOpen] = useState(false);
  const [catalogPreset, setCatalogPreset] = useState<string>('hot');
  const [catalogPage, setCatalogPage] = useState(0);

  const activePreset = useMemo(
    () => CATALOG_PRESETS.find((p) => p.id === catalogPreset) ?? CATALOG_PRESETS[0],
    [catalogPreset]
  );

  // Canonicalize legacy client-side `/course?course=X` links to `/course/X`.
  useEffect(() => {
    if (!paramName && queryCourse) {
      navigate(`/course/${encodeURIComponent(queryCourse)}`, { replace: true });
    }
  }, [paramName, queryCourse, navigate]);

  // Reset inline leaderboard filter & tab when switching courses.
  useEffect(() => {
    setRowFilter('');
    setDetailTab('gpa');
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

  const isDefaultHot = activePreset.id === 'hot' && catalogPage === 0;
  const {
    data: courseList,
    isError: courseListError,
    error: courseListErr,
    isFetching: courseListFetching,
    refetch: refetchCourseList,
  } = useQuery({
    queryKey: isDefaultHot ? ['courses-list', ''] : ['courses-list', activePreset.id, catalogPage],
    queryFn: ({ signal }) =>
      isDefaultHot
        ? api.listCourses('', CATALOG_PAGE_SIZE, { signal })
        : api.listCoursesFiltered(
            {
              ...activePreset.params,
              limit: CATALOG_PAGE_SIZE,
              offset: catalogPage * CATALOG_PAGE_SIZE,
            },
            { signal }
          ),
    enabled: !selectedCourse,
    placeholderData: keepPreviousData,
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
  const hasSections = Boolean(detail?.sectionTerms && detail.sectionTerms.length > 0);
  const activeSectionTerms = useMemo(
    () => (detail?.sectionTerms ?? []).filter((t) => isActiveTerm(t.term)),
    [detail?.sectionTerms]
  );
  const latestSectionCount = detail?.sectionTerms?.[0]?.count ?? 0;
  const hasCatalogMeta = Boolean(
    detail &&
      (detail.englishName ||
        detail.code ||
        detail.college ||
        detail.credits != null ||
        detail.category ||
        detail.generalGroup ||
        detail.generalBadge ||
        detail.courseType ||
        detail.allowExempt ||
        detail.allowMakeup ||
        detail.prerequisites ||
        detail.textbooks ||
        (detail.certTypes && detail.certTypes.length > 0) ||
        (detail.programTags && detail.programTags.length > 0) ||
        detail.latestTerm)
  );
  const catalogTotal = courseList?.total ?? courseList?.courses.length ?? 0;
  const catalogTotalPages = Math.max(1, Math.ceil(catalogTotal / CATALOG_PAGE_SIZE));

  usePageMeta(
    displayCourse ? `${displayCourse} 课程绩点与任课教师 · 浙江大学 · 查老师 Pro` : '浙江大学课程绩点查询 · 查老师 Pro',
    displayCourse
      ? `查看浙江大学《${displayCourse}》不同任课教师的历史平均绩点、标准差、样本量与匿名教评。`
      : '按课程查询浙大不同任课教师的历史平均绩点、标准差和样本量，结合匿名评价辅助选课。'
  );

  const { gpaRows, recentOtherRows, olderOtherRows } = useMemo(() => {
    if (!detail?.rows) return { gpaRows: [], recentOtherRows: [], olderOtherRows: [] };
    const withGpa = detail.rows.filter((r) => gpaNum(r.gpa) >= 0);
    const withoutGpa = detail.rows.filter((r) => gpaNum(r.gpa) < 0);

    const sortFn = (a: (typeof detail.rows)[number], b: (typeof detail.rows)[number]) => {
      if (rowSort === 'score') return (b.scoreNum ?? -1) - (a.scoreNum ?? -1);
      if (rowSort === 'count') return b.sampleCount - a.sampleCount;
      return gpaNum(b.gpa) - gpaNum(a.gpa);
    };

    const sortedGpa = [...withGpa].sort(sortFn);
    const sortOther = (a: (typeof detail.rows)[number], b: (typeof detail.rows)[number]) =>
      (b.scoreNum ?? -1) - (a.scoreNum ?? -1) ||
      b.commentCount - a.commentCount ||
      a.teacher.localeCompare(b.teacher, 'zh-CN');
    const recentOther = withoutGpa.filter((r) => r.recentTerms && r.recentTerms.length > 0).sort(sortOther);
    const olderOther = withoutGpa.filter((r) => !r.recentTerms || r.recentTerms.length === 0).sort(sortOther);

    const seen = new Map<string, number>();
    const mapRows = (list: typeof detail.rows) =>
      list.map((row, idx) => {
        const base = `${row.tid || row.teacher}|${row.variant ?? ''}`;
        const n = seen.get(base) ?? 0;
        seen.set(base, n + 1);
        return { row, rank: idx + 1, key: n ? `${base}#${n}` : base };
      });
    return {
      gpaRows: mapRows(sortedGpa),
      recentOtherRows: mapRows(recentOther),
      olderOtherRows: mapRows(olderOther),
    };
  }, [detail, rowSort]);

  const primaryTeacherRows = gpaRows.length + recentOtherRows.length;
  const totalTeacherRows = primaryTeacherRows + olderOtherRows.length;
  // Auto-show sections tab if a course has current/upcoming schedules but 0 GPA records yet.
  const effectiveDetailTab = detailTab === 'gpa' && detail && gpaRows.length === 0 && hasSections ? 'sections' : detailTab;

  const filterRow = ({ row }: { row: (typeof gpaRows)[number]['row'] }) => {
    const kw = rowFilter.trim().toLowerCase();
    if (!kw) return true;
    return (
      row.teacher.toLowerCase().includes(kw) ||
      (row.college && row.college.toLowerCase().includes(kw))
    );
  };

  const visibleGpaRows = useMemo(() => gpaRows.filter(filterRow), [gpaRows, rowFilter]);
  const visibleRecentOtherRows = useMemo(() => recentOtherRows.filter(filterRow), [recentOtherRows, rowFilter]);
  const visibleOlderOtherRows = useMemo(() => olderOtherRows.filter(filterRow), [olderOtherRows, rowFilter]);

  const { minG, rangeG } = useMemo(() => {
    const nums = gpaRows.map(({ row }) => gpaNum(row.gpa)).filter((n) => n >= 0);
    const lo = nums.length ? Math.min(...nums) : 0;
    const hi = nums.length ? Math.max(...nums) : 0;
    return { minG: lo, rangeG: hi - lo };
  }, [gpaRows]);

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
              <div style={{ minWidth: 0, flex: '1 1 220px' }}>
                <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, minWidth: 0, flexWrap: 'wrap' }}>
                  <h1 className="section-title" style={{ fontSize: 18 }}>
                    {displayCourse}
                  </h1>
                  {detail && !hasSections && (
                    <span className="tabular" style={{ fontSize: 12.5, color: 'var(--ink-muted)' }}>
                      {gpaRows.length > 0
                        ? `${gpaRows.length} 位老师`
                        : recentOtherRows.length > 0
                          ? `本学年 ${recentOtherRows.length} 位开课老师`
                          : totalTeacherRows > 0
                            ? `${totalTeacherRows} 位老师`
                            : ''}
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
                {detail?.englishName && (
                  <p className="course-english-name">{detail.englishName}</p>
                )}
              </div>

              <div className="course-detail-controls">
                {effectiveDetailTab === 'gpa' && gpaRows.length > 0 && (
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
                )}
                <button type="button" className="btn btn-ghost btn-sm" onClick={() => setAddModalOpen(true)}>
                  <Plus size={13.5} /> 上报绩点
                </button>
              </div>
            </div>

            {detail && hasCatalogMeta && (
              <div className="course-meta-strip">
                <div className="course-meta-facts">
                  {detail.code && (
                    <span className="course-meta-code tabular" title={detail.oldCode ? `旧代码：${detail.oldCode}` : undefined}>
                      {detail.code}
                      {detail.oldCode && <span className="course-meta-oldcode">（{detail.oldCode}）</span>}
                    </span>
                  )}
                  {detail.credits != null && (
                    <span className="course-meta-fact tabular">
                      {detail.credits.toFixed(1)} 学分
                      {detail.weeklyHours ? ` · ${detail.weeklyHours}` : ''}
                      {detail.totalHours ? ` · ${detail.totalHours} 学时` : ''}
                    </span>
                  )}
                  {detail.college && <span className="course-meta-fact">{detail.college}</span>}
                  {(detail.category || detail.generalGroup || detail.courseType) && (
                    <span className="course-meta-fact">
                      {[detail.category, detail.generalGroup, detail.courseType].filter(Boolean).join(' · ')}
                    </span>
                  )}
                </div>

                {(detail.generalBadge ||
                  (detail.certTypes && detail.certTypes.length > 0) ||
                  (detail.programTags && detail.programTags.length > 0) ||
                  detail.allowExempt ||
                  detail.allowMakeup ||
                  detail.recommendedGrade ||
                  detail.status === '停开' ||
                  detail.hasPrerequisite ||
                  detail.latestTerm) && (
                  <div className="course-meta-tags">
                    {detail.generalBadge && (
                      <span
                        className={`course-meta-tag ${detail.generalBadge === '通识核心课程' ? 'is-accent' : ''}`}
                      >
                        {detail.generalBadge}
                      </span>
                    )}
                    {detail.certTypes?.map((ct) => (
                      <span key={ct} className="course-meta-tag is-accent">
                        {ct}
                      </span>
                    ))}
                    {detail.programTags?.map((pt) => (
                      <span key={pt} className="course-meta-tag">
                        {pt}课程
                      </span>
                    ))}
                    {detail.allowExempt && (
                      <span className="course-meta-tag">{detail.allowExempt}</span>
                    )}
                    {detail.allowMakeup && (
                      <span className="course-meta-tag">{detail.allowMakeup}</span>
                    )}
                    {detail.recommendedGrade && (
                      <span className="course-meta-tag">建议{detail.recommendedGrade}</span>
                    )}
                    {detail.hasPrerequisite && !detail.prerequisites && (
                      <span className="course-meta-tag">有预修要求</span>
                    )}
                    {detail.status === '停开' && (
                      <span className="course-meta-tag is-muted">已停开</span>
                    )}
                    {detail.latestTerm && (
                      <span className="course-meta-tag is-term">
                        {detail.latestTerm}开课{detail.subTerm === '春夏' ? '（长学期）' : ''}
                      </span>
                    )}
                  </div>
                )}

                {(detail.prerequisites || detail.textbooks) && (
                  <div className="course-meta-notes">
                    {detail.prerequisites && (
                      <div className="course-meta-note">
                        <span className="course-meta-note-label">预修要求</span>
                        <span>{detail.prerequisites}</span>
                      </div>
                    )}
                    {detail.textbooks && (
                      <div className="course-meta-note">
                        <span className="course-meta-note-label">参考教材</span>
                        <span>{detail.textbooks}</span>
                      </div>
                    )}
                  </div>
                )}

                {detail.offerings && detail.offerings.length > 1 && (
                  <details className="course-offerings">
                    <summary className="course-offerings-summary">
                      全校 {detail.offerings.length} 个课号版本（{detail.offerings.map((o) => o.code).join(' / ')}）
                    </summary>
                    <div className="course-offerings-list">
                      {detail.offerings.map((o) => (
                        <div key={`${o.term}-${o.code}`} className="course-offering-row">
                          <span className="course-meta-code tabular">
                            {o.code}
                            {o.oldCode && <span className="course-meta-oldcode">（{o.oldCode}）</span>}
                          </span>
                          <span className="tabular">
                            {o.credits != null ? `${o.credits.toFixed(1)} 学分` : ''}
                            {o.weeklyHours ? ` · ${o.weeklyHours}` : ''}
                          </span>
                          <span>{[o.category, o.generalGroup, o.generalBadge].filter(Boolean).join(' · ')}</span>
                          {o.programTags && o.programTags.length > 0 && (
                            <span className="course-meta-tag">{o.programTags.join(' / ')}</span>
                          )}
                          {o.certTypes && o.certTypes.length > 0 && (
                            <span className="course-meta-tag is-accent">{o.certTypes.join(' / ')}</span>
                          )}
                        </div>
                      ))}
                    </div>
                  </details>
                )}
              </div>
            )}

            {detail && hasSections && (
              <div className="course-detail-tabs" role="tablist" aria-label="课程视图切换">
                <button
                  type="button"
                  role="tab"
                  aria-selected={effectiveDetailTab === 'gpa'}
                  className={`course-detail-tab ${effectiveDetailTab === 'gpa' ? 'active' : ''}`}
                  onClick={() => setDetailTab('gpa')}
                >
                  任课教师与绩点
                  <span className="tabular">{primaryTeacherRows || totalTeacherRows}</span>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={effectiveDetailTab === 'sections'}
                  className={`course-detail-tab ${effectiveDetailTab === 'sections' ? 'active' : ''}`}
                  onClick={() => setDetailTab('sections')}
                >
                  {activeSectionTerms.length > 0 ? '近期开课与课表' : '历史开课记录'}
                  <span className="tabular">{latestSectionCount} 班</span>
                </button>
              </div>
            )}

            {effectiveDetailTab === 'sections' && detail && hasSections ? (
              <SectionList
                mode="course"
                entityKey={displayCourse}
                terms={detail.sectionTerms!}
                initialSections={detail.sections ?? []}
              />
            ) : (
              <>
                {totalTeacherRows >= 10 && (
                  <div className="course-row-filter">
                    <Search size={13.5} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                    <input
                      type="search"
                      enterKeyHint="search"
                      value={rowFilter}
                      onChange={(e) => setRowFilter(e.target.value)}
                      placeholder="筛选任课老师或学院…"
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
                ) : totalTeacherRows === 0 ? (
                  <div style={{ textAlign: 'center', padding: '36px 16px' }}>
                    <p style={{ margin: '0 0 14px', color: 'var(--ink-muted)' }}>
                      {hasCatalogMeta
                        ? `该课程已收录于 ${detail?.latestTerm || '全校'}课表，暂无历史绩点记录。`
                        : '暂无该课程绩点记录。'}
                    </p>
                    <button type="button" className="btn btn-accent btn-sm" onClick={() => setAddModalOpen(true)}>
                      <Plus size={14} /> 上报首个绩点
                    </button>
                  </div>
                ) : visibleGpaRows.length === 0 && visibleRecentOtherRows.length === 0 && visibleOlderOtherRows.length === 0 ? (
                  <div style={{ textAlign: 'center', padding: '28px 16px', fontSize: 13.5, color: 'var(--ink-muted)' }}>
                    未找到包含「{rowFilter.trim()}」的任课老师
                  </div>
                ) : (
                  <div className="gpa-list">
                    {visibleGpaRows.map(({ row, rank, key }) => {
                      const gVal = gpaNum(row.gpa);
                      const gColor =
                        rangeG > 0 && gVal >= 0
                          ? scaleColor((gVal - minG) / rangeG, dark)
                          : gpaColor(row.gpa, dark);
                      const targetHref = row.tid
                        ? `/teacher/${row.tid}`
                        : `/?q=${encodeURIComponent(row.teacher)}`;

                      const { main: gpaMain, std: gpaStd } = splitGpaDisplay(row.gpa);
                      const recentLabel = formatShortRecentBadge(row.recentTerms);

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
                              {recentLabel && (
                                <span
                                  className="recent-term-pill"
                                  title={row.recentTerms?.join(' / ')}
                                >
                                  {recentLabel}
                                </span>
                              )}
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

                    {visibleRecentOtherRows.length > 0 && (
                      <>
                        <div className="gpa-other-divider">
                          本学年开课教师（暂无历史绩点 · {visibleRecentOtherRows.length} 位）
                        </div>
                        {visibleRecentOtherRows.map(({ row, key }) => {
                          const targetHref = row.tid
                            ? `/teacher/${row.tid}`
                            : `/?q=${encodeURIComponent(row.teacher)}`;
                          const recentLabel = formatShortRecentBadge(row.recentTerms);
                          return (
                            <Link
                              className="gpa-row is-catalog"
                              to={targetHref}
                              key={key}
                              onMouseEnter={() => {
                                if (row.tid) prefetchTeacherPage(qc, row.tid);
                              }}
                              onFocus={() => {
                                if (row.tid) prefetchTeacherPage(qc, row.tid);
                              }}
                            >
                              <span className="rank-num">—</span>

                              <div className="gpa-row-info">
                                <div className="gpa-row-title">
                                  <span className="gpa-row-teacher">
                                    <HighlightText text={row.teacher} query={rowFilter} />
                                  </span>
                                  {recentLabel && (
                                    <span className="recent-term-pill" title={row.recentTerms?.join(' / ')}>
                                      {recentLabel}
                                    </span>
                                  )}
                                  {row.college && <span className="gpa-row-college">{row.college}</span>}
                                </div>
                                <div className="gpa-row-meta">
                                  <span>{row.recentTerms?.join(' · ') || '近期开课'}</span>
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
                                <div className="gpa-row-gpa-val tabular" style={{ color: 'var(--ink-muted)', fontSize: 12.5, fontWeight: 500 }}>
                                  暂无绩点
                                </div>
                              </div>
                            </Link>
                          );
                        })}
                      </>
                    )}

                    {visibleOlderOtherRows.length > 0 && (
                      <details className="gpa-older-details" open={Boolean(rowFilter.trim())}>
                        <summary className="gpa-older-summary">
                          更早学期开课教师（{visibleOlderOtherRows.length} 位暂无历史绩点）
                        </summary>
                        <div>
                          {visibleOlderOtherRows.map(({ row, key }) => {
                            const targetHref = row.tid
                              ? `/teacher/${row.tid}`
                              : `/?q=${encodeURIComponent(row.teacher)}`;
                            return (
                              <Link
                                className="gpa-row is-catalog"
                                to={targetHref}
                                key={key}
                                onMouseEnter={() => {
                                  if (row.tid) prefetchTeacherPage(qc, row.tid);
                                }}
                                onFocus={() => {
                                  if (row.tid) prefetchTeacherPage(qc, row.tid);
                                }}
                              >
                                <span className="rank-num">—</span>

                                <div className="gpa-row-info">
                                  <div className="gpa-row-title">
                                    <span className="gpa-row-teacher">
                                      <HighlightText text={row.teacher} query={rowFilter} />
                                    </span>
                                    {row.college && <span className="gpa-row-college">{row.college}</span>}
                                  </div>
                                  <div className="gpa-row-meta">
                                    <span>历史开课</span>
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
                                  <div className="gpa-row-gpa-val tabular" style={{ color: 'var(--ink-muted)', fontSize: 12.5, fontWeight: 500 }}>
                                    暂无绩点
                                  </div>
                                </div>
                              </Link>
                            );
                          })}
                        </div>
                      </details>
                    )}
                  </div>
                )}
              </>
            )}
          </div>
        </section>
      ) : (
        <section id="discover" className="container discover-section">
          <div className="section-header" style={{ marginBottom: 10 }}>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, minWidth: 0 }}>
              <h2 className="section-title">
                {activePreset.id === 'hot' ? '热门课程绩点' : `${activePreset.label}课程`}
              </h2>
              {activePreset.id !== 'hot' && courseList && (
                <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                  {catalogTotal} 门
                </span>
              )}
            </div>
            <button
              type="button"
              className="btn btn-ghost btn-sm discover-add"
              aria-label="新增课程或报绩点"
              onClick={() => setAddModalOpen(true)}
            >
              <Plus size={16} /><span>新增课程 / 报绩点</span>
            </button>
          </div>

          <div className="course-filter-bar" role="tablist" aria-label="课程分类筛选">
            {CATALOG_PRESETS.map((preset) => (
              <button
                key={preset.id}
                type="button"
                role="tab"
                aria-selected={catalogPreset === preset.id}
                className={`course-filter-pill ${catalogPreset === preset.id ? 'active' : ''}`}
                onClick={() => {
                  setCatalogPreset(preset.id);
                  setCatalogPage(0);
                }}
              >
                {preset.label}
              </button>
            ))}
          </div>

          {courseList ? (
            <>
              <CourseGrid courses={courseList.courses} />
              {activePreset.id !== 'hot' && catalogTotalPages > 1 && (
                <div className="course-catalog-pager">
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    disabled={catalogPage <= 0 || courseListFetching}
                    onClick={() => setCatalogPage((p) => Math.max(0, p - 1))}
                  >
                    上一页
                  </button>
                  <span className="tabular" style={{ fontSize: 12.5, color: 'var(--ink-muted)' }}>
                    第 {catalogPage + 1} / {catalogTotalPages} 页
                  </span>
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    disabled={!courseList.hasMore || courseListFetching}
                    onClick={() => setCatalogPage((p) => p + 1)}
                  >
                    下一页
                  </button>
                </div>
              )}
            </>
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
