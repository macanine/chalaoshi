import { useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { AnimatePresence, motion } from 'motion/react';
import { ArrowRight, Search, X } from 'lucide-react';
import { api } from '../lib/api';
import { prefetchTeacherPage } from '../lib/boot';
import HighlightText from './HighlightText';
import ScoreBadge from './ScoreBadge';

interface Props {
  open: boolean;
  onClose: () => void;
  onOpenAdd: (tab: 'teacher' | 'course') => void;
}

const scopes = [
  { id: 'all', label: '综合', placeholder: '搜老师、拼音、课程或学院…' },
  { id: 'teacher', label: '老师与学院', placeholder: '搜姓名、拼音简拼、同音字或学院…' },
  { id: 'course', label: '课程绩点', placeholder: '搜课程名、缩写或课程代码…' },
] as const;

type Scope = (typeof scopes)[number]['id'];

type FlatItem =
  | { kind: 'teacher'; key: string; tid: string; title: string; sub: string; score?: string }
  | { kind: 'course'; key: string; name: string; title: string; sub: string }
  | { kind: 'college'; key: string; name: string; title: string };

function previewCount() {
  const height = window.visualViewport?.height ?? window.innerHeight;
  if (height < 460) return 2;
  return window.innerWidth <= 720 || height < 600 ? 3 : 4;
}

export default function CommandPalette({ open, onClose, onOpenAdd }: Props) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { pathname } = useLocation();
  const [selection, setSelection] = useState<Scope | null>(null);
  const scope = selection ?? (pathname.startsWith('/course') ? 'course' : 'all');
  const listRef = useRef<HTMLDivElement>(null);
  const sheetRef = useRef<HTMLDivElement>(null);
  const [preview, setPreview] = useState(previewCount);
  const [query, setQuery] = useState('');
  const [debounced, setDebounced] = useState('');
  const [activeIdx, setActiveIdx] = useState(0);
  const [composing, setComposing] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  // Crisp 100ms debounce, paused during IME composition.
  useEffect(() => {
    if (composing) return;
    const trimmed = query.trim();
    if (!trimmed) {
      setDebounced('');
      return;
    }
    const t = setTimeout(() => setDebounced(trimmed), 100);
    return () => clearTimeout(t);
  }, [query, composing]);

  useEffect(() => {
    if (!open) {
      setQuery('');
      setDebounced('');
      setComposing(false);
      setSelection(null);
      setActiveIdx(0);
      return;
    }
    function updatePreviewSize() {
      setPreview(previewCount());
    }
    updatePreviewSize();
    window.addEventListener('resize', updatePreviewSize);
    window.visualViewport?.addEventListener('resize', updatePreviewSize);
    const previousFocus = document.activeElement;
    inputRef.current?.focus({ preventScroll: true });
    return () => {
      window.removeEventListener('resize', updatePreviewSize);
      window.visualViewport?.removeEventListener('resize', updatePreviewSize);
      if (previousFocus instanceof HTMLElement) previousFocus.focus({ preventScroll: true });
    };
  }, [open]);

  const coursesOnly = scope === 'course';
  const hasQuery = debounced.length > 0;

  // Instant empty-state suggestions reuse already-cached recent queries (0ms, no spinner flash).
  const { data: recentData } = useQuery({
    queryKey: ['recent'],
    queryFn: ({ signal }) => api.getRecent({ signal }),
    enabled: open && !hasQuery,
    staleTime: 30_000,
  });

  // Share the exact same ['suggest', debounced, 8] key with HomeSearchBox when searching!
  const suggestQuery = useQuery({
    queryKey: ['suggest', debounced, 8],
    queryFn: ({ signal }) => api.suggest({ q: debounced, limit: 8 }, { signal }),
    enabled: open && hasQuery && !coursesOnly,
    placeholderData: keepPreviousData,
    staleTime: 45_000,
  });

  const courseQuery = useQuery({
    queryKey: ['courses-suggest', debounced],
    queryFn: ({ signal }) => api.listCourses(debounced, 12, { signal }),
    enabled: open && hasQuery && coursesOnly,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  });

  const activeQuery = coursesOnly ? courseQuery : suggestQuery;
  const isFetching = hasQuery ? activeQuery.isFetching : false;
  const isError = hasQuery ? activeQuery.isError : false;

  const flatItems = useMemo<FlatItem[]>(() => {
    if (!hasQuery) {
      const list: FlatItem[] = [];
      if (!recentData) return list;
      const tList = coursesOnly ? [] : recentData.teachers.filter((t) => Boolean(t.tid));
      const cList = scope === 'teacher' ? [] : recentData.courses;
      const mixed = scope === 'all' && tList.length > 0 && cList.length > 0;
      for (const t of tList.slice(0, mixed ? preview : 6)) {
        list.push({
          kind: 'teacher',
          key: `rt-${t.tid}`,
          tid: t.tid!,
          title: t.name,
          sub: t.college || '最近常查',
        });
      }
      for (const c of cList.slice(0, mixed ? preview : 8)) {
        list.push({
          kind: 'course',
          key: `rc-${c.course}`,
          name: c.course,
          title: c.course,
          sub: '热门课程绩点',
        });
      }
      return list;
    }

    const list: FlatItem[] = [];
    if (coursesOnly) {
      for (const course of (courseQuery.data?.courses ?? []).slice(0, 12)) {
        list.push({
          kind: 'course',
          key: `c-${course.id}`,
          name: course.name,
          title: course.name,
          sub: `${course.teacherCount} 位老师${course.avgGpa != null ? ` · 均绩 ${course.avgGpa.toFixed(2)}` : ''}`,
        });
      }
      return list;
    }

    const data = suggestQuery.data;
    if (!data) return list;
    const teachers = data.teachers;
    const courses = scope === 'teacher' ? [] : data.courses;
    const colleges = data.colleges;
    const mixed = scope === 'all' && teachers.length > 0 && courses.length > 0;

    for (const teacher of teachers.slice(0, mixed ? preview : 8)) {
      list.push({
        kind: 'teacher',
        key: `t-${teacher.tid}`,
        tid: teacher.tid,
        title: teacher.name,
        sub: `${teacher.college || '浙江大学'}${teacher.commentCount ? ` · ${teacher.commentCount} 评` : ''}`,
        score: teacher.score,
      });
    }
    for (const course of courses.slice(0, mixed ? preview : 10)) {
      list.push({
        kind: 'course',
        key: `c-${course.id}`,
        name: course.name,
        title: course.name,
        sub: `${course.teacherCount} 位老师${course.avgGpa != null ? ` · 均绩 ${course.avgGpa.toFixed(2)}` : ''}`,
      });
    }
    for (const college of colleges.slice(0, 4)) {
      list.push({ kind: 'college', key: `col-${college}`, name: college, title: college });
    }
    return list;
  }, [hasQuery, recentData, coursesOnly, scope, preview, courseQuery.data, suggestQuery.data]);

  useEffect(() => {
    setActiveIdx(0);
    listRef.current?.scrollTo(0, 0);
  }, [scope, debounced, preview]);

  function selectItem(item: FlatItem) {
    onClose();
    if (item.kind === 'teacher') {
      navigate(`/teacher/${item.tid}`);
    } else if (item.kind === 'course') {
      navigate(`/course/${encodeURIComponent(item.name)}`);
    } else {
      navigate(`/?college=${encodeURIComponent(item.name)}`);
    }
  }

  function submitFullSearch() {
    const trimmed = query.trim();
    if (!trimmed) return;
    onClose();
    if (coursesOnly) {
      navigate(`/course/${encodeURIComponent(trimmed)}`);
    } else {
      navigate(`/?q=${encodeURIComponent(trimmed)}`);
    }
  }

  function handleKeyDown(e: React.KeyboardEvent) {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
    } else if (e.key === 'Tab') {
      const controls = sheetRef.current?.querySelectorAll<HTMLElement>('input, button');
      if (!controls?.length) return;
      const first = controls[0];
      const last = controls[controls.length - 1];
      if (e.shiftKey && e.target === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && e.target === last) {
        e.preventDefault();
        first.focus();
      }
    } else if (e.target !== inputRef.current) {
      return;
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!flatItems.length) return;
      const delta = e.key === 'ArrowDown' ? 1 : -1;
      const next = (activeIdx + delta + flatItems.length) % flatItems.length;
      setActiveIdx(next);
      listRef.current?.querySelectorAll('.dropdown-item')[next]?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Home' || e.key === 'End') {
      e.preventDefault();
      if (!flatItems.length) return;
      const next = e.key === 'Home' ? 0 : flatItems.length - 1;
      setActiveIdx(next);
      listRef.current?.querySelectorAll('.dropdown-item')[next]?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (flatItems[activeIdx]) {
        selectItem(flatItems[activeIdx]);
      } else if (query.trim()) {
        submitFullSearch();
      }
    }
  }

  const hasLoaded = hasQuery ? Boolean(coursesOnly ? courseQuery.data : suggestQuery.data) : Boolean(recentData);

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          className="modal-backdrop command-backdrop"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.14 }}
          onClick={onClose}
        >
          <motion.div
            ref={sheetRef}
            className="modal-sheet command-sheet"
            role="dialog"
            aria-label="全局搜索"
            aria-modal="true"
            initial={{ opacity: 0, y: -12, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -8, scale: 0.985 }}
            transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
            onClick={(e) => e.stopPropagation()}
            onKeyDown={handleKeyDown}
          >
            <div className="command-field">
              <Search size={18} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
              <input
                ref={inputRef}
                type="search"
                enterKeyHint="search"
                autoComplete="off"
                spellCheck={false}
                value={query}
                onChange={(e) => {
                  setQuery(e.target.value);
                  setActiveIdx(0);
                }}
                onCompositionStart={() => setComposing(true)}
                onCompositionEnd={(e) => {
                  const val = e.currentTarget.value;
                  setQuery(val);
                  setDebounced(val.trim());
                  setComposing(false);
                }}
                aria-label="输入搜索关键词"
                maxLength={60}
                placeholder={scopes.find((item) => item.id === scope)?.placeholder}
                className="command-input"
              />
              {query && (
                <button
                  type="button"
                  className="icon-btn"
                  style={{ width: 28, height: 28, border: 'none', background: 'transparent' }}
                  onClick={() => {
                    setQuery('');
                    setDebounced('');
                    inputRef.current?.focus();
                  }}
                  aria-label="清空"
                >
                  <X size={14} />
                </button>
              )}
              <button type="button" className="command-close" onClick={onClose} aria-label="关闭搜索">
                <span className="kbd">ESC</span><span className="command-cancel">取消</span>
              </button>
            </div>

            <div className="command-scopes" role="group" aria-label="搜索范围">
              {scopes.map(({ id, label }) => (
                <button
                  key={id}
                  type="button"
                  aria-pressed={scope === id}
                  onClick={() => {
                    setSelection(id);
                    inputRef.current?.focus({ preventScroll: true });
                  }}
                >
                  {label}
                  {scope === id && <motion.span layoutId="command-underline" transition={{ duration: 0.16 }} />}
                </button>
              ))}
            </div>

            <div className="command-list" ref={listRef} data-scope={scope}>
              {flatItems.length === 0 && (
                <p className="command-message" role="status">
                  {isError && !hasLoaded ? (
                    <>
                      检索失败，请稍后重试{' '}
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        onClick={() => void activeQuery.refetch()}
                        disabled={isFetching}
                      >
                        重试
                      </button>
                    </>
                  ) : !hasLoaded || isFetching ? (
                    '正在检索…'
                  ) : (
                    <>
                      未找到「{debounced}」
                      <button
                        type="button"
                        className="command-inline-link"
                        onClick={submitFullSearch}
                      >
                        按回车查看完整结果
                      </button>
                    </>
                  )}
                </p>
              )}

              {flatItems.map((item, idx) => {
                const prevKind = idx > 0 ? flatItems[idx - 1].kind : null;
                const showGroup = item.kind !== prevKind && (scope === 'all' || !hasQuery || item.kind === 'college');
                const groupLabel = !hasQuery
                  ? item.kind === 'teacher'
                    ? '最近常查 · 老师'
                    : '热门课程绩点'
                  : item.kind === 'teacher'
                    ? '老师'
                    : item.kind === 'course'
                      ? '课程绩点'
                      : '学院';
                return (
                  <div key={item.key} data-kind={item.kind}>
                    {showGroup && <div className="dropdown-group-label">{groupLabel}</div>}
                    <button
                      type="button"
                      className={`dropdown-item ${idx === activeIdx ? 'selected' : ''}`}
                      onMouseDown={(e) => e.preventDefault()}
                      onMouseEnter={() => {
                        setActiveIdx(idx);
                        if (item.kind === 'teacher') prefetchTeacherPage(qc, item.tid);
                      }}
                      onClick={() => selectItem(item)}
                    >
                      <div style={{ minWidth: 0 }}>
                        <div className="dropdown-item-title">
                          <HighlightText text={item.title} query={debounced} />
                        </div>
                        {'sub' in item && <div className="dropdown-item-sub">{item.sub}</div>}
                      </div>
                      {item.kind === 'teacher' && item.score ? (
                        <ScoreBadge score={item.score} size="sm" />
                      ) : (
                        <ArrowRight size={14} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                      )}
                    </button>
                  </div>
                );
              })}
            </div>

            <div className="command-footer">
              <span>↑↓ 选择 · Enter 直达</span>
              {hasQuery && (
                <button type="button" onClick={submitFullSearch}>
                  查看全部「{debounced}」
                </button>
              )}
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onOpenAdd('teacher');
                }}
              >
                + 收录老师
              </button>
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onOpenAdd('course');
                }}
              >
                + 新增课程
              </button>
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
