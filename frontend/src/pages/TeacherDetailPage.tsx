import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { usePageMeta } from '../lib/pageMeta';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AnimatePresence, motion } from 'motion/react';
import {
  ArrowLeft,
  BookPlus,
  Briefcase,
  Building2,
  ChevronDown,
  Compass,
  Flag,
  Mail,
  MapPin,
  MessageSquarePlus,
  Pencil,
  Search,
  Send,
  Sparkles,
  ThumbsDown,
  ThumbsUp,
  X,
} from 'lucide-react';
import { api, ApiError, isNotFound } from '../lib/api';
import { prefetchTeacherPage } from '../lib/boot';
import { gpaColor, gpaNum, scaleColor, scoreColor, splitGpaDisplay } from '../lib/colorScale';
import { useTheme } from '../lib/theme';
import type { CommentItem, CommentPage, CommentSort, TeacherDetail } from '../lib/types';
import TurnstileBox from '../components/TurnstileBox';
import { CommentListSkeleton, TeacherDetailSkeleton } from '../components/Skeletons';
import { ErrorState } from '../components/StateViews';
import AddEntityModal from '../components/AddEntityModal';
import CustomSelect from '../components/CustomSelect';
import ScorePicker, { scoreLabel } from '../components/ScorePicker';
import SectionList, { formatShortRecentBadge, isActiveTerm } from '../components/SectionList';
import HighlightText from '../components/HighlightText';

const KEYWORD_FILTERS = ['给分', '点名', '作业', '考试', '捞', '水'];
const PRESET_TAGS = ['给分好', '讲课清晰', '不点名', '点名频繁', '作业少', '作业多', '会捞人', '收获大'];
const PAGE_SIZE = 20;
const STICKY_HEADER_OFFSET = 64;
const GENERIC_DESCRIPTION = '浙江大学教师匿名评价、授课课程历史绩点与点名情况，来自同学的真实选课体验。';

interface CommentFilters {
  sort: CommentSort;
  page: number;
  source: 'all' | 'local';
  keyword: string;
  course: string;
  tag: string;
}

/** Single source of truth for the comments query shape (the boot payload / prefetchTeacherPage use the same key). */
function commentsQueryOptions(tid: string, f: CommentFilters) {
  return queryOptions({
    queryKey: ['comments', tid, f.sort, f.page, f.source, f.keyword, f.course, f.tag] as const,
    queryFn: ({ signal }) =>
      api.getComments(
        tid,
        {
          sort: f.sort,
          source: f.source,
          course: f.course,
          q: f.keyword,
          tag: f.tag,
          limit: PAGE_SIZE,
          offset: (f.page - 1) * PAGE_SIZE,
        },
        { signal }
      ),
    staleTime: 30 * 1000,
  });
}

type CommentsKey = ReturnType<typeof commentsQueryOptions>['queryKey'];

/** Compact page number sequence with ellipsis, e.g. [1, '…', 4, 5, 6, '…', 12]. */
function buildPageNumbers(current: number, total: number): Array<number | '…'> {
  if (total <= 5) return Array.from({ length: total }, (_, i) => i + 1);
  const pages = new Set<number>([1, total, current]);
  if (current > 1) pages.add(current - 1);
  if (current < total) pages.add(current + 1);
  if (current <= 2) pages.add(3);
  if (current >= total - 1) pages.add(total - 2);
  const sorted = Array.from(pages).sort((a, b) => a - b);
  const out: Array<number | '…'> = [];
  for (let i = 0; i < sorted.length; i++) {
    if (i > 0 && sorted[i] - sorted[i - 1] > 1) out.push('…');
    out.push(sorted[i]);
  }
  return out;
}

/** Local input state + 260ms debounce + IME guard; chip clicks / clears push through `value` immediately. */
function CommentKeywordSearch({ value, onCommit }: { value: string; onCommit: (next: string) => void }) {
  const [input, setInput] = useState(value);
  const [composing, setComposing] = useState(false);
  const committed = useRef(value);

  useEffect(() => {
    if (value !== committed.current) {
      committed.current = value;
      setInput(value);
    }
  }, [value]);

  useEffect(() => {
    if (composing) return;
    const next = input.trim();
    if (next === committed.current) return;
    const timer = window.setTimeout(() => {
      committed.current = next;
      onCommit(next);
    }, 260);
    return () => window.clearTimeout(timer);
  }, [input, composing, onCommit]);

  function commitNow(next: string) {
    if (next === committed.current) return;
    committed.current = next;
    onCommit(next);
  }

  return (
    <div className="comment-search">
      <Search size={13.5} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
      <input
        type="search"
        enterKeyHint="search"
        value={input}
        onChange={(e) => setInput(e.target.value)}
        onCompositionStart={() => setComposing(true)}
        onCompositionEnd={(e) => {
          setInput(e.currentTarget.value);
          setComposing(false);
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
            e.preventDefault();
            commitNow(input.trim());
          }
        }}
        placeholder="搜索评价…"
        aria-label="搜索评价"
      />
      {input && (
        <button
          type="button"
          onClick={() => {
            setInput('');
            commitNow('');
          }}
          aria-label="清除评价搜索"
          style={{ border: 'none', background: 'none', cursor: 'pointer', color: 'var(--ink-muted)', padding: 0 }}
        >
          <X size={13} />
        </button>
      )}
    </div>
  );
}

const CommentCard = memo(function CommentCard({
  comment: c,
  keyword,
  voteDisabled,
  onVote,
  onReport,
}: {
  comment: CommentItem;
  keyword: string;
  voteDisabled: boolean;
  onVote: (id: number, vote: -1 | 0 | 1) => void;
  onReport: (id: number) => void;
}) {
  return (
    <article className="comment-card">
      {(c.source === 'local' || c.courseName || c.tags.length > 0) && (
        <div className="comment-badges">
          {c.source === 'local' && (
            <span className="badge badge-warm">
              <Sparkles size={10} /> 本站新评
            </span>
          )}
          {c.courseName && (
            <Link to={`/course/${encodeURIComponent(c.courseName)}`} className="badge badge-accent">
              {c.courseName}
            </Link>
          )}
          {c.tags.map((tg) => (
            <span className="badge badge-neutral" key={tg}>
              #{tg}
            </span>
          ))}
        </div>
      )}

      <div className="comment-content">
        <HighlightText text={c.content} query={keyword} />
      </div>

      <div className="comment-footer">
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <div className="vote-pill" aria-label={`净票数 ${c.netVotes}`}>
            <button
              type="button"
              className={`vote-btn ${c.viewerVote === 1 ? 'active-up' : ''}`}
              disabled={voteDisabled}
              onClick={() => onVote(c.id, c.viewerVote === 1 ? 0 : 1)}
              aria-label="赞同"
              title="赞同"
            >
              <ThumbsUp size={12.5} />
            </button>
            <span className={`vote-count ${c.netVotes > 0 ? 'is-pos' : c.netVotes < 0 ? 'is-neg' : ''}`}>
              {c.netVotes}
            </span>
            <button
              type="button"
              className={`vote-btn ${c.viewerVote === -1 ? 'active-down' : ''}`}
              disabled={voteDisabled}
              onClick={() => onVote(c.id, c.viewerVote === -1 ? 0 : -1)}
              aria-label="反对"
              title="反对"
            >
              <ThumbsDown size={12.5} />
            </button>
          </div>

          <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
            {c.date}
          </span>
        </div>

        <button type="button" className="comment-report-btn" onClick={() => onReport(c.id)}>
          <Flag size={11.5} /> 举报
        </button>
      </div>
    </article>
  );
});

