import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AnimatePresence, motion } from 'motion/react';
import {
  Activity,
  Bell,
  BookOpen,
  Check,
  CheckCircle2,
  Database,
  Eye,
  EyeOff,
  Flame,
  Inbox,
  Lock,
  LogOut,
  MessageSquare,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Trash2,
  Users,
  X,
  XCircle,
} from 'lucide-react';
import {
  adminApi,
  type AdminAnnouncementRow,
  type AdminSubmission,
  type AdminTeacherRow,
} from '../lib/adminApi';
import { ApiError } from '../lib/api';
import { usePageMeta } from '../lib/pageMeta';

type AdminTab = 'overview' | 'submissions' | 'teachers' | 'comments' | 'courses' | 'announcements';

function fmtTime(iso: string): string {
  try {
    const d = new Date(iso);
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    return `${m}-${day} ${hh}:${mm}`;
  } catch {
    return iso;
  }
}

function fmtUptime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (h > 0) return `${h} 小时 ${m} 分`;
  return `${m} 分钟`;
}

function kindLabel(kind: AdminSubmission['kind']): string {
  switch (kind) {
    case 'teacher':
      return '新老师收录';
    case 'course':
      return '课程 / 绩点';
    case 'gpa':
      return '绩点上报';
    case 'profile':
      return '档案补充';
  }
}

const PAYLOAD_LABELS: Record<string, string> = {
  name: '名称',
  college: '学院',
  title: '职称',
  department: '系所',
  email: '邮箱',
  office: '办公地点',
  researchAreas: '研究方向',
  bio: '补充说明',
  courses: '关联课程',
  courseName: '课程名',
  code: '课程代码',
  teacherName: '任课老师',
  teacherTid: '教师 TID',
  gpa: '上报绩点',
};

