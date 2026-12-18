import { useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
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
  { id: 'all', label: '综合', placeholder: '搜老师、课程或学院…' },
  { id: 'teacher', label: '老师与学院', placeholder: '搜老师、拼音简拼或学院…' },
  { id: 'course', label: '课程绩点', placeholder: '搜课程，查绩点…' },
] as const;

type Scope = typeof scopes[number]['id'];

type FlatItem =
  | { kind: 'teacher'; tid: string; title: string; sub: string; score: string }
  | { kind: 'course'; name: string; title: string; sub: string }
  | { kind: 'college'; name: string; title: string };

function previewCount() {
  const height = window.visualViewport?.height ?? window.innerHeight;
  if (height < 460) return 1;
  return window.innerWidth <= 720 || height < 600 ? 2 : 3;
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
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const t = setTimeout(() => setDebounced(query.trim()), 160);
    return () => clearTimeout(t);
  }, [query]);

  useEffect(() => {
    if (!open) {
      setQuery('');
      setDebounced('');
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
  const ready = query.trim() === debounced;
  const { data, isFetching, isError } = useQuery({
    queryKey: ['cmd-suggest', debounced, coursesOnly],
    queryFn: async () => {
      if (!coursesOnly) return api.suggest({ q: debounced, limit: 8 });
      const { courses } = await api.listCourses(debounced, 12);
      return { teachers: [], courses, colleges: [] };
    },
    enabled: open && ready,
    staleTime: 60_000,
  });

  const flatItems = useMemo<FlatItem[]>(() => {
    if (!data || !ready) return [];
    const list: FlatItem[] = [];
    const mixed = scope === 'all' && data.teachers.length > 0 && data.courses.length > 0;
    for (const teacher of data.teachers.slice(0, mixed ? preview : 8)) {
      list.push({
        kind: 'teacher',
        tid: teacher.tid,
        title: teacher.name,
        sub: teacher.college || '浙江大学',
        score: teacher.score,
      });
    }
    if (scope !== 'teacher') {
      for (const course of data.courses.slice(0, mixed ? preview : 12)) {
        list.push({
          kind: 'course',
          name: course.name,
          title: course.name,
          sub: `${course.teacherCount} 位老师${course.avgGpa != null ? ` · 均绩 ${course.avgGpa.toFixed(2)}` : ''}`,
        });
      }
    }
    for (const college of data.colleges) {
      list.push({ kind: 'college', name: college, title: college });
    }
    return list;
  }, [data, scope, ready, preview]);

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
    } else if (e.key === 'Enter' && flatItems[activeIdx]) {
      e.preventDefault();
      selectItem(flatItems[activeIdx]);
    }
  }

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          className="modal-backdrop command-backdrop"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.15 }}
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
            transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
            onClick={(e) => e.stopPropagation()}
            onKeyDown={handleKeyDown}
          >
            <div className="command-field">
              <Search size={18} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
              <input
                ref={inputRef}
                value={query}
                onChange={(e) => {
                  setQuery(e.target.value);
                  setActiveIdx(0);
                }}
                aria-label="输入搜索关键词"
                maxLength={60}
                placeholder={scopes.find((item) => item.id === scope)?.placeholder}
                style={{
                  flex: 1,
                  minWidth: 0,
                  border: 'none',
                  background: 'transparent',
                  fontSize: 16,
                  outline: 'none',
                }}
              />
              {query && (
                <button
                  type="button"
                  className="icon-btn"
                  style={{ width: 28, height: 28 }}
                  onClick={() => {
                    setQuery('');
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
                  {!ready || isFetching ? '正在检索…' : isError ? '检索失败，请稍后重试' : '没有匹配结果，试试其他关键词或搜索范围'}
                </p>
              )}

              {flatItems.map((item, idx) => {
                const prevKind = idx > 0 ? flatItems[idx - 1].kind : null;
                const showGroup = item.kind !== prevKind && (scope === 'all' || item.kind === 'college');
                const groupLabel = item.kind === 'teacher' ? '老师' : item.kind === 'course' ? '课程绩点' : '学院';
                return (
                  <div key={`${item.kind}-${item.title}-${idx}`} data-kind={item.kind}>
                    {showGroup && (
                      <div className="dropdown-group-label">
                        {groupLabel}
                      </div>
                    )}
                    <button
                      type="button"
                      className={`dropdown-item ${idx === activeIdx ? 'selected' : ''}`}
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
                        {'sub' in item && (
                          <div className="dropdown-item-sub">{item.sub}</div>
                        )}
                      </div>
                      {item.kind === 'teacher' ? (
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
              <button type="button" onClick={() => { onClose(); onOpenAdd('teacher'); }}>+ 收录老师</button>
              <button type="button" onClick={() => { onClose(); onOpenAdd('course'); }}>+ 新增课程</button>
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