export default function TeacherDetailPage() {
  const { tid = '' } = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const qc = useQueryClient();
  const { dark } = useTheme();
  const composerRef = useRef<HTMLTextAreaElement>(null);
  const composerFormRef = useRef<HTMLFormElement>(null);
  const [section, setSection] = useState<'courses' | 'rating' | 'profile'>('courses');
  const [showCourses, setShowCourses] = useState(false);

  // Comment query state
  const [sort, setSort] = useState<CommentSort>('time');
  const [page, setPage] = useState(1);
  const [sourceFilter, setSourceFilter] = useState<'all' | 'local'>('all');
  const [keyword, setKeyword] = useState('');
  const [courseFilter, setCourseFilter] = useState('');
  const [tagFilter, setTagFilter] = useState('');
  const panelRef = useRef<HTMLElement>(null);

  // Inline composer state
  const [composerOpen, setComposerOpen] = useState(false);
  const [draftContent, setDraftContent] = useState('');
  const [draftCourse, setDraftCourse] = useState('');
  const [customCourseMode, setCustomCourseMode] = useState(false);
  const [draftTags, setDraftTags] = useState<string[]>([]);
  const [draftScore, setDraftScore] = useState<number | null>(null);
  const [draftRollCall, setDraftRollCall] = useState<-1 | 0 | 1>(0);
  const [turnstileToken, setTurnstileToken] = useState('');
  const [commentTurnstileReset, setCommentTurnstileReset] = useState(0);
  const [formError, setFormError] = useState<string | null>(null);

  // Modals & UI feedback
  const [addCourseOpen, setAddCourseOpen] = useState(false);
  const [profileModalOpen, setProfileModalOpen] = useState(false);
  const [hoverScore, setHoverScore] = useState<number | null>(null);
  const [toast, setToast] = useState<{ text: string; tone: 'ok' | 'warn' } | null>(null);

  // Profile editor state
  const [profTitle, setProfTitle] = useState('');
  const [profDept, setProfDept] = useState('');
  const [profEmail, setProfEmail] = useState('');
  const [profOffice, setProfOffice] = useState('');
  const [profResearch, setProfResearch] = useState('');
  const [profBio, setProfBio] = useState('');
  const [profTurnstile, setProfTurnstile] = useState('');
  const [profTurnstileReset, setProfTurnstileReset] = useState(0);
  const [profError, setProfError] = useState<string | null>(null);

  const toastTimerRef = useRef<number | null>(null);

  const showToast = useCallback((msg: string, tone: 'ok' | 'warn' = 'ok') => {
    setToast({ text: msg, tone });
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => setToast(null), 2800);
  }, []);

  useEffect(
    () => () => {
      if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    },
    []
  );

  // Escape closes the profile editor
  useEffect(() => {
    if (!profileModalOpen) return;
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === 'Escape' && !e.defaultPrevented && !e.isComposing) setProfileModalOpen(false);
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [profileModalOpen]);

  function openAndFocusComposer() {
    setComposerOpen(true);
    requestAnimationFrame(() => {
      const form = composerFormRef.current;
      if (form) {
        const target = Math.max(0, window.scrollY + form.getBoundingClientRect().top - STICKY_HEADER_OFFSET - 8);
        window.scrollTo({ top: target, behavior: 'smooth' });
      }
      composerRef.current?.focus({ preventScroll: true });
    });
  }

  const {
    data: teacher,
    isLoading,
    isFetching: teacherFetching,
    error,
    refetch: refetchTeacher,
  } = useQuery({
    queryKey: ['teacher', tid],
    queryFn: ({ signal }) => api.getTeacher(tid, { signal }),
    enabled: Boolean(tid),
    staleTime: 60 * 1000,
  });

  const filters = useMemo<CommentFilters>(
    () => ({ sort, page, source: sourceFilter, keyword, course: courseFilter, tag: tagFilter }),
    [sort, page, sourceFilter, keyword, courseFilter, tagFilter]
  );
  const commentsKey: CommentsKey = useMemo(() => commentsQueryOptions(tid, filters).queryKey, [tid, filters]);

  // Alias (merged teacher) redirect: carry the data over so the canonical URL renders without a second skeleton.
  useEffect(() => {
    if (!teacher || !teacher.tid || !tid || teacher.tid === tid) return;
    qc.setQueryData(['teacher', teacher.tid], teacher);
    const firstPage = qc.getQueryData<CommentPage>(['comments', tid, 'time', 1, 'all', '', '', '']);
    if (firstPage) {
      qc.setQueryData(['comments', teacher.tid, 'time', 1, 'all', '', '', ''], { ...firstPage, tid: teacher.tid });
    } else {
      prefetchTeacherPage(qc, teacher.tid);
    }
    navigate(`/teacher/${teacher.tid}`, { replace: true });
  }, [teacher, tid, navigate, qc]);

  usePageMeta(
    teacher ? `${teacher.name} 教师评价与课程绩点 · 浙江大学 · 查老师 Pro` : '教师评价 · 查老师 Pro',
    teacher
      ? `查看浙江大学${teacher.college}${teacher.name}老师的 ${teacher.commentCount} 条匿名评价、教学评分、点名情况和所授课程历史绩点。`
      : GENERIC_DESCRIPTION,
    Boolean(error)
  );

  const { data: siteConfig } = useQuery({
    queryKey: ['config'],
    queryFn: ({ signal }) => api.getConfig({ signal }),
    staleTime: 30 * 1000,
  });

  const campusBlocked = Boolean(siteConfig?.campusWriteRequired && !siteConfig?.campusVerified);

  const {
    data: commentsData,
    isFetching: commentsFetching,
    isPlaceholderData: commentsPlaceholder,
    isError: commentsIsError,
    error: commentsError,
    refetch: refetchComments,
  } = useQuery({
    ...commentsQueryOptions(tid, filters),
    enabled: Boolean(tid),
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[1] === tid ? prev : undefined),
  });
  const commentsRefreshing = commentsFetching && commentsPlaceholder;
  const commentsTotal = commentsData?.total;

  // Warm the next page, and (once, after the first load) the other sort's first page.
  const warmedSortRef = useRef<string | null>(null);
  useEffect(() => {
    if (!tid || !commentsData || commentsPlaceholder) return;
    const lastPage = Math.max(1, Math.ceil((commentsTotal ?? 0) / PAGE_SIZE));
    if (page < lastPage) {
      void qc.prefetchQuery(commentsQueryOptions(tid, { ...filters, page: page + 1 }));
    }
    if (warmedSortRef.current !== tid) {
      warmedSortRef.current = tid;
      void qc.prefetchQuery(commentsQueryOptions(tid, { ...filters, sort: sort === 'time' ? 'rate' : 'time', page: 1 }));
    }
  }, [qc, tid, commentsData, commentsPlaceholder, commentsTotal, page, filters, sort]);

  function scrollPanelIntoView() {
    const el = panelRef.current;
    if (!el) return;
    const top = el.getBoundingClientRect().top;
    if (top < STICKY_HEADER_OFFSET) {
      window.scrollTo({ top: Math.max(0, window.scrollY + top - STICKY_HEADER_OFFSET), behavior: 'instant' });
    }
  }

  function changeSort(next: CommentSort) {
    setSort(next);
    setPage(1);
    scrollPanelIntoView();
  }

  function changePage(nextPage: number) {
    setPage(nextPage);
    scrollPanelIntoView();
  }

  const applyKeyword = useCallback((next: string) => {
    setKeyword(next);
    setPage(1);
  }, []);

  const rateMutation = useMutation({
    mutationFn: (payload: { score?: number; rollCall?: -1 | 0 | 1 }) => api.rateTeacher(tid, payload),
    onMutate: async (payload) => {
      await qc.cancelQueries({ queryKey: ['teacher', tid] });
      const prev = qc.getQueryData<TeacherDetail>(['teacher', tid]);
      if (prev) {
        const curVR = prev.viewerRating ?? { score: null, rollCall: 0 };
        qc.setQueryData<TeacherDetail>(['teacher', tid], {
          ...prev,
          viewerRating: {
            score: payload.score !== undefined ? payload.score : curVR.score,
            rollCall: payload.rollCall !== undefined ? payload.rollCall : curVR.rollCall,
          },
        });
      }
      return { prev };
    },
    onSuccess: (updated: TeacherDetail, vars) => {
      qc.setQueryData(['teacher', tid], updated);
      void qc.invalidateQueries({ queryKey: ['discover'] });
      if (vars.rollCall === 0 && vars.score === undefined) {
        showToast('已取消点名投票', 'ok');
      } else {
        showToast('已更新你的匿名评分', 'ok');
      }
    },
    onError: (err, _vars, ctx) => {
      if (ctx?.prev) qc.setQueryData(['teacher', tid], ctx.prev);
      if (err instanceof ApiError && err.code === 'zju_campus_ip_required') {
        void qc.invalidateQueries({ queryKey: ['config'] });
        showToast(err.message, 'warn');
      } else {
        showToast(err instanceof ApiError ? err.message : '操作失败', 'warn');
      }
    },
  });

  const profileMutation = useMutation({
    mutationFn: () =>
      api.updateTeacherProfile(tid, {
        title: profTitle,
        department: profDept,
        email: profEmail,
        office: profOffice,
        researchAreas: profResearch,
        bio: profBio,
        turnstileToken: profTurnstile || undefined,
      }),
    onSuccess: (res) => {
      setProfileModalOpen(false);
      setProfError(null);
      setProfTurnstileReset((n) => n + 1);
      showToast(res.message || '档案补充已提交审核，通过后更新', 'ok');
    },
    onError: (err) => {
      setProfTurnstileReset((n) => n + 1);
      setProfError(err instanceof ApiError ? err.message : '保存失败');
    },
  });

  const commentMutation = useMutation({
    mutationFn: () =>
      api.createComment(tid, {
        courseName: draftCourse.trim() || undefined,
        content: draftContent.trim(),
        tags: draftTags,
        score: draftScore ?? undefined,
        rollCall: draftRollCall,
        turnstileToken: turnstileToken || undefined,
      }),
    onSuccess: (res) => {
      if (res.teacher) qc.setQueryData(['teacher', tid], res.teacher);
      void qc.invalidateQueries({ queryKey: ['comments', tid] });
      void qc.invalidateQueries({ queryKey: ['discover'] });
      setDraftContent('');
      setDraftCourse('');
      setCustomCourseMode(false);
      setDraftTags([]);
      setDraftScore(null);
      setDraftRollCall(0);
      setComposerOpen(false);
      setFormError(null);
      setCommentTurnstileReset((n) => n + 1);
      setSort('time');
      setPage(1);
      showToast('匿名评价已发布');
    },
    onError: (err) => {
      setCommentTurnstileReset((n) => n + 1);
      setFormError(err instanceof ApiError ? err.message : '发布失败，请稍后重试');
    },
  });

  const voteMutation = useMutation({
    mutationFn: ({ id, vote }: { id: number; vote: -1 | 0 | 1; key: CommentsKey }) => api.voteComment(id, vote),
    onMutate: async ({ id, vote, key }) => {
      await qc.cancelQueries({ queryKey: key });
      const prevItem = qc.getQueryData<CommentPage>(key)?.comments.find((c) => c.id === id);
      qc.setQueryData<CommentPage>(key, (cur) =>
        cur && {
          ...cur,
          comments: cur.comments.map((c: CommentItem) =>
            c.id === id ? { ...c, viewerVote: vote, netVotes: c.netVotes + (vote - c.viewerVote) } : c
          ),
        }
      );
      return { prevItem };
    },
    onError: (err, { id, key }, ctx) => {
      const prev = ctx?.prevItem;
      if (prev) {
        qc.setQueryData<CommentPage>(key, (cur) =>
          cur && {
            ...cur,
            comments: cur.comments.map((c: CommentItem) =>
              c.id === id ? { ...c, viewerVote: prev.viewerVote, netVotes: prev.netVotes } : c
            ),
          }
        );
      }
      if (err instanceof ApiError && err.code === 'zju_campus_ip_required') {
        void qc.invalidateQueries({ queryKey: ['config'] });
        showToast(err.message, 'warn');
      } else {
        showToast(err instanceof ApiError ? err.message : '操作失败，请稍后重试', 'warn');
      }
    },
    onSuccess: (res, { key }) => {
      qc.setQueryData<CommentPage>(key, (cur) =>
        cur && {
          ...cur,
          comments: cur.comments.map((c: CommentItem) =>
            c.id === res.id
              ? { ...c, likes: res.likes, dislikes: res.dislikes, netVotes: res.netVotes, viewerVote: res.viewerVote }
              : c
          ),
        }
      );
    },
  });

  const { mutate: castVote } = voteMutation;
  const handleVote = useCallback(
    (id: number, vote: -1 | 0 | 1) => castVote({ id, vote, key: commentsKey }),
    [castVote, commentsKey]
  );

  const handleReport = useCallback(
    async (id: number) => {
      try {
        await api.reportComment(id);
        showToast('已提交反馈', 'ok');
      } catch (err) {
        if (err instanceof ApiError && err.code === 'zju_campus_ip_required') {
          void qc.invalidateQueries({ queryKey: ['config'] });
        }
        showToast(err instanceof ApiError ? err.message : '操作失败，请稍后重试', 'warn');
      }
    },
    [qc, showToast]
  );

  const uniqueCourseNames = useMemo(
    () => Array.from(new Set((teacher?.courses ?? []).map((c) => c.name).filter(Boolean))),
    [teacher?.courses]
  );

  function openProfileEditor(t: TeacherDetail) {
    setProfTitle(t.title || '');
    setProfDept(t.department || '');
    setProfEmail(t.email || '');
    setProfOffice(t.office || '');
    setProfResearch(t.researchAreas || '');
    setProfBio(t.bio || '');
    setProfError(null);
    setProfileModalOpen(true);
  }

  if (isLoading) return <TeacherDetailSkeleton />;

  if (!teacher) {
    if (error && !isNotFound(error)) {
      return (
        <div className="container container-narrow">
          <div className="panel" style={{ textAlign: 'center' }}>
            <ErrorState error={error} onRetry={() => void refetchTeacher()} retrying={teacherFetching} />
            <div style={{ paddingBottom: 20 }}>
              <Link to="/" className="btn btn-ghost btn-sm">
                返回首页
              </Link>
            </div>
          </div>
        </div>
      );
    }
    return (
      <div className="container container-narrow">
        <div className="panel" style={{ textAlign: 'center', padding: '44px 24px' }}>
          <h1 style={{ margin: '0 0 8px', fontSize: 20 }}>未找到这位老师</h1>
          <p style={{ color: 'var(--ink-muted)', margin: '0 0 18px', fontSize: 14 }}>
            {error instanceof ApiError ? error.message : '该老师可能不存在或尚未收录。'}
          </p>
          <Link to="/" className="btn btn-primary">
            返回首页
          </Link>
        </div>
      </div>
    );
  }

  const heroColor = scoreColor(teacher.score, dark);
  const maxDist = Math.max(1, ...teacher.scoreDistribution.map((b) => b.count));
  const hasLocalDist = teacher.scoreDistribution.some((b) => b.count > 0);
  const hasProfile = Boolean(
    teacher.department || teacher.title || teacher.email || teacher.office || teacher.researchAreas || teacher.bio
  );
  const effectiveSection = !hasProfile && section === 'profile' ? 'courses' : section;

  const gpaVals = teacher.courses.map((c) => gpaNum(c.gpa)).filter((n) => n >= 0);
  const minG = gpaVals.length ? Math.min(...gpaVals) : 0;
  const maxG = gpaVals.length ? Math.max(...gpaVals) : 0;
  const rangeG = maxG - minG;

  // Prioritize courses with GPA or offered in the current/next term; fold older no-GPA courses quietly.
  const primaryCourses = teacher.courses.filter(
    (c) => gpaNum(c.gpa) >= 0 || (c.recentTerms && c.recentTerms.length > 0)
  );
  const olderCatalogCourses = teacher.courses.filter(
    (c) => gpaNum(c.gpa) < 0 && (!c.recentTerms || c.recentTerms.length === 0)
  );
  const displaySidebarCourses = primaryCourses.length > 0 ? primaryCourses : teacher.courses;
  const hiddenOlderCourses = primaryCourses.length > 0 ? olderCatalogCourses : [];
  const activeSectionTerms = (teacher.sectionTerms ?? []).filter((t) => isActiveTerm(t.term));

  const totalComments = commentsData?.total ?? teacher.commentCount;
  const filtered = sourceFilter !== 'all' || Boolean(keyword || courseFilter || tagFilter);
  const totalPages = Math.max(1, Math.ceil(totalComments / PAGE_SIZE));
  const pageNumbers = buildPageNumbers(page, totalPages);
  const showLocalChip = teacher.breakdown.localCommentCount > 0 || sourceFilter === 'local';
  const showCourseSelect = uniqueCourseNames.length > 1 || Boolean(courseFilter);
  const currentRollCall = teacher.viewerRating?.rollCall ?? 0;

  function toggleTag(tag: string) {
    setDraftTags((prev) =>
      prev.includes(tag) ? prev.filter((x) => x !== tag) : prev.length < 5 ? [...prev, tag] : prev
    );
  }

  function clearAllCommentFilters() {
    setSourceFilter('all');
    setKeyword('');
    setCourseFilter('');
    setTagFilter('');
    setPage(1);
  }

  return (
    <div className="container">
      <div className="teacher-actions">
        <button
          type="button"
          className="teacher-text-action"
          onClick={() => (location.key !== 'default' ? navigate(-1) : navigate('/'))}
        >
          <ArrowLeft size={15} /> 返回
        </button>

        <div className="teacher-action-links">
          {!hasProfile && (
            <button
              type="button"
              className="teacher-text-action teacher-mobile-profile-btn"
              onClick={() => openProfileEditor(teacher)}
            >
              <Pencil size={12.5} /> 补充档案
            </button>
          )}
          <button type="button" className="btn btn-primary btn-sm" onClick={openAndFocusComposer}>
            <MessageSquarePlus size={14} /> 写评价
          </button>
        </div>
      </div>

      {/* Apple Dynamic Island Centered Floating Toast */}
      <div className="dynamic-toast-layer" role="status" aria-live="polite">
        <AnimatePresence>
          {toast && (
            <motion.div
              key={toast.text}
              className="dynamic-island-toast"
              initial={{ opacity: 0, y: -14, scale: 0.92 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: -10, scale: 0.94 }}
              transition={{ type: 'spring', stiffness: 460, damping: 32, mass: 0.8 }}
            >
              <span className={`island-dot island-dot-${toast.tone}`} aria-hidden="true" />
              <span className="island-text">{toast.text}</span>
            </motion.div>
          )}
        </AnimatePresence>
      </div>

      <div className="detail-grid">
        {/* LEFT STICKY SIDEBAR — Unified Single Architectural Surface */}
        <aside className="detail-sidebar">
          <div className="panel sidebar-unified" data-section={effectiveSection}>
            {/* Section 1: Identity, Hero Score, Aligned Stats & Profile */}
            <section className="sidebar-section teacher-overview">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                    <h1>{teacher.name}</h1>
                    {teacher.title && <span className="badge badge-neutral">{teacher.title}</span>}
                    {(teacher.source === 'local' || teacher.source === 'catalog') && (
                      <span className="badge badge-warm">
                        <Sparkles size={10} /> {teacher.source === 'catalog' ? '教务收录' : '新收录'}
                      </span>
                    )}
                  </div>
                  <p style={{ margin: '3px 0 0', fontSize: 13.5, color: 'var(--ink-muted)' }}>
                    {teacher.college || '浙江大学'}
                  </p>
                </div>
                <div style={{ textAlign: 'right', flexShrink: 0 }}>
                  <div className="score-hero-num" style={{ color: heroColor || 'var(--ink-muted)' }}>
                    {teacher.score}
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--ink-muted)', marginTop: 2 }}>综合评分</div>
                </div>
              </div>

              <div className="stat-row">
                <div className="stat-cell">
                  <span className="stat-value">{teacher.ratingCount}</span>
                  <span className="stat-label">评分人数</span>
                </div>
                <div className="stat-cell">
                  <span className="stat-value">{teacher.rollCallRate}</span>
                  <span className="stat-label">点名倾向</span>
                </div>
                <div className="stat-cell">
                  <span className="stat-value">{teacher.commentCount}</span>
                  <span className="stat-label">评价数</span>
                </div>
              </div>

              {/* Mobile Section Tabs: 2 clean tabs by default; 3rd Profile tab only when profile info exists */}
              <div className="teacher-sections" role="group" aria-label="教师详情切换">
                <button
                  type="button"
                  aria-pressed={effectiveSection === 'courses'}
                  onClick={() => setSection('courses')}
                >
                  课程绩点 {displaySidebarCourses.length}
                </button>
                <button
                  type="button"
                  aria-pressed={effectiveSection === 'rating'}
                  onClick={() => setSection('rating')}
                >
                  打分与点名
                </button>
                {hasProfile && (
                  <button
                    type="button"
                    aria-pressed={effectiveSection === 'profile'}
                    onClick={() => setSection('profile')}
                  >
                    教师档案
                  </button>
                )}
              </div>

              <div className="profile-meta-list">
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 2 }}>
                  <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--ink-muted)' }}>教师档案</span>
                  <button
                    type="button"
                    className="inline-accent-link"
                    onClick={() => openProfileEditor(teacher)}
                  >
                    <Pencil size={11} /> 补充档案
                  </button>
                </div>

                {teacher.department && (
                  <div className="profile-meta-row">
                    <Building2 size={13} />
                    <span>{teacher.department}</span>
                  </div>
                )}
                {teacher.title && (
                  <div className="profile-meta-row">
                    <Briefcase size={13} />
                    <span>{teacher.title}</span>
                  </div>
                )}
                {teacher.office && (
                  <div className="profile-meta-row">
                    <MapPin size={13} />
                    <span>{teacher.office}</span>
                  </div>
                )}
                {teacher.email && (
                  <div className="profile-meta-row">
                    <Mail size={13} />
                    <a href={`mailto:${teacher.email}`} style={{ color: 'var(--accent)' }}>
                      {teacher.email}
                    </a>
                  </div>
                )}
                {teacher.researchAreas && (
                  <div className="profile-meta-row">
                    <Compass size={13} />
                    <span>{teacher.researchAreas}</span>
                  </div>
                )}
                {teacher.bio && (
                  <p style={{ margin: '4px 0 0', fontSize: 12.5, color: 'var(--ink-secondary)', lineHeight: 1.5 }}>
                    {teacher.bio}
                  </p>
                )}
              </div>

              {/* Secondary stats tucked quietly inside collapsible disclosure */}
              <details className="subtle-details">
                <summary>
                  <span>数据来源与细分</span>
                  <ChevronDown size={13} />
                </summary>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4, marginTop: 8 }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                    <span>源站历史基线</span>
                    <span className="tabular">
                      {teacher.breakdown.upstreamScore !== null
                        ? `${teacher.breakdown.upstreamScore.toFixed(2)} 分 · ${teacher.breakdown.upstreamRatingCount} 人`
                        : '无'}
                    </span>
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                    <span>本站新增统计</span>
                    <span className="tabular">
                      {teacher.breakdown.localRatingCount > 0 && teacher.breakdown.localScore !== null
                        ? `${teacher.breakdown.localScore.toFixed(2)} 分 · ${teacher.breakdown.localRatingCount} 人`
                        : '0 人'}
                    </span>
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                    <span>教师编号</span>
                    <span className="tabular">#{teacher.tid}</span>
                  </div>
                </div>
              </details>
            </section>

            {/* Section 2: Tactile Anonymous Rating & Roll-Call */}
            <section className="sidebar-section teacher-rating">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
                <span style={{ fontSize: 13.5, fontWeight: 600 }}>匿名打分</span>
                {(() => {
                  const preview = hoverScore ?? teacher.viewerRating?.score ?? null;
                  if (preview) {
                    const col = scaleColor((preview - 1) / 9, dark);
                    return (
                      <span className="score-readout" style={{ color: col }}>
                        <strong className="tabular">{preview}</strong>
                        <span className="score-readout-sub">分 · {scoreLabel(preview)}</span>
                      </span>
                    );
                  }
                  return (
                    <span style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                      {campusBlocked ? '需首次校园网认证' : '轻点或滑动 1–10 分'}
                    </span>
                  );
                })()}
              </div>

              <div style={{ marginTop: 10 }}>
                <ScorePicker
                  value={teacher.viewerRating?.score ?? null}
                  disabled={rateMutation.isPending}
                  onHoverChange={setHoverScore}
                  onChange={(val) => {
                    if (val !== null) rateMutation.mutate({ score: val });
                  }}
                />
              </div>

              <div className="rollcall-seg" role="group" aria-label="点名倾向投票">
                <button
                  type="button"
                  className={`rollcall-seg-btn ${currentRollCall === 1 ? 'active-yes' : ''}`}
                  aria-pressed={currentRollCall === 1}
                  disabled={rateMutation.isPending}
                  onClick={() => rateMutation.mutate({ rollCall: currentRollCall === 1 ? 0 : 1 })}
                >
                  <span className="rollcall-dot yes" aria-hidden="true" />
                  <span>会点名</span>
                  {teacher.breakdown.localRollCallYes > 0 && (
                    <span className="rollcall-count tabular">{teacher.breakdown.localRollCallYes}</span>
                  )}
                </button>
                <button
                  type="button"
                  className={`rollcall-seg-btn ${currentRollCall === -1 ? 'active-no' : ''}`}
                  aria-pressed={currentRollCall === -1}
                  disabled={rateMutation.isPending}
                  onClick={() => rateMutation.mutate({ rollCall: currentRollCall === -1 ? 0 : -1 })}
                >
                  <span className="rollcall-dot no" aria-hidden="true" />
                  <span>不点名</span>
                  {teacher.breakdown.localRollCallNo > 0 && (
                    <span className="rollcall-count tabular">{teacher.breakdown.localRollCallNo}</span>
                  )}
                </button>
              </div>
            </section>

            {hasLocalDist && (
              <section className="sidebar-section teacher-rating">
                <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 8 }}>评分分布</div>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                  {[...teacher.scoreDistribution].reverse().map((b) => (
                    <div className="hist-row" key={b.score}>
                      <span className="tabular">{b.score}</span>
                      <div className="hist-track">
                        <div
                          className="hist-bar"
                          style={{
                            width: `${(b.count / maxDist) * 100}%`,
                            background: scaleColor((b.score - 1) / 9, dark),
                          }}
                        />
                      </div>
                      <span className="tabular" style={{ textAlign: 'right', color: 'var(--ink-muted)' }}>
                        {b.count}
                      </span>
                    </div>
                  ))}
                </div>
              </section>
            )}

            {/* Section 3: Courses & GPA Hairline List */}
            <section className="sidebar-section teacher-courses">
              <div className="section-header teacher-courses-head">
                <h2 className="section-title" style={{ fontSize: 13.5 }}>
                  所授课程与绩点
                  <span className="tabular" style={{ fontSize: 12, fontWeight: 500, color: 'var(--ink-muted)' }}>
                    {displaySidebarCourses.length}
                  </span>
                </h2>
                <button
                  type="button"
                  className="inline-accent-link teacher-courses-add-desktop"
                  onClick={() => setAddCourseOpen(true)}
                >
                  <BookPlus size={12.5} /> 报绩点
                </button>
              </div>

              {teacher.courses.length === 0 ? (
                <div className="teacher-courses-empty">
                  <span>暂无课程绩点</span>
                  <button type="button" className="inline-accent-link" onClick={() => setAddCourseOpen(true)}>
                    <BookPlus size={12.5} /> 报绩点
                  </button>
                </div>
              ) : (
                <>
                  <div className="sidebar-course-list" data-expanded={showCourses}>
                    {displaySidebarCourses.map((c, idx) => {
                      const gVal = gpaNum(c.gpa);
                      const col =
                        rangeG > 0 && gVal >= 0
                          ? scaleColor((gVal - minG) / rangeG, dark)
                          : gpaColor(c.gpa, dark);
                      const { main: gMain, std: gStd } = splitGpaDisplay(c.gpa);
                      const recentLabel = formatShortRecentBadge(c.recentTerms);
                      return (
                        <Link
                          key={`${c.name}-${idx}`}
                          to={`/course/${encodeURIComponent(c.name)}`}
                          className="sidebar-course-row"
                        >
                          <div className="sidebar-course-left">
                            <div className="sidebar-course-name-row">
                              <span className="sidebar-course-name">{c.name}</span>
                              {recentLabel && <span className="recent-term-pill">{recentLabel}</span>}
                            </div>
                            {(c.count || c.credits != null) && (
                              <span className="sidebar-course-count tabular">
                                {[c.count ? `${c.count} 人` : '', c.credits != null ? `${c.credits.toFixed(1)} 学分` : '']
                                  .filter(Boolean)
                                  .join(' · ')}
                              </span>
                            )}
                          </div>
                          <div className="sidebar-course-right">
                            {gMain === 'N/A' ? (
                              <span className="sidebar-course-std">暂无绩点</span>
                            ) : (
                              <>
                                <span className="sidebar-course-gpa tabular" style={{ color: col }}>
                                  {gMain}
                                </span>
                                {gStd && <span className="sidebar-course-std tabular">{gStd}</span>}
                              </>
                            )}
                          </div>
                        </Link>
                      );
                    })}
                  </div>

                  {hiddenOlderCourses.length > 0 && (
                    <details className="sidebar-older-courses">
                      <summary className="sidebar-older-summary">
                        更早授课记录（{hiddenOlderCourses.length} 门）
                      </summary>
                      <div className="sidebar-course-list" data-expanded={true}>
                        {hiddenOlderCourses.map((c, idx) => (
                          <Link
                            key={`old-${c.name}-${idx}`}
                            to={`/course/${encodeURIComponent(c.name)}`}
                            className="sidebar-course-row"
                          >
                            <div className="sidebar-course-left">
                              <span className="sidebar-course-name">{c.name}</span>
                              {c.credits != null && (
                                <span className="sidebar-course-count tabular">{c.credits.toFixed(1)} 学分</span>
                              )}
                            </div>
                            <div className="sidebar-course-right">
                              <span className="sidebar-course-std">历史</span>
                            </div>
                          </Link>
                        ))}
                      </div>
                    </details>
                  )}

                  <div className="teacher-courses-mobile-foot">
                    {displaySidebarCourses.length > 3 ? (
                      <button
                        type="button"
                        className="course-expansion"
                        aria-expanded={showCourses}
                        onClick={() => setShowCourses((v) => !v)}
                      >
                        {showCourses ? '收起课程' : `展开全部 ${displaySidebarCourses.length} 门`}
                        <ChevronDown size={12} />
                      </button>
                    ) : (
                      <span />
                    )}
                    <button
                      type="button"
                      className="inline-accent-link"
                      onClick={() => setAddCourseOpen(true)}
                    >
                      <BookPlus size={12.5} /> 报绩点
                    </button>
                  </div>
                </>
              )}
            </section>
          </div>
        </aside>

        {/* RIGHT MAIN COLUMN — Current/upcoming teaching schedules & reviews */}
        <div className="detail-main">
          {teacher.sectionTerms && teacher.sectionTerms.length > 0 && (
            activeSectionTerms.length > 0 ? (
              <section className="panel teacher-schedule-panel">
                <SectionList
                  mode="teacher"
                  entityKey={teacher.tid}
                  terms={teacher.sectionTerms}
                  initialSections={teacher.sections ?? []}
                  title="近期开课"
                />
              </section>
            ) : (
              <section className="panel teacher-schedule-panel is-muted">
                <details>
                  <summary className="teacher-schedule-summary">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flexWrap: 'wrap' }}>
                      <h2 className="section-title" style={{ fontSize: 14.5, color: 'var(--ink-secondary)' }}>
                        历史开课记录
                      </h2>
                      <span style={{ fontSize: 12, color: 'var(--ink-muted)' }} className="tabular">
                        本学年未开课 · 最近 {teacher.sectionTerms[0].termLabel}
                      </span>
                    </div>
                    <ChevronDown size={15} className="teacher-schedule-chevron" />
                  </summary>
                  <div style={{ marginTop: 12 }}>
                    <SectionList
                      mode="teacher"
                      entityKey={teacher.tid}
                      terms={teacher.sectionTerms}
                      initialSections={teacher.sections ?? []}
                    />
                  </div>
                </details>
              </section>
            )
          )}

          <section className="panel" ref={panelRef}>
            <div className="section-header">
              <h2 className="section-title">
                同学评价
                <span className="badge badge-neutral tabular">
                  {filtered ? '匹配 ' : totalComments !== teacher.commentCount ? '可见 ' : ''}
                  {totalComments}
                </span>
              </h2>

              <div className="discover-tabs-pill comment-sort">
                {(
                  [
                    { id: 'time', label: '最新' },
                    { id: 'rate', label: '高赞' },
                  ] as const
                ).map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    className={`nav-pill ${sort === item.id ? 'active' : ''}`}
                    aria-pressed={sort === item.id}
                    onClick={() => changeSort(item.id)}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
            </div>

            {/* Inline Expanding Comment Composer */}
            <form
              ref={composerFormRef}
              className={`composer-box ${composerOpen ? 'expanded' : ''}`}
              onSubmit={(e) => {
                e.preventDefault();
                if (draftContent.trim().length < 2) {
                  setFormError('评价内容至少需要 2 个字');
                  return;
                }
                setFormError(null);
                commentMutation.mutate();
              }}
            >
              <textarea
                ref={composerRef}
                className="composer-textarea"
                rows={composerOpen ? 3 : 1}
                value={draftContent}
                onFocus={() => setComposerOpen(true)}
                onChange={(e) => setDraftContent(e.target.value)}
                aria-label={`写下对 ${teacher.name} 老师的匿名评价`}
                placeholder="写下你的匿名评价…"
                maxLength={2000}
              />

              <AnimatePresence initial={false}>
                {composerOpen && (
                  <motion.div
                    initial={{ opacity: 0, height: 0 }}
                    animate={{ opacity: 1, height: 'auto' }}
                    exit={{ opacity: 0, height: 0 }}
                    transition={{ duration: 0.16 }}
                    style={{ overflow: 'hidden' }}
                  >
                    <div className="composer-options">
                      <div className="composer-course-row">
                        <span className="composer-label">对应课程</span>
                        <CustomSelect
                          ariaLabel="选择评价对应的课程"
                          value={customCourseMode ? 'custom' : draftCourse ? 'course:' + draftCourse : ''}
                          options={[
                            { value: '', label: '不指定课程' },
                            ...uniqueCourseNames.map((name) => ({ value: 'course:' + name, label: name })),
                            { value: 'custom', label: '其他课程' },
                          ]}
                          onChange={(value) => {
                            setCustomCourseMode(value === 'custom');
                            setDraftCourse(value.startsWith('course:') ? value.slice(7) : '');
                          }}
                        />
                        {customCourseMode && (
                          <input
                            className="input"
                            value={draftCourse}
                            onChange={(e) => setDraftCourse(e.target.value)}
                            placeholder="输入其他课程名称"
                            maxLength={80}
                          />
                        )}
                      </div>

                      <div className="composer-tags" role="group" aria-label="评价标签">
                        {PRESET_TAGS.map((tg) => (
                          <button
                            key={tg}
                            type="button"
                            aria-pressed={draftTags.includes(tg)}
                            onClick={() => toggleTag(tg)}
                          >
                            {tg}
                          </button>
                        ))}
                      </div>

                      <div className="composer-score-row">
                        <span className="composer-label">教师评分</span>
                        <ScorePicker size="sm" allowClear value={draftScore} onChange={setDraftScore} />
                        {draftScore !== null && (
                          <span
                            className="tabular"
                            style={{
                              fontSize: 12.5,
                              fontWeight: 600,
                              color: scaleColor((draftScore - 1) / 9, dark),
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {draftScore} 分 · {scoreLabel(draftScore)}
                          </span>
                        )}
                      </div>

                      <div className="composer-rollcall-row">
                        <span className="composer-label">点名情况</span>
                        <div className="composer-rollcall-btns" role="group" aria-label="点名情况（可选）">
                          <button
                            type="button"
                            aria-pressed={draftRollCall === 1}
                            onClick={() => setDraftRollCall((v) => (v === 1 ? 0 : 1))}
                          >
                            会点名
                          </button>
                          <button
                            type="button"
                            aria-pressed={draftRollCall === -1}
                            onClick={() => setDraftRollCall((v) => (v === -1 ? 0 : -1))}
                          >
                            不点名
                          </button>
                        </div>
                      </div>

                      <TurnstileBox onToken={setTurnstileToken} resetKey={commentTurnstileReset} />

                      {formError && <div style={{ color: 'var(--red)', fontSize: 13 }}>{formError}</div>}

                      <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          onClick={() => {
                            setComposerOpen(false);
                            setFormError(null);
                          }}
                        >
                          收起
                        </button>
                        <button
                          type="submit"
                          className="btn btn-accent btn-sm"
                          disabled={commentMutation.isPending || draftContent.trim().length < 2}
                        >
                          <Send size={13} /> {commentMutation.isPending ? '发布中…' : '匿名发布'}
                        </button>
                      </div>
                    </div>
                  </motion.div>
                )}
              </AnimatePresence>
            </form>

            {/* Decluttered Smart Filter Bar */}
            <div className="comment-filter-stack">
              <div className="comment-chips-scroll">
                {showLocalChip && (
                  <button
                    type="button"
                    className={`chip ${sourceFilter === 'local' ? 'active' : ''}`}
                    onClick={() => {
                      setSourceFilter((s) => (s === 'local' ? 'all' : 'local'));
                      setPage(1);
                    }}
                  >
                    <Sparkles size={12} /> 本站新评
                  </button>
                )}
                {KEYWORD_FILTERS.map((kw) => (
                  <button
                    key={kw}
                    type="button"
                    className={`chip ${keyword === kw ? 'active' : ''}`}
                    onClick={() => applyKeyword(keyword === kw ? '' : kw)}
                  >
                    {kw}
                  </button>
                ))}
                {teacher.topTags.slice(0, 4).map((t) => (
                  <button
                    key={t.tag}
                    type="button"
                    className={`chip ${tagFilter === t.tag ? 'active' : ''}`}
                    onClick={() => {
                      setTagFilter((cur) => (cur === t.tag ? '' : t.tag));
                      setPage(1);
                    }}
                  >
                    #{t.tag} ({t.count})
                  </button>
                ))}
              </div>

              <div className="comment-filters">
                <CommentKeywordSearch value={keyword} onCommit={applyKeyword} />

                {showCourseSelect && (
                  <CustomSelect
                    value={courseFilter}
                    placeholder="全部课程"
                    ariaLabel="按课程筛选评论"
                    options={[
                      { value: '', label: '全部课程' },
                      ...uniqueCourseNames.map((name) => ({ value: name, label: name })),
                    ]}
                    onChange={(v) => {
                      setCourseFilter(v);
                      setPage(1);
                    }}
                  />
                )}

                {filtered && (
                  <button type="button" className="filter-reset-link" onClick={clearAllCommentFilters}>
                    清除
                  </button>
                )}
              </div>
            </div>

            {/* Comment List */}
            {commentsData ? (
              <>
                {commentsIsError && (
                  <div className="inline-error" role="alert">
                    <span>评论刷新失败，当前显示的可能不是最新内容</span>
                    <button type="button" onClick={() => void refetchComments()} disabled={commentsFetching}>
                      {commentsFetching ? '重试中…' : '重试'}
                    </button>
                  </div>
                )}
                <div className={commentsRefreshing ? 'is-refreshing' : undefined} aria-busy={commentsRefreshing}>
                  {commentsData.comments.length === 0 ? (
                    <div style={{ textAlign: 'center', padding: '24px 12px', color: 'var(--ink-muted)', fontSize: 14 }}>
                      {filtered ? (
                        <>
                          当前筛选下暂无评论。{' '}
                          <button type="button" className="inline-accent-link" onClick={clearAllCommentFilters}>
                            查看全部
                          </button>
                        </>
                      ) : (
                        '暂无评价，欢迎写下第一条匿名评价。'
                      )}
                    </div>
                  ) : (
                    commentsData.comments.map((c) => (
                      <CommentCard
                        key={c.id}
                        comment={c}
                        keyword={keyword}
                        voteDisabled={commentsPlaceholder}
                        onVote={handleVote}
                        onReport={handleReport}
                      />
                    ))
                  )}
                </div>
              </>
            ) : commentsIsError ? (
              <ErrorState
                compact
                error={commentsError}
                onRetry={() => void refetchComments()}
                retrying={commentsFetching}
              />
            ) : (
              <CommentListSkeleton />
            )}

            {totalPages > 1 && (
              <nav className="pagination-bar" aria-label="评论分页">
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={page <= 1}
                  onClick={() => changePage(Math.max(1, page - 1))}
                >
                  上一页
                </button>

                <div className="pagination-nums" role="group" aria-label="页码">
                  {pageNumbers.map((item, idx) =>
                    item === '…' ? (
                      <span key={`e-${idx}`} className="pagination-ellipsis" aria-hidden="true">
                        …
                      </span>
                    ) : (
                      <button
                        key={item}
                        type="button"
                        className={`pagination-num tabular ${item === page ? 'active' : ''}`}
                        aria-current={item === page ? 'page' : undefined}
                        onClick={() => changePage(item)}
                      >
                        {item}
                      </button>
                    )
                  )}
                </div>

                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={page >= totalPages}
                  onClick={() => changePage(Math.min(totalPages, page + 1))}
                >
                  下一页
                </button>
              </nav>
            )}
          </section>
        </div>
      </div>

      {/* Edit / Enrich Teacher Profile Modal */}
      <AnimatePresence>
        {profileModalOpen && (
          <motion.div
            className="modal-backdrop"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            onClick={() => setProfileModalOpen(false)}
          >
            <motion.div
              className="modal-sheet"
              role="dialog"
              aria-modal="true"
              aria-label="补充教师档案"
              style={{ maxWidth: 540 }}
              initial={{ opacity: 0, y: 24, scale: 0.97 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 20, scale: 0.97 }}
              transition={{ type: 'spring', stiffness: 420, damping: 32 }}
              onClick={(e) => e.stopPropagation()}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14 }}>
                <h2 style={{ margin: 0, fontSize: 18, fontWeight: 700 }}>补充 {teacher.name} 教师档案</h2>
                <button type="button" className="icon-btn" aria-label="关闭" onClick={() => setProfileModalOpen(false)}>
                  <X size={16} />
                </button>
              </div>

              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  setProfError(null);
                  profileMutation.mutate();
                }}
              >
                <div className="form-grid-2">
                  <div className="field">
                    <label htmlFor="prof-title">职称</label>
                    <input
                      id="prof-title"
                      className="input"
                      value={profTitle}
                      onChange={(e) => setProfTitle(e.target.value)}
                      placeholder="教授 / 副教授 / 研究员"
                      maxLength={40}
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="prof-dept">系所 / 研究所</label>
                    <input
                      id="prof-dept"
                      className="input"
                      value={profDept}
                      onChange={(e) => setProfDept(e.target.value)}
                      placeholder="所属系所或实验室"
                      maxLength={60}
                    />
                  </div>
                </div>
                <div className="form-grid-2">
                  <div className="field">
                    <label htmlFor="prof-email">邮箱</label>
                    <input
                      id="prof-email"
                      className="input"
                      value={profEmail}
                      onChange={(e) => setProfEmail(e.target.value)}
                      placeholder="name@zju.edu.cn"
                      maxLength={80}
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="prof-office">办公地点 / 校区</label>
                    <input
                      id="prof-office"
                      className="input"
                      value={profOffice}
                      onChange={(e) => setProfOffice(e.target.value)}
                      placeholder="如：玉泉曹光彪主楼"
                      maxLength={80}
                    />
                  </div>
                </div>
                <div className="field">
                  <label htmlFor="prof-research">研究方向</label>
                  <input
                    id="prof-research"
                    className="input"
                    value={profResearch}
                    onChange={(e) => setProfResearch(e.target.value)}
                    placeholder="多个方向用顿号分隔"
                    maxLength={160}
                  />
                </div>
                <div className="field">
                  <label htmlFor="prof-bio">补充说明</label>
                  <textarea
                    id="prof-bio"
                    className="textarea"
                    style={{ minHeight: 76 }}
                    value={profBio}
                    onChange={(e) => setProfBio(e.target.value)}
                    placeholder="实验室氛围、科研指导风格等…"
                    maxLength={400}
                  />
                </div>

                <TurnstileBox onToken={setProfTurnstile} resetKey={profTurnstileReset} />
                {profError && <p style={{ color: 'var(--red)', fontSize: 13.5, margin: '0 0 12px' }}>{profError}</p>}

                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
                  <button type="button" className="btn btn-ghost" onClick={() => setProfileModalOpen(false)}>
                    取消
                  </button>
                  <button type="submit" className="btn btn-accent" disabled={profileMutation.isPending}>
                    {profileMutation.isPending ? '提交中…' : '提交审核'}
                  </button>
                </div>
              </form>
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>

      {/* Link Course / Report GPA Modal */}
      <AddEntityModal
        open={addCourseOpen}
        initialTab="course"
        presetTeacher={{ tid: teacher.tid, name: teacher.name }}
        presetCourses={uniqueCourseNames}
        onClose={() => setAddCourseOpen(false)}
      />
    </div>
  );
}
