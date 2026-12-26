import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { CalendarDays, Clock, MapPin, Users } from 'lucide-react';
import { api } from '../lib/api';
import type { CourseSection, SectionTermOption } from '../lib/types';
import CustomSelect, { type SelectOption } from './CustomSelect';

export const ACTIVE_YEAR_PREFIX = '2026-2027';

export function isActiveTerm(term: string): boolean {
  return term.startsWith(ACTIVE_YEAR_PREFIX);
}

export function formatShortRecentBadge(recentTerms?: string[]): string {
  if (!recentTerms || recentTerms.length === 0) return '';
  const hasSpring = recentTerms.some((t) => t.includes('春夏'));
  const hasFall = recentTerms.some((t) => t.includes('秋冬'));
  if (hasSpring && hasFall) return '26-27开课';
  if (hasSpring) return '春夏开课';
  if (hasFall) return '秋冬开课';
  return '近期开课';
}

function compactTermTabLabel(termLabel: string): string {
  // "2026-2027 春夏" -> "26-27 春夏"
  const m = termLabel.match(/^20(\d{2})-20(\d{2})\s*(.+)$/);
  if (m) return `${m[1]}-${m[2]} ${m[3]}`;
  return termLabel;
}

/**
 * Turns verbose ZJU strings like "周一第3,4,5节;周二第9节;周三第1,2节"
 * into crisp scannable text: "周一 3–5节 · 周二 9节 · 周三 1–2节".
 */
function formatSchedule(raw?: string): string {
  if (!raw) return '';
  const parts = raw
    .split(/[;；]+/)
    .map((p) => p.trim())
    .filter(Boolean);
  const deduped: string[] = [];
  for (const part of parts) {
    const cleaned = part.replace(/第([\d,]+)节/g, (_, nums: string) => {
      const arr = nums
        .split(',')
        .map((n) => Number(n))
        .filter((n) => Number.isFinite(n));
      if (arr.length === 0) return `第${nums}节`;
      if (arr.length === 1) return ` ${arr[0]}节`;
      // Check contiguous ascending sequence (e.g. 3,4,5 -> 3–5)
      let contiguous = true;
      for (let i = 1; i < arr.length; i++) {
        if (arr[i] !== arr[i - 1] + 1) {
          contiguous = false;
          break;
        }
      }
      return contiguous ? ` ${arr[0]}–${arr[arr.length - 1]}节` : ` ${arr.join(',')}节`;
    });
    const normalized = cleaned.replace(/\s+/g, ' ').trim();
    if (normalized && !deduped.includes(normalized)) {
      deduped.push(normalized);
    }
  }
  return deduped.join(' · ');
}

/**
 * Deduplicates repeated classrooms like "紫金港东2-104;紫金港东2-104;紫金港东2-104"
 * into "紫金港东2-104".
 */
function formatLocation(raw?: string): string {
  if (!raw) return '';
  const parts = raw
    .split(/[;；]+/)
    .map((p) => p.trim())
    .filter(Boolean);
  const unique: string[] = [];
  for (const p of parts) {
    if (!unique.includes(p)) unique.push(p);
  }
  return unique.join(' / ');
}

/**
 * Compactly formats ZJU exam strings like "2027年06月17日(08:00-10:00)"
 * into "2027.06.17 08:00–10:00".
 */
function formatExamTime(raw?: string): string {
  if (!raw) return '';
  return raw
    .replace(/(\d{4})年(\d{2})月(\d{2})日\s*[（(]([^）)]+)[）)]/g, (_, y, m, d, t: string) => {
      return `${y}.${m}.${d} ${t.replace('-', '–')}`;
    })
    .replace(/(\d{4})年(\d{2})月(\d{2})日/g, '$1.$2.$3')
    .trim();
}

interface SectionListProps {
  mode: 'course' | 'teacher';
  entityKey: string;
  terms: SectionTermOption[];
  initialSections: CourseSection[];
  /** Optional title rendered inline with term switcher to avoid stacked double headers. */
  title?: string;
}

