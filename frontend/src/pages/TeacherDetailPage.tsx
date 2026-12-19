import { useEffect, useRef, useState } from 'react';
import { usePageMeta } from '../lib/pageMeta';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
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
import { api, ApiError } from '../lib/api';
import { gpaColor, gpaNum, scaleColor, scoreColor } from '../lib/colorScale';
import { useTheme } from '../lib/theme';
import type { CommentItem, CommentSort, TeacherDetail } from '../lib/types';
import TurnstileBox from '../components/TurnstileBox';
import AddEntityModal from '../components/AddEntityModal';
import CustomSelect from '../components/CustomSelect';
import ScorePicker, { scoreLabel } from '../components/ScorePicker';
import HighlightText from '../components/HighlightText';

const KEYWORD_FILTERS = ['给分', '点名', '作业', '考试', '捞', '水'];
const PRESET_TAGS = ['给分好', '讲课清晰', '不点名', '点名频繁', '作业少', '作业多', '会捞人', '收获大'];
const PAGE_SIZE = 20;

export default function TeacherDetailPage() {
  const { tid = '' } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { dark } = useTheme();
  const composerRef = useRef<HTMLTextAreaElement>(null);
  const [section, setSection] = useState<'courses' | 'rating' | 'profile'>('courses');
  const [showCourses, setShowCourses] = useState(false);

  // Comment query state
  const [sort, setSort] = useState<CommentSort>('time');
  const [page, setPage] = useState(1);
  const [sourceFilter, setSourceFilter] = useState<'all' | 'local'>('all');
  const [keyword, setKeyword] = useState('');
  const [courseFilter, setCourseFilter] = useState('');
  const [tagFilter, setTagFilter] = useState('');

  // Inline composer state (zero-friction posting right above comments!)
  const [composerOpen, setComposerOpen] = useState(false);
  const [draftContent, setDraftContent] = useState('');
  const [draftCourse, setDraftCourse] = useState('');
  const [customCourseMode, setCustomCourseMode] = useState(false);
  const [draftTags, setDraftTags] = useState<string[]>([]);
  const [draftScore, setDraftScore] = useState<number | null>(null);
  const [draftRollCall, setDraftRollCall] = useState<number>(0);
  const [turnstileToken, setTurnstileToken] = useState('');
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
  const [profError, setProfError] = useState<string | null>(null);

  const toastTimerRef = useRef<number | null>(null);

  function showToast(msg: string, tone: 'ok' | 'warn' = 'ok') {
    setToast({ text: msg, tone });
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => setToast(null), 2800);
  }

  function focusComposer() {
    composerRef.current?.focus({ preventScroll: true });
  }

  useEffect(() => {
    if (!composerOpen) return;
    const frame = requestAnimationFrame(() => {
      const form = composerRef.current?.form;
      if (!form) return;
      const target = Math.max(0, window.scrollY + form.getBoundingClientRect().top - 64);
      window.scrollTo({ top: target, behavior: 'instant' });
    });
    return () => cancelAnimationFrame(frame);
  }, [composerOpen]);

  const {
    data: teacher,
    isLoading,
    error,
  } = useQuery({
    queryKey: ['teacher', tid],
    queryFn: () => api.getTeacher(tid),
    enabled: Boolean(tid),
    staleTime: 60 * 1000,
  });

  useEffect(() => {
    if (teacher && teacher.tid && tid && teacher.tid !== tid) {
      navigate(`/teacher/${teacher.tid}`, { replace: true });
    }
  }, [teacher, tid, navigate]);

  usePageMeta(
    teacher ? `${teacher.name} 教师评价与课程绩点 · 浙江大学 · 查老师 Pro` : '教师评价 · 查老师 Pro',
    teacher ? `查看浙江大学${teacher.college}${teacher.name}老师的 ${teacher.commentCount} 条匿名评价、教学评分、点名情况和所授课程历史绩点。` : '',
    Boolean(error)
  );

  const { data: siteConfig } = useQuery({
    queryKey: ['config'],
    queryFn: api.getConfig,
    staleTime: 30 * 1000,
  });

  const campusBlocked = Boolean(siteConfig?.campusWriteRequired && !siteConfig?.campusVerified);

  const commentsKey = ['comments', tid, sort, page, sourceFilter, keyword, courseFilter, tagFilter] as const;

  const { data: commentsData, isFetching: commentsBusy } = useQuery({
    queryKey: commentsKey,
    queryFn: () =>
      api.getComments(tid, {
        sort,
        source: sourceFilter,
        course: courseFilter,
        q: keyword,
        tag: tagFilter,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    enabled: Boolean(tid),
    placeholderData: keepPreviousData,
    staleTime: 30 * 1000,
  });

  const rateMutation = useMutation({
    mutationFn: (payload: { score?: number; rollCall?: number }) => api.rateTeacher(tid, payload),
    onSuccess: (updated: TeacherDetail) => {
      qc.setQueryData(['teacher', tid], updated);
      void qc.invalidateQueries({ queryKey: ['discover'] });
      showToast('已更新你的匿名评分', 'ok');
    },
    onError: (err) => {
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
      showToast(res.message || '档案补充已提交审核，通过后更新', 'ok');
    },
    onError: (err) => {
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
      setSort('time');
      setPage(1);
      showToast('匿名评价已发布');
    },
    onError: (err) => {
      setFormError(err instanceof ApiError ? err.message : '发布失败，请稍后重试');
    },
  });

  const voteMutation = useMutation({
    mutationFn: ({ id, vote }: { id: number; vote: -1 | 0 | 1 }) => api.voteComment(id, vote),
    onMutate: async ({ id, vote }) => {
      await qc.cancelQueries({ queryKey: commentsKey });
      const prev = qc.getQueryData<typeof commentsData>(commentsKey);
      if (prev) {
        qc.setQueryData(commentsKey, {
          ...prev,
          comments: prev.comments.map((c: CommentItem) => {
            if (c.id !== id) return c;
            const delta = vote - c.viewerVote;
            return { ...c, viewerVote: vote, netVotes: c.netVotes + delta };
          }),
        });
      }
      return { prev };
    },
    onError: (_err, _vars, ctx) => {
      if (ctx?.prev) qc.setQueryData(commentsKey, ctx.prev);
      if (_err instanceof ApiError && _err.code === 'zju_campus_ip_required') {
        void qc.invalidateQueries({ queryKey: ['config'] });
        showToast(_err.message, 'warn');
      } else {
        showToast(_err instanceof ApiError ? _err.message : '操作失败，请稍后重试', 'warn');
      }
    },
    onSuccess: (res) => {
      qc.setQueryData(commentsKey, (cur: typeof commentsData) => {
        if (!cur) return cur;
        return {
          ...cur,
          comments: cur.comments.map((c: CommentItem) =>
            c.id === res.id
              ? { ...c, likes: res.likes, dislikes: res.dislikes, netVotes: res.netVotes, viewerVote: res.viewerVote }
              : c
          ),
        };
      });
    },
  });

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

  if (isLoading) {
    return (
      <div className="container">
        <div className="detail-grid">
          <div className="panel">
            <div className="skeleton" style={{ width: 120, height: 30 }} />
            <div className="skeleton" style={{ width: 170, height: 15, marginTop: 10 }} />
            <div className="skeleton" style={{ width: '100%', height: 64, marginTop: 20 }} />
          </div>
          <div className="panel">
            <div className="skeleton" style={{ width: 140, height: 20, marginBottom: 14 }} />
            <div className="skeleton" style={{ width: '100%', height: 120 }} />
          </div>
        </div>
      </div>
    );
  }

  if (error || !teacher) {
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

  const gpaVals = teacher.courses.map((c) => gpaNum(c.gpa)).filter((n) => n >= 0);
  const minG = gpaVals.length ? Math.min(...gpaVals) : 0;
  const maxG = gpaVals.length ? Math.max(...gpaVals) : 0;
  const rangeG = maxG - minG;

  const totalComments = commentsData?.total ?? teacher.commentCount;
  const filtered = sourceFilter !== 'all' || keyword || courseFilter || tagFilter;
  const totalPages = Math.max(1, Math.ceil(totalComments / PAGE_SIZE));

  function toggleTag(tag: string) {
    setDraftTags((prev) =>
      prev.includes(tag) ? prev.filter((x) => x !== tag) : prev.length < 5 ? [...prev, tag] : prev
    );
  }

  return (
    <div className="container">
      <div className="teacher-actions">
        <button
          type="button"
          className="teacher-text-action"
          onClick={() => (window.history.length > 1 ? navigate(-1) : navigate('/'))}
        >
          <ArrowLeft size={15} /> 返回
        </button>

        <div className="teacher-action-links">
          <button type="button" className="btn btn-primary btn-sm" onClick={focusComposer}>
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
          <div className="panel sidebar-unified" data-section={section}>
            {/* Section 1: Identity, Hero Score, Aligned Stats & Profile */}
            <section className="sidebar-section teacher-overview">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                    <h1>
                      {teacher.name}
                    </h1>
                    {teacher.title && <span className="badge badge-neutral">{teacher.title}</span>}
                    {teacher.source === 'local' && (
                      <span className="badge badge-warm">
                        <Sparkles size={10} /> 新收录
                      </span>
                    )}
                  </div>
                  <p style={{ margin: '3px 0 0', fontSize: 13.5, color: 'var(--ink-muted)' }}>
                    {teacher.college || '浙江大学'}
                  </p>
                </div>
                <div style={{ textAlign: 'right', flexShrink: 0 }}>
                  <div
                    className="score-hero-num"
                    style={{ color: heroColor || 'var(--ink-muted)' }}
                  >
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

              <div className="teacher-sections" role="group" aria-label="教师详情">
                {([
                  ['courses', `课程绩点 ${teacher.courses.length}`],
                  ['rating', '打分与点名'],
                  ['profile', '教师档案'],
                ] as const).map(([value, label]) => (
                  <button key={value} type="button" aria-pressed={section === value} onClick={() => setSection(value)}>
                    {label}
                  </button>
                ))}
              </div>

              <div className="profile-meta-list">
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 2 }}>
                  <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--ink-muted)' }}>教师档案</span>
                  <button
                    type="button"
                    onClick={() => openProfileEditor(teacher)}
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 4,
                      border: 'none',
                      background: 'none',
                      color: 'var(--accent)',
                      fontSize: 12,
                      fontWeight: 600,
                      cursor: 'pointer',
                      padding: 0,
                    }}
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
                      {campusBlocked ? '需首次校园网认证' : '轻点 1–10 分'}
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
                  className={`rollcall-seg-btn ${teacher.viewerRating?.rollCall === 1 ? 'active-yes' : ''}`}
                  disabled={rateMutation.isPending}
                  onClick={() => rateMutation.mutate({ rollCall: 1 })}
                >
                  <span className="rollcall-dot yes" aria-hidden="true" />
                  <span>会点名</span>
                  {teacher.breakdown.localRollCallYes > 0 && (
                    <span className="rollcall-count tabular">{teacher.breakdown.localRollCallYes}</span>
                  )}
                </button>
                <button
                  type="button"
                  className={`rollcall-seg-btn ${teacher.viewerRating?.rollCall === -1 ? 'active-no' : ''}`}
                  disabled={rateMutation.isPending}
                  onClick={() => rateMutation.mutate({ rollCall: -1 })}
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
              <div className="section-header">
                <h2 className="section-title" style={{ fontSize: 13.5 }}>
                  所授课程与绩点
                  <span className="tabular" style={{ fontSize: 12, fontWeight: 500, color: 'var(--ink-muted)' }}>
                    {teacher.courses.length}
                  </span>
                </h2>
                {teacher.courses.length > 2 && (
                  <button
                    type="button"
                    className="course-expansion"
                    aria-expanded={showCourses}
                    onClick={() => setShowCourses(!showCourses)}
                  >
                    {showCourses ? '收起' : `查看全部 ${teacher.courses.length} 门`}
                    <ChevronDown size={12} />
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setAddCourseOpen(true)}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 3,
                    border: 'none',
                    background: 'none',
                    color: 'var(--accent)',
                    fontSize: 12,
                    fontWeight: 600,
                    cursor: 'pointer',
                    padding: 0,
                  }}
                >
                  <BookPlus size={12.5} /> 报绩点
                </button>
              </div>

              {teacher.courses.length === 0 ? (
                <p style={{ margin: 0, fontSize: 12.5, color: 'var(--ink-muted)', lineHeight: 1.5 }}>
                  暂无课程绩点，可点击「报绩点」补充。
                </p>
              ) : (
                <div className="sidebar-course-list" data-expanded={showCourses}>
                  {teacher.courses.map((c) => {
                    const gVal = gpaNum(c.gpa);
                    const col =
                      rangeG > 0 && gVal >= 0
                        ? scaleColor((gVal - minG) / rangeG, dark)
                        : gpaColor(c.gpa, dark);
                    const parts = (c.gpa || '').trim().split(/\s+/);
                    const gMain = parts[0] || 'N/A';
                    const gStd = parts.slice(1).join(' ');
                    return (
                      <Link
                        key={c.name}
                        to={`/course/${encodeURIComponent(c.name)}`}
                        className="sidebar-course-row"
                      >
                        <div className="sidebar-course-left">
                          <span className="sidebar-course-name">{c.name}</span>
                          {c.count && <span className="sidebar-course-count tabular">{c.count} 人</span>}
                        </div>
                        <div className="sidebar-course-right">
                          <span className="sidebar-course-gpa tabular" style={{ color: col }}>
                            {gMain}
                          </span>
                          {gStd && <span className="sidebar-course-std tabular">{gStd}</span>}
                        </div>
                      </Link>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        </aside>

        {/* RIGHT MAIN COLUMN — Reviews flush with top of sidebar */}
        <div className="detail-main">

          {/* Comments Section with Inline Zero-Friction Composer */}
          <section className="panel" style={{ opacity: commentsBusy ? 0.85 : 1, transition: 'opacity 0.15s' }}>
            <div className="section-header">
              <h2 className="section-title">
                同学评价
                <span className="badge badge-neutral tabular">
                  {filtered ? '匹配 ' : totalComments !== teacher.commentCount ? '可见 ' : ''}{totalComments}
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
                    onClick={() => {
                      setSort(item.id);
                      setPage(1);
                    }}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
            </div>

            {/* Inline Expanding Comment Composer (Linear / Claude feel) */}
            <form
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
                    transition={{ duration: 0.18 }}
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
                            ...teacher.courses.map((course) => ({ value: 'course:' + course.name, label: course.name })),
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
                        <ScorePicker
                          size="sm"
                          allowClear
                          value={draftScore}
                          onChange={setDraftScore}
                        />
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

                      <TurnstileBox onToken={setTurnstileToken} />

                      {formError && (
                        <div style={{ color: 'var(--red)', fontSize: 13 }}>{formError}</div>
                      )}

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

            {/* Smart Filter Bar */}
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 12 }}>
              <div className="comment-chips-scroll">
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
                {KEYWORD_FILTERS.map((kw) => (
                  <button
                    key={kw}
                    type="button"
                    className={`chip ${keyword === kw ? 'active' : ''}`}
                    onClick={() => {
                      setKeyword((cur) => (cur === kw ? '' : kw));
                      setPage(1);
                    }}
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
                <div className="comment-search">
                  <Search size={13.5} style={{ color: 'var(--ink-muted)' }} />
                  <input
                    value={keyword}
                    onChange={(e) => {
                      setKeyword(e.target.value);
                      setPage(1);
                    }}
                    placeholder="搜索评价…"
                    aria-label="搜索评价"
                  />
                  {keyword && (
                    <button
                      type="button"
                      onClick={() => {
                        setKeyword('');
                        setPage(1);
                      }}
                      aria-label="清除评价搜索"
                      style={{ border: 'none', background: 'none', cursor: 'pointer', color: 'var(--ink-muted)', padding: 0 }}
                    >
                      <X size={13} />
                    </button>
                  )}
                </div>

                {teacher.courses.length > 0 && (
                  <CustomSelect
                    value={courseFilter}
                    placeholder="全部课程"
                    ariaLabel="按课程筛选评论"
                    options={[
                      { value: '', label: '全部课程' },
                      ...teacher.courses.map((c) => ({ value: c.name, label: c.name })),
                    ]}
                    onChange={(v) => {
                      setCourseFilter(v);
                      setPage(1);
                    }}
                  />
                )}
              </div>
            </div>

            {/* Comment List */}
            {!commentsData ? (
              <div>
                {[0, 1, 2].map((i) => (
                  <div className="comment-card" key={i}>
                    <div className="skeleton" style={{ width: '92%', height: 15, marginBottom: 8 }} />
                    <div className="skeleton" style={{ width: '65%', height: 15 }} />
                  </div>
                ))}
              </div>
            ) : commentsData.comments.length === 0 ? (
              <div style={{ textAlign: 'center', padding: '24px 12px', color: 'var(--ink-muted)', fontSize: 14 }}>
                当前筛选下暂无评论。
              </div>
            ) : (
              <div>
                {commentsData.comments.map((c) => (
                  <article className="comment-card" style={{ padding: '14px 0' }} key={c.id}>
                    {(c.source === 'local' || c.courseName || c.tags.length > 0) && (
                      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 6 }}>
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
                            onClick={() => voteMutation.mutate({ id: c.id, vote: c.viewerVote === 1 ? 0 : 1 })}
                            aria-label="赞同"
                            title="赞同"
                          >
                            <ThumbsUp size={12.5} />
                          </button>
                          <span
                            className={`vote-count ${
                              c.netVotes > 0 ? 'is-pos' : c.netVotes < 0 ? 'is-neg' : ''
                            }`}
                          >
                            {c.netVotes}
                          </span>
                          <button
                            type="button"
                            className={`vote-btn ${c.viewerVote === -1 ? 'active-down' : ''}`}
                            onClick={() => voteMutation.mutate({ id: c.id, vote: c.viewerVote === -1 ? 0 : -1 })}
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

                      <button
                        type="button"
                        className="comment-report-btn"
                        onClick={async () => {
                          try {
                            await api.reportComment(c.id);
                            showToast('已提交反馈', 'ok');
                          } catch (err) {
                            if (err instanceof ApiError && err.code === 'zju_campus_ip_required') {
                              void qc.invalidateQueries({ queryKey: ['config'] });
                            }
                            showToast(err instanceof ApiError ? err.message : '操作失败，请稍后重试', 'warn');
                          }
                        }}
                      >
                        <Flag size={11.5} /> 举报
                      </button>
                    </div>
                  </article>
                ))}
              </div>
            )}

            {totalPages > 1 && (
              <nav
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  paddingTop: 14,
                  marginTop: 4,
                  borderTop: '1px solid var(--border)',
                }}
                aria-label="评论分页"
              >
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  上一页
                </button>
                <span className="tabular" style={{ fontSize: 12.5, color: 'var(--ink-secondary)' }}>
                  第 {page} / {totalPages} 页
                </span>
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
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
              role="dialog" aria-modal="true" aria-label="补充教师档案"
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

                <TurnstileBox onToken={setProfTurnstile} />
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
        presetCourses={teacher.courses.map((course) => course.name)}
        onClose={() => setAddCourseOpen(false)}
      />
    </div>
  );
}
