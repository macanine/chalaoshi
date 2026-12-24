import { useEffect, useState } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { AnimatePresence, motion } from 'motion/react';
import { BookPlus, CheckCircle2, Plus, UserPlus, X } from 'lucide-react';
import { api, ApiError } from '../lib/api';
import TurnstileBox from './TurnstileBox';
import CustomSelect from './CustomSelect';

interface Props {
  open: boolean;
  initialTab: 'teacher' | 'course';
  presetTeacher?: { tid: string; name: string };
  presetCourse?: string;
  presetCourses?: string[];
  onClose: () => void;
}

export default function AddEntityModal({
  open,
  initialTab,
  presetTeacher,
  presetCourse,
  presetCourses,
  onClose,
}: Props) {
  const [tab, setTab] = useState<'teacher' | 'course' | null>(null);
  const [turnstileToken, setTurnstileToken] = useState('');
  const [turnstileReset, setTurnstileReset] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submittedMsg, setSubmittedMsg] = useState<string | null>(null);

  // Rich Teacher fields
  const [teacherName, setTeacherName] = useState('');
  const [college, setCollege] = useState('');
  const [title, setTitle] = useState('');
  const [department, setDepartment] = useState('');
  const [email, setEmail] = useState('');
  const [office, setOffice] = useState('');
  const [researchAreas, setResearchAreas] = useState('');
  const [courseDraft, setCourseDraft] = useState('');
  const [courses, setCourses] = useState<string[]>([]);

  // Course / GPA fields
  const [courseName, setCourseName] = useState(presetCourse ?? '');
  const [customCourse, setCustomCourse] = useState(false);
  const [courseSearch, setCourseSearch] = useState('');
  const [debouncedCourseSearch, setDebouncedCourseSearch] = useState('');
  const [courseCode, setCourseCode] = useState('');
  const [courseCollege, setCourseCollege] = useState('');
  const [linkTeacherName, setLinkTeacherName] = useState(presetTeacher?.name ?? '');
  const [gpaStr, setGpaStr] = useState('');

  const activeTab = presetTeacher || presetCourse ? 'course' : tab ?? initialTab;

  useEffect(() => {
    if (!open) return;
    const timer = window.setTimeout(() => setDebouncedCourseSearch(courseSearch.trim()), 180);
    return () => window.clearTimeout(timer);
  }, [courseSearch, open]);

  const coursesQuery = useQuery({
    queryKey: ['entity-course-options', debouncedCourseSearch],
    queryFn: ({ signal }) => api.listCourses(debouncedCourseSearch, 50, { signal }),
    enabled: open && activeTab === 'course' && !presetCourse,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  });

  const normalizedSearch = debouncedCourseSearch.toLowerCase();
  const presetCourseMatches = (presetCourses ?? []).filter(
    (name) => !normalizedSearch || name.toLowerCase().includes(normalizedSearch)
  );
  const selectedCourseOption = !customCourse && courseName ? [courseName] : [];
  const remoteCourseMatches = coursesQuery.data?.courses.map((course) => course.name) ?? [];
  const courseOptions = Array.from(
    new Set(
      normalizedSearch
        ? [...presetCourseMatches, ...remoteCourseMatches, ...selectedCourseOption]
        : [...selectedCourseOption, ...presetCourseMatches, ...remoteCourseMatches]
    )
  );
  const courseStatusLabel = coursesQuery.isFetching
    ? debouncedCourseSearch
      ? '正在搜索课程…'
      : '正在加载已有课程…'
    : coursesQuery.isError
      ? '课程列表加载失败，可直接手动输入'
      : debouncedCourseSearch
        ? `未找到「${debouncedCourseSearch}」`
        : '暂无已有课程';

  useEffect(() => {
    if (!open) {
      setCourseSearch('');
      setDebouncedCourseSearch('');
      return;
    }
    setTeacherName('');
    setCollege('');
    setTitle('');
    setDepartment('');
    setEmail('');
    setOffice('');
    setResearchAreas('');
    setCourseDraft('');
    setCourses([]);
    setCourseName(presetCourse ?? '');
    setCustomCourse(false);
    setCourseSearch('');
    setDebouncedCourseSearch('');
    setCourseCode('');
    setCourseCollege('');
    setLinkTeacherName(presetTeacher?.name ?? '');
    setGpaStr('');
    setError(null);
    setSubmittedMsg(null);
    setTurnstileToken('');
  }, [open, presetCourse, presetTeacher?.name, presetTeacher?.tid]);

  function pushCourseChip() {
    const c = courseDraft.trim();
    if (!c) return;
    if (!courses.includes(c) && courses.length < 10) {
      setCourses((prev) => [...prev, c]);
    }
    setCourseDraft('');
  }

  async function submitTeacher(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    if (!teacherName.trim()) {
      setError('请填写老师姓名');
      return;
    }
    const allCourses = [...courses];
    if (courseDraft.trim() && !allCourses.includes(courseDraft.trim())) {
      allCourses.push(courseDraft.trim());
    }
    setSubmitting(true);
    try {
      const res = await api.createTeacher({
        name: teacherName.trim(),
        college: college.trim(),
        title: title.trim() || undefined,
        department: department.trim() || undefined,
        email: email.trim() || undefined,
        office: office.trim() || undefined,
        researchAreas: researchAreas.trim() || undefined,
        courses: allCourses,
        turnstileToken: turnstileToken || undefined,
      });
      setTeacherName('');
      setCollege('');
      setTitle('');
      setDepartment('');
      setEmail('');
      setOffice('');
      setResearchAreas('');
      setCourseDraft('');
      setCourses([]);
      setSubmittedMsg(res.message || '已提交审核，管理员核验通过后自动收录');
      setTurnstileReset((n) => n + 1);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '提交失败，请重试');
      setTurnstileReset((n) => n + 1);
    } finally {
      setSubmitting(false);
    }
  }

  async function submitCourse(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    const cName = (presetCourse || courseName).trim();
    if (!cName) {
      setError('请选择已有课程或填写新课程名称');
      return;
    }
    let gpaNum: number | undefined;
    if (gpaStr.trim()) {
      const parsed = Number.parseFloat(gpaStr.trim());
      if (!Number.isFinite(parsed) || parsed < 0 || parsed > 5) {
        setError('绩点需在 0.00 ~ 5.00 之间');
        return;
      }
      gpaNum = parsed;
    }
    setSubmitting(true);
    try {
      const res = await api.createCourse({
        name: cName,
        code: courseCode.trim() || undefined,
        college: courseCollege.trim() || undefined,
        teacherTid: presetTeacher?.tid,
        teacherName: (presetTeacher?.name || linkTeacherName).trim() || undefined,
        gpa: gpaNum,
        turnstileToken: turnstileToken || undefined,
      });
      setGpaStr('');
      setCourseCode('');
      setSubmittedMsg(res.message || '已提交审核，管理员核验通过后上线');
      setTurnstileReset((n) => n + 1);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '提交失败，请重试');
      setTurnstileReset((n) => n + 1);
    } finally {
      setSubmitting(false);
    }
  }

  function handleClose() {
    setTab(null);
    setSubmittedMsg(null);
    setError(null);
    onClose();
  }

  // Escape closes the modal; a nested CustomSelect handles (and prevents) its own Escape first.
  useEffect(() => {
    if (!open) return;
    function onKeyDown(e: KeyboardEvent) {
      if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing) return;
      setTab(null);
      setSubmittedMsg(null);
      setError(null);
      onClose();
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          className="modal-backdrop"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          onClick={handleClose}
        >
          <motion.div
            className="modal-sheet"
            role="dialog" aria-modal="true" aria-label="提交老师与课程"
            style={{ maxWidth: 560 }}
            initial={{ opacity: 0, y: 18, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 12, scale: 0.98 }}
            transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
            onClick={(e) => e.stopPropagation()}
          >
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 14 }}>
              <div>
                <h2 style={{ margin: 0, fontSize: 17.5, fontWeight: 600, letterSpacing: '-0.015em' }}>
                  {presetTeacher
                    ? `为 ${presetTeacher.name} 关联课程 / 报绩点`
                    : presetCourse
                      ? `为「${presetCourse}」补充老师或绩点`
                      : '提交新老师与课程'}
                </h2>
                <p style={{ margin: '3px 0 0', fontSize: 12, color: 'var(--ink-muted)' }}>
                  管理员审核通过后公开
                </p>
              </div>
              <button type="button" className="icon-btn" style={{ width: 32, height: 32 }} onClick={handleClose} aria-label="关闭">
                <X size={15} />
              </button>
            </div>

            {submittedMsg ? (
              <div style={{ textAlign: 'center', padding: '26px 12px 12px' }}>
                <CheckCircle2 size={36} style={{ color: 'var(--green)', marginBottom: 10 }} />
                <div style={{ fontSize: 16, fontWeight: 600, marginBottom: 6 }}>已提交审核</div>
                <p style={{ margin: '0 0 20px', fontSize: 13.5, color: 'var(--ink-secondary)' }}>{submittedMsg}</p>
                <button type="button" className="btn btn-primary" onClick={handleClose}>
                  知道了
                </button>
              </div>
            ) : (
              <>
                {!presetTeacher && !presetCourse && (
                  <div className="discover-tabs-pill submission-tabs">
                    <button
                      type="button"
                      className={`nav-pill ${activeTab === 'teacher' ? 'active' : ''}`}
                      aria-pressed={activeTab === 'teacher'}
                      onClick={() => {
                        setTab('teacher');
                        setError(null);
                      }}
                    >
                      <UserPlus size={13.5} /> 收录新老师
                    </button>
                    <button
                      type="button"
                      className={`nav-pill ${activeTab === 'course' ? 'active' : ''}`}
                      aria-pressed={activeTab === 'course'}
                      onClick={() => {
                        setTab('course');
                        setError(null);
                      }}
                    >
                      <BookPlus size={13.5} /> 课程与绩点
                    </button>
                  </div>
                )}

            {activeTab === 'teacher' ? (
              <form onSubmit={submitTeacher}>
                <div className="form-grid-2">
                  <div className="field">
                    <label htmlFor="new-teacher-name">老师姓名 *</label>
                    <input
                      id="new-teacher-name"
                      className="input"
                      value={teacherName}
                      onChange={(e) => setTeacherName(e.target.value)}
                      placeholder="如：陈建海"
                      maxLength={40}
                      required
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="new-teacher-title">职称</label>
                    <input
                      id="new-teacher-title"
                      className="input"
                      value={title}
                      onChange={(e) => setTitle(e.target.value)}
                      placeholder="教授 / 副教授 / 百人计划研究员"
                      maxLength={40}
                    />
                  </div>
                </div>

                <div className="form-grid-2">
                  <div className="field">
                    <label htmlFor="new-teacher-college">所属学院</label>
                    <input
                      id="new-teacher-college"
                      className="input"
                      value={college}
                      onChange={(e) => setCollege(e.target.value)}
                      placeholder="计算机科学与技术学院"
                      maxLength={60}
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="new-teacher-dept">系所 / 研究所</label>
                    <input
                      id="new-teacher-dept"
                      className="input"
                      value={department}
                      onChange={(e) => setDepartment(e.target.value)}
                      placeholder="如：系统结构与网络安全研究所"
                      maxLength={60}
                    />
                  </div>
                </div>

                <div className="form-grid-2">
                  <div className="field">
                    <label htmlFor="new-teacher-email">邮箱</label>
                    <input
                      id="new-teacher-email"
                      className="input"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      placeholder="name@zju.edu.cn"
                      maxLength={80}
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="new-teacher-office">办公地点 / 校区</label>
                    <input
                      id="new-teacher-office"
                      className="input"
                      value={office}
                      onChange={(e) => setOffice(e.target.value)}
                      placeholder="如：紫金港曹光彪西楼"
                      maxLength={80}
                    />
                  </div>
                </div>

                <div className="field">
                  <label htmlFor="new-teacher-research">研究方向</label>
                  <input
                    id="new-teacher-research"
                    className="input"
                    value={researchAreas}
                    onChange={(e) => setResearchAreas(e.target.value)}
                    placeholder="如：分布式系统、人工智能安全、体系结构"
                    maxLength={160}
                  />
                </div>

                <div className="field">
                  <label htmlFor="new-teacher-course">所授课程（可添加多门）</label>
                  <div style={{ display: 'flex', gap: 8 }}>
                    <input
                      id="new-teacher-course"
                      className="input"
                      value={courseDraft}
                      onChange={(e) => setCourseDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                          e.preventDefault();
                          pushCourseChip();
                        }
                      }}
                      placeholder="输入课程名后点右侧添加"
                      maxLength={80}
                    />
                    <button
                      type="button"
                      className="btn btn-secondary add-course-chip"
                      onClick={pushCourseChip}
                      aria-label="添加课程"
                    >
                      <Plus size={16} />
                    </button>
                  </div>
                  {courses.length > 0 && (
                    <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 8 }}>
                      {courses.map((c) => (
                        <button
                          type="button"
                          key={c}
                          className="chip active"
                          aria-label={`移除课程 ${c}`}
                          title="点击移除"
                          onClick={() => setCourses((prev) => prev.filter((x) => x !== c))}
                        >
                          {c} <X size={12} aria-hidden="true" />
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <TurnstileBox onToken={setTurnstileToken} resetKey={turnstileReset} />
                {error && (
                  <p style={{ color: 'var(--red)', fontSize: 13.5, margin: '0 0 12px' }}>{error}</p>
                )}
                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
                  <button type="button" className="btn btn-ghost" onClick={handleClose}>
                    取消
                  </button>
                  <button type="submit" className="btn btn-accent" disabled={submitting}>
                    {submitting ? '提交中…' : '提交审核'}
                  </button>
                </div>
              </form>
            ) : (
              <form onSubmit={submitCourse}>
                {!presetCourse && (
                  <div className="field">
                    <label>{customCourse ? '新课程名称 *' : '选择课程 *'}</label>
                    <div className="entity-course-select">
                      <CustomSelect
                        ariaLabel="选择已有课程"
                        value={customCourse ? '__custom__' : courseName ? `course:${courseName}` : ''}
                        placeholder={coursesQuery.isLoading ? '正在加载已有课程…' : '选择已有课程'}
                        remote
                        loading={coursesQuery.isFetching}
                        searchPlaceholder="搜索课程名或课程代码…"
                        onSearchChange={setCourseSearch}
                        options={[
                          ...(courseOptions.length > 0
                            ? courseOptions.map((name) => ({ value: `course:${name}`, label: name }))
                            : [{ value: '__status__', label: courseStatusLabel, disabled: true }]),
                          { value: '__custom__', label: '其他课程（手动输入）' },
                        ]}
                        onChange={(value) => {
                          if (value === '__custom__') {
                            setCustomCourse(true);
                            setCourseName('');
                          } else {
                            setCustomCourse(false);
                            setCourseName(value.startsWith('course:') ? value.slice(7) : '');
                          }
                        }}
                      />
                    </div>
                    {customCourse && (
                      <input
                        id="new-course-name"
                        className="input"
                        style={{ marginTop: 8 }}
                        value={courseName}
                        onChange={(e) => setCourseName(e.target.value)}
                        placeholder="输入新课程名称"
                        maxLength={80}
                        required
                      />
                    )}
                  </div>
                )}
                {!presetTeacher && (
                  <div className="field">
                    <label htmlFor="new-course-teacher">任课老师姓名（可选，自动关联到该老师）</label>
                    <input
                      id="new-course-teacher"
                      className="input"
                      value={linkTeacherName}
                      onChange={(e) => setLinkTeacherName(e.target.value)}
                      placeholder="例如：翁恺"
                      maxLength={40}
                    />
                  </div>
                )}
                <div className="form-grid-2">
                  <div className="field">
                    <label htmlFor="new-course-gpa">上报绩点（0~5，可选）</label>
                    <input
                      id="new-course-gpa"
                      className="input tabular"
                      type="number"
                      step="0.01"
                      min="0"
                      max="5"
                      value={gpaStr}
                      onChange={(e) => setGpaStr(e.target.value)}
                      placeholder="4.20"
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="new-course-code">课程代码（可选）</label>
                    <input
                      id="new-course-code"
                      className="input"
                      value={courseCode}
                      onChange={(e) => setCourseCode(e.target.value)}
                      placeholder="CS101"
                      maxLength={30}
                    />
                  </div>
                </div>
                {!presetTeacher && !presetCourse && (
                  <div className="field">
                    <label htmlFor="new-course-college">开课学院（可选）</label>
                    <input
                      id="new-course-college"
                      className="input"
                      value={courseCollege}
                      onChange={(e) => setCourseCollege(e.target.value)}
                      placeholder="计算机科学与技术学院"
                      maxLength={60}
                    />
                  </div>
                )}
                <TurnstileBox onToken={setTurnstileToken} resetKey={turnstileReset} />
                {error && (
                  <p style={{ color: 'var(--red)', fontSize: 13.5, margin: '0 0 12px' }}>{error}</p>
                )}
                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
                  <button type="button" className="btn btn-ghost" onClick={handleClose}>
                    取消
                  </button>
                  <button type="submit" className="btn btn-accent" disabled={submitting}>
                    {submitting ? '提交中…' : '提交审核'}
                  </button>
                </div>
              </form>
            )}
              </>
            )}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