export default function SectionList({
  mode,
  entityKey,
  terms,
  initialSections,
  title,
}: SectionListProps) {
  const defaultTerm = terms[0]?.term || '';
  const [selectedTerm, setSelectedTerm] = useState(defaultTerm);
  const [campusFilter, setCampusFilter] = useState('');

  useEffect(() => {
    setSelectedTerm(terms[0]?.term || '');
    setCampusFilter('');
  }, [entityKey, defaultTerm]);

  const { activeTerms, olderTerms } = useMemo(() => {
    const active: SectionTermOption[] = [];
    const older: SectionTermOption[] = [];
    for (const t of terms) {
      if (isActiveTerm(t.term)) active.push(t);
      else older.push(t);
    }
    return { activeTerms: active, olderTerms: older };
  }, [terms]);

  const olderOptions: SelectOption[] = useMemo(
    () =>
      olderTerms.map((t) => ({
        value: t.term,
        label: t.termLabel,
        meta: `${t.count} 班`,
      })),
    [olderTerms]
  );

  const isViewingOlder = Boolean(selectedTerm && !isActiveTerm(selectedTerm));
  const needsFetch = Boolean(selectedTerm && selectedTerm !== defaultTerm);

  const { data: fetched, isFetching } = useQuery({
    queryKey: ['sections', mode, entityKey, selectedTerm],
    queryFn: ({ signal }) =>
      mode === 'course'
        ? api.getCourseSections(entityKey, selectedTerm, { signal })
        : api.getTeacherSections(entityKey, selectedTerm, { signal }),
    enabled: needsFetch,
    placeholderData: keepPreviousData,
    staleTime: 5 * 60 * 1000,
  });

  const sections = needsFetch ? fetched?.sections ?? initialSections : initialSections;

  const campuses = useMemo(() => {
    const set = new Set<string>();
    for (const s of sections) {
      if (s.campus) set.add(s.campus);
    }
    return Array.from(set);
  }, [sections]);

  const visible = useMemo(() => {
    if (!campusFilter) return sections;
    return sections.filter((s) => s.campus === campusFilter);
  }, [sections, campusFilter]);

  if (terms.length === 0) return null;

  const showTermSwitcher = activeTerms.length > 1 || olderTerms.length > 0;
  const singleTermLabel = terms.length === 1 ? terms[0].termLabel : '';

  return (
    <div className="section-schedule-wrap">
      {(title || showTermSwitcher || singleTermLabel) && (
        <div className={`section-header-bar ${title ? 'has-title' : 'no-title'}`}>
          {title && (
            <div className="section-header-left">
              <h2 className="section-title" style={{ fontSize: 15 }}>{title}</h2>
              {!showTermSwitcher && singleTermLabel && (
                <span className="section-single-term tabular">{singleTermLabel}</span>
              )}
            </div>
          )}

          {(showTermSwitcher || (!title && singleTermLabel)) && (
            <div className="section-header-right">
              {!showTermSwitcher && !title && singleTermLabel && (
                <span className="section-single-term tabular">{singleTermLabel}</span>
              )}

              {activeTerms.length > 1 && (
                <div className="section-term-tabs" role="tablist" aria-label="近期学期">
                  {activeTerms.map((t) => (
                    <button
                      key={t.term}
                      type="button"
                      role="tab"
                      aria-selected={selectedTerm === t.term}
                      className={`section-term-tab ${selectedTerm === t.term ? 'active' : ''}`}
                      onClick={() => {
                        setSelectedTerm(t.term);
                        setCampusFilter('');
                      }}
                    >
                      {compactTermTabLabel(t.termLabel)}
                    </button>
                  ))}
                </div>
              )}

              {activeTerms.length === 1 && olderTerms.length > 0 && (
                <button
                  type="button"
                  className={`section-term-chip ${selectedTerm === activeTerms[0].term ? 'active' : ''}`}
                  onClick={() => {
                    setSelectedTerm(activeTerms[0].term);
                    setCampusFilter('');
                  }}
                >
                  {compactTermTabLabel(activeTerms[0].termLabel)}
                </button>
              )}

              {activeTerms.length === 0 && (
                <span className="section-history-note">
                  本学年未开课 · 最近 {compactTermTabLabel(terms[0].termLabel)}
                </span>
              )}

              {olderTerms.length > 0 && (
                <CustomSelect
                  className="section-older-select"
                  value={isViewingOlder ? selectedTerm : ''}
                  options={olderOptions}
                  placeholder="更早学期"
                  searchPlaceholder="搜索学期，如 2024…"
                  ariaLabel="查看更早学期"
                  highlightWhenSet={true}
                  onChange={(val) => {
                    if (!val) return;
                    setSelectedTerm(val);
                    setCampusFilter('');
                  }}
                />
              )}
            </div>
          )}
        </div>
      )}

      {sections.length >= 4 && campuses.length > 1 && (
        <div className="section-campus-bar" role="group" aria-label="按校区筛选">
          <button
            type="button"
            className={`section-campus-pill ${campusFilter === '' ? 'active' : ''}`}
            onClick={() => setCampusFilter('')}
          >
            全部校区
          </button>
          {campuses.map((c) => (
            <button
              key={c}
              type="button"
              className={`section-campus-pill ${campusFilter === c ? 'active' : ''}`}
              onClick={() => setCampusFilter(c)}
            >
              {c}
            </button>
          ))}
        </div>
      )}

      {isViewingOlder && activeTerms.length > 0 && (
        <div className="section-history-banner">
          正在查看 {terms.find((t) => t.term === selectedTerm)?.termLabel || selectedTerm} 历史开课记录，仅供参考
        </div>
      )}

      <div className={`section-list ${isFetching ? 'is-loading' : ''}`}>
        {visible.map((sec) => {
          const scheduleText = formatSchedule(sec.schedule);
          const locationText = formatLocation(sec.location);
          const examText = formatExamTime(sec.examTime);
          const rightMeta: string[] = [];
          if (mode === 'teacher' && sec.credits != null) {
            rightMeta.push(`${sec.credits.toFixed(1)} 学分`);
          }
          if (sec.subTerm) rightMeta.push(sec.subTerm);
          if (sec.enrolled != null && sec.enrolled > 0) {
            rightMeta.push(`${sec.enrolled} 人`);
          }

          return (
            <div key={sec.xkkh} className="section-row">
              <div className="section-row-head">
                <div className="section-row-title">
                  {mode === 'course' ? (
                    <span className="section-teachers">
                      {sec.teacherNames.length > 0 ? (
                        sec.teacherNames.map((tName, idx) => {
                          const tid = sec.teacherTids?.[idx];
                          return (
                            <span key={`${tName}-${idx}`} className="section-teacher-item">
                              {idx > 0 && <span className="section-sep">/</span>}
                              {tid ? (
                                <Link to={`/teacher/${tid}`} className="section-entity-link">
                                  {tName}
                                </Link>
                              ) : (
                                <Link to={`/?q=${encodeURIComponent(tName)}`} className="section-entity-link">
                                  {tName}
                                </Link>
                              )}
                            </span>
                          );
                        })
                      ) : (
                        <span style={{ color: 'var(--ink-muted)' }}>待定</span>
                      )}
                    </span>
                  ) : (
                    <Link
                      to={`/course/${encodeURIComponent(sec.courseName || sec.courseCode || '')}`}
                      className="section-entity-link"
                    >
                      {sec.courseName}
                    </Link>
                  )}

                  {sec.courseCode && (
                    <span className="section-code tabular">{sec.courseCode}</span>
                  )}
                </div>

                {rightMeta.length > 0 && (
                  <span className="section-right-meta tabular">
                    {sec.enrolled != null && sec.enrolled > 0 && mode === 'course' && (
                      <Users size={11.5} style={{ marginRight: 2, verticalAlign: '-1px' }} />
                    )}
                    {rightMeta.join(' · ')}
                  </span>
                )}
              </div>

              {(scheduleText || locationText) && (
                <div className="section-row-details">
                  {scheduleText && (
                    <span className="section-detail-chip tabular">
                      <Clock size={12} />
                      {scheduleText}
                    </span>
                  )}
                  {locationText && (
                    <span className="section-detail-chip">
                      <MapPin size={12} />
                      {locationText}
                    </span>
                  )}
                </div>
              )}

              {(examText || (mode === 'course' && sec.majorTarget)) && (
                <div className="section-row-foot">
                  {examText && (
                    <span className="section-foot-item tabular">
                      <CalendarDays size={11.5} />
                      期末 {examText}
                    </span>
                  )}
                  {mode === 'course' && sec.majorTarget && (
                    <span className="section-major" title={sec.majorTarget}>
                      面向 {sec.majorTarget}
                    </span>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