export default function AdminPage() {
  const qc = useQueryClient();
  const [authed, setAuthed] = useState<boolean | null>(null);
  const [password, setPassword] = useState('');
  const [loginErr, setLoginErr] = useState<string | null>(null);
  const [loggingIn, setLoggingIn] = useState(false);

  const [tab, setTab] = useState<AdminTab>('overview');
  const [toast, setToast] = useState<{ text: string; tone: 'ok' | 'warn' } | null>(null);

  // Filters
  const [subStatus, setSubStatus] = useState<'pending' | 'approved' | 'rejected' | 'all'>('pending');
  const [teacherQ, setTeacherQ] = useState('');
  const [debouncedTeacherQ, setDebouncedTeacherQ] = useState('');
  const [teacherSource, setTeacherSource] = useState<'all' | 'local' | 'upstream'>('all');
  const [commentFilter, setCommentFilter] = useState<'reported' | 'local' | 'hidden' | 'all'>('reported');
  const [commentQ, setCommentQ] = useState('');
  const [debouncedCommentQ, setDebouncedCommentQ] = useState('');
  const [courseQ, setCourseQ] = useState('');
  const [debouncedCourseQ, setDebouncedCourseQ] = useState('');

  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedTeacherQ(teacherQ.trim()), 240);
    return () => window.clearTimeout(t);
  }, [teacherQ]);
  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedCommentQ(commentQ.trim()), 240);
    return () => window.clearTimeout(t);
  }, [commentQ]);
  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedCourseQ(courseQ.trim()), 240);
    return () => window.clearTimeout(t);
  }, [courseQ]);

  // Teacher Create / Edit Modal
  const [editingTeacher, setEditingTeacher] = useState<AdminTeacherRow | 'new' | null>(null);
  const [tForm, setTForm] = useState({
    name: '',
    college: '',
    title: '',
    department: '',
    email: '',
    office: '',
    researchAreas: '',
    bio: '',
    coursesText: '',
  });

  // Course Quick Add
  const [newCourse, setNewCourse] = useState({ name: '', code: '', college: '', teacherName: '', gpa: '' });

  // Announcement Quick Add
  const [newNotice, setNewNotice] = useState<{
    level: 'update' | 'notice' | 'info';
    title: string;
    body: string;
    linkUrl: string;
    pinned: boolean;
  }>({ level: 'update', title: '', body: '', linkUrl: '', pinned: true });

  function showToast(text: string, tone: 'ok' | 'warn' = 'ok') {
    setToast({ text, tone });
    window.setTimeout(() => setToast((cur) => (cur?.text === text ? null : cur)), 2600);
  }

  usePageMeta('运营管理台 · 查老师 Pro', '', true);
  useEffect(() => {
    adminApi
      .me()
      .then(() => setAuthed(true))
      .catch(() => setAuthed(false));
  }, []);

  async function handleLogin(e: React.FormEvent) {
    e.preventDefault();
    setLoginErr(null);
    setLoggingIn(true);
    try {
      await adminApi.login(password);
      setAuthed(true);
      setPassword('');
    } catch (err) {
      setLoginErr(err instanceof ApiError ? err.message : '验证失败');
    } finally {
      setLoggingIn(false);
    }
  }

  async function handleLogout() {
    await adminApi.logout();
    setAuthed(false);
    qc.removeQueries({ queryKey: ['ops'] });
  }

  // Queries (enabled only when authenticated)
  const overviewQuery = useQuery({
    queryKey: ['ops', 'overview'],
    queryFn: adminApi.overview,
    enabled: authed === true,
    refetchInterval: 30_000,
  });

  const subsQuery = useQuery({
    queryKey: ['ops', 'submissions', subStatus],
    queryFn: () => adminApi.listSubmissions(subStatus, 60, 0),
    enabled: authed === true && tab === 'submissions',
  });

  useEffect(() => {
    if (editingTeacher === null) return;
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === 'Escape' && !e.defaultPrevented && !e.isComposing) setEditingTeacher(null);
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [editingTeacher]);

  const teachersQuery = useQuery({
    queryKey: ['ops', 'teachers', debouncedTeacherQ, teacherSource],
    queryFn: () => adminApi.listTeachers(debouncedTeacherQ, teacherSource, 40, 0),
    enabled: authed === true && tab === 'teachers',
  });

  const commentsQuery = useQuery({
    queryKey: ['ops', 'comments', commentFilter, debouncedCommentQ],
    queryFn: () => adminApi.listComments(commentFilter, debouncedCommentQ, 40, 0),
    enabled: authed === true && tab === 'comments',
  });

  const coursesQuery = useQuery({
    queryKey: ['ops', 'courses', debouncedCourseQ],
    queryFn: () => adminApi.listCourses(debouncedCourseQ, 50, 0),
    enabled: authed === true && tab === 'courses',
  });

  const noticesQuery = useQuery({
    queryKey: ['ops', 'announcements'],
    queryFn: adminApi.listAnnouncements,
    enabled: authed === true && tab === 'announcements',
  });

  // Mutations
  const approveSub = useMutation({
    mutationFn: ({ id, note }: { id: number; note?: string }) => adminApi.approveSubmission(id, note),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('已审核通过并入库');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '操作失败', 'warn'),
  });

  const rejectSub = useMutation({
    mutationFn: ({ id, note }: { id: number; note?: string }) => adminApi.rejectSubmission(id, note),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('已驳回该提交');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '操作失败', 'warn'),
  });

  const saveTeacherMut = useMutation({
    mutationFn: async () => {
      if (editingTeacher === 'new') {
        const courses = tForm.coursesText
          .split(/[,，、\n]/)
          .map((s) => s.trim())
          .filter(Boolean);
        await adminApi.createTeacher({
          name: tForm.name,
          college: tForm.college,
          title: tForm.title,
          department: tForm.department,
          email: tForm.email,
          office: tForm.office,
          researchAreas: tForm.researchAreas,
          bio: tForm.bio,
          courses,
        });
      } else if (editingTeacher) {
        await adminApi.updateTeacher(editingTeacher.tid, {
          name: tForm.name,
          college: tForm.college,
          title: tForm.title,
          department: tForm.department,
          email: tForm.email,
          office: tForm.office,
          researchAreas: tForm.researchAreas,
          bio: tForm.bio,
        });
      }
    },
    onSuccess: () => {
      setEditingTeacher(null);
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast(editingTeacher === 'new' ? '已直接收录新老师' : '教师信息已保存');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '保存失败', 'warn'),
  });

  const deleteTeacherMut = useMutation({
    mutationFn: (tid: string) => adminApi.deleteTeacher(tid),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('已删除该老师记录');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '删除失败', 'warn'),
  });

  const commentStatusMut = useMutation({
    mutationFn: ({ id, status, clearReports }: { id: number; status: 'visible' | 'hidden'; clearReports?: boolean }) =>
      adminApi.setCommentStatus(id, status, Boolean(clearReports)),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('评论状态已更新');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '更新失败', 'warn'),
  });

  const deleteCommentMut = useMutation({
    mutationFn: (id: number) => adminApi.deleteComment(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('已永久删除评论');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '删除失败', 'warn'),
  });

  const createCourseMut = useMutation({
    mutationFn: () => {
      const gpaVal = newCourse.gpa.trim() ? Number.parseFloat(newCourse.gpa.trim()) : undefined;
      return adminApi.createCourse({
        name: newCourse.name.trim(),
        code: newCourse.code.trim() || undefined,
        college: newCourse.college.trim() || undefined,
        teacherName: newCourse.teacherName.trim() || undefined,
        gpa: Number.isFinite(gpaVal) ? gpaVal : undefined,
      });
    },
    onSuccess: () => {
      setNewCourse({ name: '', code: '', college: '', teacherName: '', gpa: '' });
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('已新增课程 / 绩点');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '添加失败', 'warn'),
  });

  const deleteCourseMut = useMutation({
    mutationFn: (id: number) => adminApi.deleteCourse(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      showToast('已删除课程');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '删除失败', 'warn'),
  });

  const createNoticeMut = useMutation({
    mutationFn: () =>
      adminApi.createAnnouncement({
        level: newNotice.level,
        title: newNotice.title,
        body: newNotice.body,
        linkUrl: newNotice.linkUrl,
        pinned: newNotice.pinned,
        active: true,
      }),
    onSuccess: () => {
      setNewNotice({ level: 'update', title: '', body: '', linkUrl: '', pinned: true });
      void qc.invalidateQueries({ queryKey: ['ops'] });
      void qc.invalidateQueries({ queryKey: ['announcements'] });
      showToast('全站通知已发布');
    },
    onError: (err) => showToast(err instanceof ApiError ? err.message : '发布失败', 'warn'),
  });

  const toggleNoticeMut = useMutation({
    mutationFn: (n: AdminAnnouncementRow) =>
      adminApi.updateAnnouncement(n.id, {
        level: n.level,
        title: n.title,
        body: n.body,
        linkUrl: n.linkUrl,
        pinned: n.pinned,
        active: !n.active,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      void qc.invalidateQueries({ queryKey: ['announcements'] });
      showToast('通知状态已更新');
    },
  });

  const deleteNoticeMut = useMutation({
    mutationFn: (id: number) => adminApi.deleteAnnouncement(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['ops'] });
      void qc.invalidateQueries({ queryKey: ['announcements'] });
      showToast('通知已删除');
    },
  });

  function openNewTeacher() {
    setTForm({
      name: '',
      college: '',
      title: '',
      department: '',
      email: '',
      office: '',
      researchAreas: '',
      bio: '',
      coursesText: '',
    });
    setEditingTeacher('new');
  }

  function openEditTeacher(row: AdminTeacherRow) {
    setTForm({
      name: row.name,
      college: row.college,
      title: row.title,
      department: row.department,
      email: row.email,
      office: row.office,
      researchAreas: row.researchAreas,
      bio: row.bio,
      coursesText: '',
    });
    setEditingTeacher(row);
  }

  // Loading auth state
  if (authed === null) {
    return (
      <div className="container container-narrow" style={{ paddingTop: 64 }}>
        <div className="panel" style={{ maxWidth: 400, margin: '0 auto', textAlign: 'center', padding: 32 }}>
          <div className="skeleton" style={{ width: 120, height: 18, margin: '0 auto 12px' }} />
          <div className="skeleton" style={{ width: '100%', height: 42 }} />
        </div>
      </div>
    );
  }

  // Login Gate
  if (!authed) {
    return (
      <div className="container" style={{ display: 'flex', justifyContent: 'center', paddingTop: 'min(14vh, 110px)' }}>
        <motion.form
          onSubmit={handleLogin}
          className="panel ops-login-card"
          initial={{ opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.28, ease: [0.22, 1, 0.36, 1] }}
        >
          <div className="ops-login-icon">
            <Lock size={18} />
          </div>
          <h1 style={{ margin: '10px 0 4px', fontSize: 19, fontWeight: 600, letterSpacing: '-0.02em' }}>
            查老师 Pro · 运营管理台
          </h1>
          <p style={{ margin: '0 0 18px', fontSize: 13, color: 'var(--ink-muted)' }}>
            输入管理员口令以进入数据看板与审核后台
          </p>

          <div className="field" style={{ textAlign: 'left' }}>
            <input
              type="password"
              className="input"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="管理员口令…"
              aria-label="管理员口令"
              autoComplete="current-password"
              autoFocus
              required
            />
          </div>

          {loginErr && (
            <div style={{ color: 'var(--red)', fontSize: 13, marginBottom: 12, textAlign: 'left' }}>{loginErr}</div>
          )}

          <button type="submit" className="btn btn-primary" style={{ width: '100%' }} disabled={loggingIn}>
            {loggingIn ? '验证中…' : '进入看板'}
          </button>
        </motion.form>
      </div>
    );
  }

  const ov = overviewQuery.data?.overview;
  const sys = overviewQuery.data?.system;
  const maxTrend = Math.max(1, ...(ov?.dailyTrend ?? []).map((d) => d.queries));

  const tabs: { id: AdminTab; label: string; icon: typeof Activity; badge?: number }[] = [
    { id: 'overview', label: '概览看板', icon: Activity },
    { id: 'submissions', label: '审核队列', icon: Inbox, badge: ov?.totals.pendingSubmissions || 0 },
    { id: 'teachers', label: '教师管理', icon: Users },
    { id: 'comments', label: '评论审核', icon: MessageSquare, badge: ov?.totals.reportedComments || 0 },
    { id: 'courses', label: '课程绩点', icon: BookOpen },
    { id: 'announcements', label: '全站通知', icon: Bell },
  ];

  return (
    <div className="container ops-wrap">
      {/* Apple Dynamic Island Toast */}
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
              <span className={`island-dot island-dot-${toast.tone}`} />
              <span className="island-text">{toast.text}</span>
            </motion.div>
          )}
        </AnimatePresence>
      </div>

      {/* Ops Header */}
      <header className="ops-head">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <ShieldCheck size={18} style={{ color: 'var(--accent)' }} />
            <h1 style={{ margin: 0, fontSize: 20, fontWeight: 600, letterSpacing: '-0.02em' }}>
              运营管理台
            </h1>
            <span className="badge badge-neutral">隐藏入口</span>
          </div>
          {sys && (
            <p className="ops-status">
              <span>运行 {fmtUptime(sys.uptimeSec)}</span>
              <span>{sys.zjuWriteOnly ? '首次校园网认证' : '开放写入'}</span>
              <span>{sys.redisEnabled ? 'L1 + Redis L2' : 'L1 内存缓存'}</span>
            </p>
          )}
        </div>

        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={async () => {
              await adminApi.flushCache();
              void qc.invalidateQueries({ queryKey: ['ops'] });
              showToast('已清空服务 L1 缓存');
            }}
          >
            <RefreshCw size={13} /> 清缓存
          </button>
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => void handleLogout()}>
            <LogOut size={13} /> 退出
          </button>
        </div>
      </header>

      <div className="discover-tabs-scroll ops-tabs" style={{ marginBottom: 18 }}>
        <div className="discover-tabs-pill">
          {tabs.map(({ id, label, icon: Icon, badge }) => {
            const active = tab === id;
            return (
              <button
                key={id}
                type="button"
                className={`nav-pill nav-pill-spring ${active ? 'active' : ''}`}
                aria-pressed={active}
                onClick={() => setTab(id)}
              >
                {active && (
                  <motion.span
                    layoutId="ops-tab-indicator"
                    className="nav-pill-bg"
                    transition={{ type: 'spring', stiffness: 420, damping: 34 }}
                  />
                )}
                <span className="nav-pill-inner">
                  <Icon size={13.5} />
                  <span>{label}</span>
                  {badge !== undefined && badge > 0 && <span className="ops-tab-badge tabular">{badge}</span>}
                </span>
              </button>
            );
          })}
        </div>
      </div>

      {/* TAB 1: OVERVIEW */}
      {tab === 'overview' && (
        <div className="ops-stack">
          {/* Today KPIs */}
          <div className="ops-kpi-grid">
            <div className="panel ops-kpi-card">
              <span className="ops-kpi-label">今日总查询</span>
              <span className="ops-kpi-val tabular">{ov ? ov.today.queries.toLocaleString() : '—'}</span>
              <span className="ops-kpi-sub tabular">
                <span>搜索 {ov?.today.searches ?? 0}</span>
                <span>老师 {ov?.today.teacherViews ?? 0}</span>
                <span>课程 {ov?.today.courseViews ?? 0}</span>
              </span>
            </div>
            <div className="panel ops-kpi-card">
              <span className="ops-kpi-label">今日访客 UV</span>
              <span className="ops-kpi-val tabular">{ov ? ov.today.uv.toLocaleString() : '—'}</span>
              <span className="ops-kpi-sub tabular">
                <span>新评 {ov?.today.newComments ?? 0}</span>
                <span>新打分 {ov?.today.newRatings ?? 0}</span>
              </span>
            </div>
            <button type="button" className="panel ops-kpi-card ops-kpi-clickable" onClick={() => setTab('submissions')}>
              <span className="ops-kpi-label">待审核工单</span>
              <span
                className="ops-kpi-val tabular"
                style={{ color: (ov?.totals.pendingSubmissions ?? 0) > 0 ? 'var(--accent)' : undefined }}
              >
                {ov ? ov.totals.pendingSubmissions : '—'}
              </span>
              <span className="ops-kpi-sub"><span>今日新增 {ov?.today.newSubmissions ?? 0}</span><span>去处理 →</span></span>
            </button>
            <button type="button" className="panel ops-kpi-card ops-kpi-clickable" onClick={() => setTab('comments')}>
              <span className="ops-kpi-label">被举报评论</span>
              <span
                className="ops-kpi-val tabular"
                style={{ color: (ov?.totals.reportedComments ?? 0) > 0 ? 'var(--red)' : undefined }}
              >
                {ov ? ov.totals.reportedComments : '—'}
              </span>
              <span className="ops-kpi-sub"><span>已隐藏 {ov?.totals.hiddenComments ?? 0} 条</span><span>去核查 →</span></span>
            </button>
          </div>

          {/* 14-Day Trend Bar Chart */}
          <section className="panel">
            <div className="section-header" style={{ marginBottom: 14 }}>
              <h2 className="section-title">近 14 日查询趋势</h2>
              <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                峰值 {maxTrend.toLocaleString()} 次/日
              </span>
            </div>
            <div className="ops-chart">
              {(ov?.dailyTrend ?? []).map((d) => {
                const pct = Math.max(4, Math.round((d.queries / maxTrend) * 100));
                return (
                  <div
                    className="ops-chart-col"
                    key={d.date}
                    title={`${d.date}：总计 ${d.queries}（搜索 ${d.searches} / 老师 ${d.teacherViews} / 课程 ${d.courseViews} / UV ${d.uv}）`}
                  >
                    <span className="ops-chart-num tabular">{d.queries > 0 ? d.queries : ''}</span>
                    <div className="ops-chart-bar-wrap">
                      <div
                        className={`ops-chart-bar ${d.queries === 0 ? 'is-zero' : ''}`}
                        style={{ height: `${pct}%` }}
                      />
                    </div>
                    <span className="ops-chart-date tabular">{d.date.slice(3)}</span>
                  </div>
                );
              })}
            </div>
          </section>

          {/* 3-Col Hot Rankings */}
          <div className="ops-hot-grid">
            <section className="panel panel-tight">
              <div className="section-header" style={{ marginBottom: 8 }}>
                <h3 className="section-title" style={{ fontSize: 14 }}>
                  <Flame size={14} style={{ color: 'var(--warm)' }} /> 最热门老师（7日）
                </h3>
              </div>
              {(ov?.hotTeachers7d ?? []).length === 0 ? (
                <p className="ops-empty">暂无访问记录</p>
              ) : (
                <div className="ops-rank-list">
                  {ov!.hotTeachers7d.map((item, i) => (
                    <Link key={item.key} to={`/teacher/${item.key}`} className="ops-rank-row">
                      <span className="ops-rank-idx tabular">{i + 1}</span>
                      <span className="ops-rank-name">{item.label}</span>
                      <span className="ops-rank-count tabular">{item.count}</span>
                    </Link>
                  ))}
                </div>
              )}
            </section>

            <section className="panel panel-tight">
              <div className="section-header" style={{ marginBottom: 8 }}>
                <h3 className="section-title" style={{ fontSize: 14 }}>
                  <Search size={14} style={{ color: 'var(--accent)' }} /> 热搜关键词（7日）
                </h3>
              </div>
              {(ov?.hotSearches7d ?? []).length === 0 ? (
                <p className="ops-empty">暂无搜索记录</p>
              ) : (
                <div className="ops-rank-list">
                  {ov!.hotSearches7d.map((item, i) => (
                    <Link key={item.key} to={`/?q=${encodeURIComponent(item.label)}`} className="ops-rank-row">
                      <span className="ops-rank-idx tabular">{i + 1}</span>
                      <span className="ops-rank-name">{item.label}</span>
                      <span className="ops-rank-count tabular">{item.count}</span>
                    </Link>
                  ))}
                </div>
              )}
            </section>

            <section className="panel panel-tight">
              <div className="section-header" style={{ marginBottom: 8 }}>
                <h3 className="section-title" style={{ fontSize: 14 }}>
                  <BookOpen size={14} style={{ color: 'var(--green)' }} /> 最热门课程（7日）
                </h3>
              </div>
              {(ov?.hotCourses7d ?? []).length === 0 ? (
                <p className="ops-empty">暂无课程查询</p>
              ) : (
                <div className="ops-rank-list">
                  {ov!.hotCourses7d.map((item, i) => (
                    <Link key={item.key} to={`/course/${encodeURIComponent(item.key)}`} className="ops-rank-row">
                      <span className="ops-rank-idx tabular">{i + 1}</span>
                      <span className="ops-rank-name">{item.label}</span>
                      <span className="ops-rank-count tabular">{item.count}</span>
                    </Link>
                  ))}
                </div>
              )}
            </section>
          </div>

          {/* Database Inventory & Crawler Status */}
          <section className="panel panel-tight">
            <div className="section-header" style={{ marginBottom: 10 }}>
              <h3 className="section-title" style={{ fontSize: 14 }}>
                <Database size={14} style={{ color: 'var(--accent)' }} /> 数据库总量与源站抓取进度
              </h3>
            </div>
            <div className="ops-inv-grid">
              <div>
                <div className="ops-inv-val tabular">{ov?.totals.teachers.toLocaleString() ?? '—'}</div>
                <div className="ops-inv-lbl">全库老师（本站收录 {ov?.totals.localTeachers ?? 0}）</div>
              </div>
              <div>
                <div className="ops-inv-val tabular">{ov?.totals.courses.toLocaleString() ?? '—'}</div>
                <div className="ops-inv-lbl">全库课程</div>
              </div>
              <div>
                <div className="ops-inv-val tabular">{ov?.totals.comments.toLocaleString() ?? '—'}</div>
                <div className="ops-inv-lbl">可见评论（本站新评 {ov?.totals.localComments ?? 0}）</div>
              </div>
              <div>
                <div className="ops-inv-val tabular">
                  {ov ? `${ov.crawl.teachersDone.toLocaleString()} / ${ov.crawl.coursesDone.toLocaleString()}` : '—'}
                </div>
                <div className="ops-inv-lbl">断点已爬 师 / 课</div>
              </div>
            </div>
          </section>
        </div>
      )}

      {/* TAB 2: MODERATION QUEUE */}
      {tab === 'submissions' && (
        <section className="panel">
          <div className="section-header" style={{ marginBottom: 14 }}>
            <h2 className="section-title">社区提交审核队列</h2>
            <div className="discover-tabs-pill compact-tabs">
              {(
                [
                  { id: 'pending', label: '待审核' },
                  { id: 'approved', label: '已通过' },
                  { id: 'rejected', label: '已驳回' },
                  { id: 'all', label: '全部' },
                ] as const
              ).map((st) => (
                <button
                  key={st.id}
                  type="button"
                  className={`nav-pill ${subStatus === st.id ? 'active' : ''}`}
                  aria-pressed={subStatus === st.id}
                  onClick={() => setSubStatus(st.id)}
                >
                  {st.label}
                </button>
              ))}
            </div>
          </div>

          {subsQuery.isLoading ? (
            <div className="skeleton" style={{ height: 120 }} />
          ) : (subsQuery.data?.submissions ?? []).length === 0 ? (
            <p className="ops-empty" style={{ padding: '32px 0' }}>
              当前分类下暂无提交工单。
            </p>
          ) : (
            <div className="ops-list">
              {subsQuery.data!.submissions.map((sub) => {
                const entries = Object.entries(sub.payload || {}).filter(
                  ([, v]) => v !== null && v !== undefined && v !== '' && !(Array.isArray(v) && v.length === 0)
                );
                return (
                  <article className="ops-item" key={sub.id}>
                    <div className="ops-item-head">
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                        <span className="badge badge-accent">{kindLabel(sub.kind)}</span>
                        <strong style={{ fontSize: 15 }}>{sub.targetLabel || `#${sub.id}`}</strong>
                        {sub.targetTid && (
                          <Link to={`/teacher/${sub.targetTid}`} style={{ fontSize: 12, color: 'var(--accent)' }}>
                            TID #{sub.targetTid} ↗
                          </Link>
                        )}
                        <span
                          className={`badge ${
                            sub.status === 'approved'
                              ? 'badge-accent'
                              : sub.status === 'rejected'
                                ? 'badge-warm'
                                : 'badge-neutral'
                          }`}
                        >
                          {sub.status === 'pending' ? '待审核' : sub.status === 'approved' ? '已通过' : '已驳回'}
                        </span>
                      </div>
                      <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                        {sub.submitterIp} · {fmtTime(sub.createdAt)}
                      </span>
                    </div>

                    <div className="ops-payload-grid">
                      {entries.map(([k, v]) => (
                        <div className="ops-payload-cell" key={k}>
                          <span className="ops-payload-k">{PAYLOAD_LABELS[k] ?? k}</span>
                          <span className="ops-payload-v">
                            {Array.isArray(v) ? v.join('、') : String(v)}
                          </span>
                        </div>
                      ))}
                    </div>

                    {sub.status === 'pending' && (
                      <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end', marginTop: 10 }}>
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          disabled={rejectSub.isPending || approveSub.isPending}
                          onClick={() => rejectSub.mutate({ id: sub.id })}
                        >
                          <XCircle size={13.5} /> 驳回
                        </button>
                        <button
                          type="button"
                          className="btn btn-accent btn-sm"
                          disabled={rejectSub.isPending || approveSub.isPending}
                          onClick={() => approveSub.mutate({ id: sub.id })}
                        >
                          <CheckCircle2 size={13.5} /> 通过并入库
                        </button>
                      </div>
                    )}
                  </article>
                );
              })}
            </div>
          )}
        </section>
      )}

      {/* TAB 3: TEACHERS MANAGEMENT */}
      {tab === 'teachers' && (
        <section className="panel">
          <div className="section-header ops-teacher-tools" style={{ marginBottom: 14 }}>
            <div className="ops-teacher-filters">
              <div className="ops-search-box">
                <Search size={14} style={{ color: 'var(--ink-muted)' }} />
                <input
                  value={teacherQ}
                  onChange={(e) => setTeacherQ(e.target.value)}
                  placeholder="搜姓名 / 学院 / TID…"
                />
              </div>
              <div className="discover-tabs-pill compact-tabs">
                {(
                  [
                    { id: 'all', label: '全部' },
                    { id: 'local', label: '本站' },
                    { id: 'upstream', label: '源站' },
                  ] as const
                ).map((src) => (
                  <button
                    key={src.id}
                    type="button"
                    className={`nav-pill ${teacherSource === src.id ? 'active' : ''}`}
                    aria-pressed={teacherSource === src.id}
                    onClick={() => setTeacherSource(src.id)}
                  >
                    {src.label}
                  </button>
                ))}
              </div>
            </div>

            <button type="button" className="btn btn-primary btn-sm" onClick={openNewTeacher}>
              <Plus size={14} /> 直接收录老师
            </button>
          </div>

          <div className="ops-list">
            {(teachersQuery.data?.teachers ?? []).map((t) => (
              <div className="ops-row" key={t.tid}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <Link to={`/teacher/${t.tid}`} style={{ fontWeight: 600, fontSize: 14.5 }}>
                      {t.name}
                    </Link>
                    <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                      #{t.tid}
                    </span>
                    {t.title && <span className="badge badge-neutral">{t.title}</span>}
                    {t.source === 'local' && <span className="badge badge-warm">本站</span>}
                  </div>
                  <div style={{ fontSize: 12.5, color: 'var(--ink-muted)', marginTop: 2 }}>
                    {t.college || '浙江大学'} · 评分 {t.score} · {t.ratingCount} 人打分 · {t.commentCount} 条评论
                  </div>
                </div>
                <div style={{ display: 'flex', gap: 6, flexShrink: 0 }}>
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => openEditTeacher(t)}>
                    <Pencil size={12.5} /> 编辑
                  </button>
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    style={{ color: 'var(--red)' }}
                    aria-label={`删除老师 ${t.name}`}
                    onClick={() => {
                      if (window.confirm(`确认删除老师「${t.name}」(#${t.tid}) 及其关联评价吗？`)) {
                        deleteTeacherMut.mutate(t.tid);
                      }
                    }}
                  >
                    <Trash2 size={12.5} />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* TAB 4: COMMENTS MODERATION */}
      {tab === 'comments' && (
        <section className="panel">
          <div className="section-header" style={{ marginBottom: 14 }}>
            <div className="discover-tabs-pill compact-tabs">
              {(
                [
                  { id: 'reported', label: '被举报' },
                  { id: 'local', label: '本站新评' },
                  { id: 'hidden', label: '已隐藏' },
                  { id: 'all', label: '全部' },
                ] as const
              ).map((f) => (
                <button
                  key={f.id}
                  type="button"
                  className={`nav-pill ${commentFilter === f.id ? 'active' : ''}`}
                  aria-pressed={commentFilter === f.id}
                  onClick={() => setCommentFilter(f.id)}
                >
                  {f.label}
                </button>
              ))}
            </div>

            <div className="ops-search-box">
              <Search size={14} style={{ color: 'var(--ink-muted)' }} />
              <input
                value={commentQ}
                onChange={(e) => setCommentQ(e.target.value)}
                placeholder="搜评论内容 / 老师名…"
              />
            </div>
          </div>

          {(commentsQuery.data?.comments ?? []).length === 0 ? (
            <p className="ops-empty" style={{ padding: '28px 0' }}>
              当前筛选下没有需要处理的评论。
            </p>
          ) : (
            <div className="ops-list">
              {commentsQuery.data!.comments.map((c) => (
                <article className="ops-item" key={c.id}>
                  <div className="ops-item-head">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                      <Link to={`/teacher/${c.tid}`} style={{ fontWeight: 600, fontSize: 14 }}>
                        {c.teacherName || `#${c.tid}`}
                      </Link>
                      {c.courseName && <span className="badge badge-accent">{c.courseName}</span>}
                      {c.source === 'local' && <span className="badge badge-warm">本站</span>}
                      {c.reportCount > 0 && (
                        <span className="badge" style={{ background: 'var(--red-soft)', color: 'var(--red)' }}>
                          被举报 {c.reportCount} 次
                        </span>
                      )}
                      {c.status === 'hidden' && <span className="badge badge-neutral">已隐藏</span>}
                    </div>
                    <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                      #{c.id} · 净票 {c.netVotes} · {fmtTime(c.createdAt)}
                    </span>
                  </div>
                  <p style={{ margin: '8px 0 10px', fontSize: 14, lineHeight: 1.6, whiteSpace: 'pre-wrap' }}>
                    {c.content}
                  </p>
                  <div style={{ display: 'flex', gap: 6, justifyContent: 'flex-end', flexWrap: 'wrap' }}>
                    {c.reportCount > 0 && (
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        onClick={() => commentStatusMut.mutate({ id: c.id, status: 'visible', clearReports: true })}
                      >
                        <Check size={12.5} /> 忽略举报
                      </button>
                    )}
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      onClick={() =>
                        commentStatusMut.mutate({
                          id: c.id,
                          status: c.status === 'visible' ? 'hidden' : 'visible',
                          clearReports: c.status === 'hidden',
                        })
                      }
                    >
                      {c.status === 'visible' ? <EyeOff size={12.5} /> : <Eye size={12.5} />}
                      {c.status === 'visible' ? '隐藏' : '恢复可见'}
                    </button>
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      style={{ color: 'var(--red)' }}
                      onClick={() => {
                        if (window.confirm('确认永久删除该条评论？')) deleteCommentMut.mutate(c.id);
                      }}
                    >
                      <Trash2 size={12.5} /> 删除
                    </button>
                  </div>
                </article>
              ))}
            </div>
          )}
        </section>
      )}

      {/* TAB 5: COURSES MANAGEMENT */}
      {tab === 'courses' && (
        <div className="ops-stack">
          <section className="panel panel-tight">
            <h3 className="section-title" style={{ fontSize: 14, marginBottom: 10 }}>
              直接新增课程 / 绩点
            </h3>
            <form
              className="ops-inline-form"
              onSubmit={(e) => {
                e.preventDefault();
                if (newCourse.name.trim()) createCourseMut.mutate();
              }}
            >
              <input
                className="input"
                placeholder="课程名称 *"
                value={newCourse.name}
                onChange={(e) => setNewCourse((v) => ({ ...v, name: e.target.value }))}
                required
              />
              <input
                className="input"
                placeholder="任课老师（可选）"
                value={newCourse.teacherName}
                onChange={(e) => setNewCourse((v) => ({ ...v, teacherName: e.target.value }))}
              />
              <input
                className="input tabular"
                placeholder="绩点 0~5"
                type="number"
                step="0.01"
                min="0"
                max="5"
                value={newCourse.gpa}
                onChange={(e) => setNewCourse((v) => ({ ...v, gpa: e.target.value }))}
              />
              <button type="submit" className="btn btn-primary" disabled={createCourseMut.isPending}>
                <Plus size={14} /> 添加
              </button>
            </form>
          </section>

          <section className="panel">
            <div className="section-header" style={{ marginBottom: 12 }}>
              <h2 className="section-title">课程目录（{coursesQuery.data?.total ?? 0}）</h2>
              <div className="ops-search-box">
                <Search size={14} style={{ color: 'var(--ink-muted)' }} />
                <input value={courseQ} onChange={(e) => setCourseQ(e.target.value)} placeholder="搜课程名…" />
              </div>
            </div>

            <div className="ops-list">
              {(coursesQuery.data?.courses ?? []).map((c) => (
                <div className="ops-row" key={c.id}>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <Link to={`/course/${encodeURIComponent(c.name)}`} style={{ fontWeight: 600, fontSize: 14.5 }}>
                      {c.name}
                    </Link>
                    <div style={{ fontSize: 12, color: 'var(--ink-muted)', marginTop: 2 }}>
                      {c.teacherCount} 位老师 {c.avgGpa ? `· 均绩 ${c.avgGpa.toFixed(2)}` : ''}{' '}
                      {c.source === 'local' ? '· 本站收录' : ''}
                    </div>
                  </div>
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    style={{ color: 'var(--red)' }}
                    aria-label={`删除课程 ${c.name}`}
                    onClick={() => {
                      if (window.confirm(`确认删除课程「${c.name}」吗？`)) deleteCourseMut.mutate(c.id);
                    }}
                  >
                    <Trash2 size={12.5} />
                  </button>
                </div>
              ))}
            </div>
          </section>
        </div>
      )}

      {/* TAB 6: ANNOUNCEMENTS */}
      {tab === 'announcements' && (
        <div className="ops-stack">
          <section className="panel">
            <h2 className="section-title" style={{ marginBottom: 12 }}>
              发布全站通知
            </h2>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (newNotice.title.trim()) createNoticeMut.mutate();
              }}
            >
              <div className="form-grid-2">
                <div className="field">
                  <label>通知标题 *</label>
                  <input
                    className="input"
                    value={newNotice.title}
                    onChange={(e) => setNewNotice((v) => ({ ...v, title: e.target.value }))}
                    placeholder="例如，春夏选课数据已更新"
                    required
                  />
                </div>
                <div className="field">
                  <label>类型</label>
                  <div className="discover-tabs-pill notice-tabs">
                    {(
                      [
                        { id: 'update', label: '更新动态' },
                        { id: 'notice', label: '重要公告' },
                        { id: 'info', label: '一般通知' },
                      ] as const
                    ).map((lv) => (
                      <button
                        key={lv.id}
                        type="button"
                        className={`nav-pill ${newNotice.level === lv.id ? 'active' : ''}`}
                        style={{ flex: 1 }}
                        aria-pressed={newNotice.level === lv.id}
                        onClick={() => setNewNotice((v) => ({ ...v, level: lv.id }))}
                      >
                        {lv.label}
                      </button>
                    ))}
                  </div>
                </div>
              </div>
              <div className="field">
                <label>正文内容</label>
                <textarea
                  className="textarea"
                  style={{ minHeight: 80 }}
                  value={newNotice.body}
                  onChange={(e) => setNewNotice((v) => ({ ...v, body: e.target.value }))}
                  placeholder="详细说明（可选）…"
                />
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer' }}>
                  <input
                    type="checkbox"
                    checked={newNotice.pinned}
                    onChange={(e) => setNewNotice((v) => ({ ...v, pinned: e.target.checked }))}
                  />
                  置顶展示
                </label>
                <button type="submit" className="btn btn-primary btn-sm" disabled={createNoticeMut.isPending}>
                  <Plus size={13.5} /> 发布通知
                </button>
              </div>
            </form>
          </section>

          <section className="panel">
            <h2 className="section-title" style={{ marginBottom: 10 }}>
              历史通知列表
            </h2>
            <div className="ops-list">
              {(noticesQuery.data?.announcements ?? []).map((n) => (
                <div className="ops-row" key={n.id}>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span className={`badge ${n.active ? 'badge-accent' : 'badge-neutral'}`}>
                        {n.active ? '展示中' : '已停用'}
                      </span>
                      <strong style={{ fontSize: 14 }}>{n.title}</strong>
                    </div>
                    {n.body && (
                      <div style={{ fontSize: 12.5, color: 'var(--ink-muted)', marginTop: 3 }}>{n.body}</div>
                    )}
                  </div>
                  <div style={{ display: 'flex', gap: 6, flexShrink: 0 }}>
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => toggleNoticeMut.mutate(n)}>
                      {n.active ? '停用' : '启用'}
                    </button>
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      style={{ color: 'var(--red)' }}
                      aria-label={`删除通知 ${n.title}`}
                      onClick={() => deleteNoticeMut.mutate(n.id)}
                    >
                      <Trash2 size={12.5} />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </section>
        </div>
      )}

      {/* Teacher Create / Edit Modal */}
      <AnimatePresence>
        {editingTeacher !== null && (
          <motion.div
            className="modal-backdrop"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            onClick={() => setEditingTeacher(null)}
          >
            <motion.div
              className="modal-sheet"
              role="dialog" aria-modal="true" aria-label="教师档案"
              style={{ maxWidth: 560 }}
              initial={{ opacity: 0, y: 18, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 12, scale: 0.98 }}
              transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
              onClick={(e) => e.stopPropagation()}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14 }}>
                <h2 style={{ margin: 0, fontSize: 17, fontWeight: 600 }}>
                  {editingTeacher === 'new' ? '直接收录新老师' : `编辑老师 · ${editingTeacher.name}`}
                </h2>
                <button type="button" className="icon-btn" aria-label="关闭" onClick={() => setEditingTeacher(null)}>
                  <X size={15} />
                </button>
              </div>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  saveTeacherMut.mutate();
                }}
              >
                <div className="form-grid-2">
                  <div className="field">
                    <label>姓名 *</label>
                    <input className="input" value={tForm.name} onChange={(e) => setTForm((f) => ({ ...f, name: e.target.value }))} required />
                  </div>
                  <div className="field">
                    <label>职称</label>
                    <input className="input" value={tForm.title} onChange={(e) => setTForm((f) => ({ ...f, title: e.target.value }))} />
                  </div>
                </div>
                <div className="form-grid-2">
                  <div className="field">
                    <label>学院</label>
                    <input className="input" value={tForm.college} onChange={(e) => setTForm((f) => ({ ...f, college: e.target.value }))} />
                  </div>
                  <div className="field">
                    <label>系所</label>
                    <input className="input" value={tForm.department} onChange={(e) => setTForm((f) => ({ ...f, department: e.target.value }))} />
                  </div>
                </div>
                <div className="form-grid-2">
                  <div className="field">
                    <label>邮箱</label>
                    <input className="input" value={tForm.email} onChange={(e) => setTForm((f) => ({ ...f, email: e.target.value }))} />
                  </div>
                  <div className="field">
                    <label>办公地点</label>
                    <input className="input" value={tForm.office} onChange={(e) => setTForm((f) => ({ ...f, office: e.target.value }))} />
                  </div>
                </div>
                <div className="field">
                  <label>研究方向</label>
                  <input className="input" value={tForm.researchAreas} onChange={(e) => setTForm((f) => ({ ...f, researchAreas: e.target.value }))} />
                </div>
                {editingTeacher === 'new' && (
                  <div className="field">
                    <label>所授课程（逗号分隔）</label>
                    <input
                      className="input"
                      value={tForm.coursesText}
                      onChange={(e) => setTForm((f) => ({ ...f, coursesText: e.target.value }))}
                      placeholder="如：微积分（甲）Ⅰ，线性代数"
                    />
                  </div>
                )}
                <div className="field">
                  <label>简介 / 备注</label>
                  <textarea className="textarea" style={{ minHeight: 72 }} value={tForm.bio} onChange={(e) => setTForm((f) => ({ ...f, bio: e.target.value }))} />
                </div>
                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                  <button type="button" className="btn btn-ghost" onClick={() => setEditingTeacher(null)}>
                    取消
                  </button>
                  <button type="submit" className="btn btn-primary" disabled={saveTeacherMut.isPending}>
                    {saveTeacherMut.isPending ? '保存中…' : '保存'}
                  </button>
                </div>
              </form>
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
