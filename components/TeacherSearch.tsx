'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import type { TeacherHit } from '@/lib/types';
import { apiError, isTeacherHit, readJson, replaceUrlParam } from '@/lib/apiClient';
import { clientCacheGet, clientCacheSet } from '@/lib/clientCache';
import TeacherCard from './TeacherCard';
import RecentQueries from './RecentQueries';

const DEBOUNCE_MS = 300;
const CACHE_TTL_MS = 2 * 60 * 1000;

export default function TeacherSearch({ initialQ = '' }: { initialQ?: string }) {
  const [q, setQ] = useState(initialQ);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [teachers, setTeachers] = useState<TeacherHit[] | null>(null);
  const [searched, setSearched] = useState('');

  const composingRef = useRef(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const requestRef = useRef<AbortController | null>(null);
  const seqRef = useRef(0);
  const inputRef = useRef<HTMLInputElement>(null);

  // 仅桌面自动聚焦: 移动端 autoFocus 会立刻弹键盘, 挡住 hero 和最近查询
  useEffect(() => {
    if (!initialQ && window.matchMedia('(pointer: fine)').matches) {
      inputRef.current?.focus();
    }
  }, [initialQ]);

  const runSearch = useCallback(async (kw: string) => {
    const key = `search:${kw}`;
    const cached = clientCacheGet<TeacherHit[]>(key);
    requestRef.current?.abort();
    const seq = ++seqRef.current;

    setLoading(true);
    setError(null);
    setSearched(kw);
    if (cached) {
      requestRef.current = null;
      setTeachers(cached);
      setLoading(false);
      return;
    }
    const controller = new AbortController();
    requestRef.current = controller;
    try {
      const res = await fetch('/api/search?q=' + encodeURIComponent(kw), { signal: controller.signal });
      const data = await readJson(res);
      if (!res.ok) throw new Error(apiError(data, '查询失败'));
      if (!Array.isArray(data.teachers) || !data.teachers.every(isTeacherHit)) {
        throw new Error('服务返回了无效的老师数据');
      }
      const list: TeacherHit[] = data.teachers;
      clientCacheSet(key, list, CACHE_TTL_MS);
      if (seq !== seqRef.current) return; // 已被更新的请求取代
      setTeachers(list);
      // 搜索词同步到 URL: 刷新不丢词, 结果可直接分享(仅替换历史, 不产生新记录)
      replaceUrlParam('q', kw);
    } catch (err) {
      if (seq !== seqRef.current) return;
      if (err instanceof DOMException && err.name === 'AbortError') return;
      // 失败时保持 teachers 为 null, 只显示错误——不要误显示"没有匹配的老师"
      setError(err instanceof Error ? err.message : '查询失败');
    } finally {
      if (seq === seqRef.current) {
        // 已被更晚的请求取代(或被卸载)时不要清掉它的控制器, 否则会误 abort 新请求
        if (requestRef.current === controller) requestRef.current = null;
        setLoading(false);
      }
    }
  }, []);

  // 支持从首页带 ?q= 直达(例如从课程绩点里点老师名), 或在会话内更换初始词
  useEffect(() => {
    const kw = initialQ.trim();
    if (kw) {
      setQ(initialQ);
      void runSearch(kw);
      return;
    }
    if (timerRef.current) clearTimeout(timerRef.current);
    requestRef.current?.abort();
    seqRef.current += 1;
    setQ('');
    setLoading(false);
    setError(null);
    setTeachers(null);
    setSearched('');
  }, [initialQ, runSearch]);

  useEffect(() => () => {
    if (timerRef.current) clearTimeout(timerRef.current);
    requestRef.current?.abort();
    seqRef.current += 1;
  }, []);

  function onInput(v: string) {
    setQ(v);
    if (timerRef.current) clearTimeout(timerRef.current);
    requestRef.current?.abort();
    seqRef.current += 1;
    setLoading(false);
    setTeachers(null);
    setSearched('');
    setError(null);
    const kw = v.trim();
    if (!kw) {
      return;
    }
    // 输入法组合期间不触发, 等 compositionend 再搜
    if (composingRef.current) return;
    timerRef.current = setTimeout(() => void runSearch(kw), DEBOUNCE_MS);
  }

  function doSearch(e?: React.FormEvent) {
    e?.preventDefault();
    if (composingRef.current) return;
    if (timerRef.current) clearTimeout(timerRef.current);
    const kw = q.trim();
    if (!kw) return;
    void runSearch(kw);
  }

  return (
    <>
      <form className="search-form" onSubmit={doSearch} role="search">
        <input
          type="search"
          value={q}
          onChange={(e) => onInput(e.target.value)}
          onCompositionStart={() => {
            composingRef.current = true;
            if (timerRef.current) clearTimeout(timerRef.current);
          }}
          onCompositionEnd={(e) => {
            composingRef.current = false;
            onInput((e.target as HTMLInputElement).value);
          }}
          placeholder="老师姓名或拼音, 如 陈建海 / chenjianhai"
          aria-label="搜索老师"
          enterKeyHint="search"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          ref={inputRef}
        />
        <button type="submit" disabled={loading || !q.trim()}>
          {loading ? '搜索中…' : '搜索'}
        </button>
      </form>

      {!q.trim() && !searched && <RecentQueries kind="teacher" />}

      {error && (
        <div className="comment-error">
          <div className="error-note">{error}</div>
          <button className="btn ghost" type="button" onClick={() => void runSearch(searched)}>
            重试
          </button>
        </div>
      )}

      {/* 首次搜索尚无结果时给骨架占位, 与详情页/评论区的加载观感保持一致 */}
      {loading && teachers === null && (
        <div className="results-skeleton" aria-hidden="true">
          {[0, 1, 2].map((i) => (
            <div className="teacher-card" key={i}>
              <div>
                <div className="skeleton" style={{ width: 96, height: 20 }} />
                <div className="skeleton" style={{ width: 140, height: 14, marginTop: 8 }} />
              </div>
              <div className="skeleton" style={{ width: 56, height: 30, borderRadius: 8 }} />
            </div>
          ))}
        </div>
      )}

      {teachers !== null && (
        <>
          <p className="results-count">
            找到 {teachers.length} 位「{searched}」
          </p>
          {teachers.length > 0 ? (
            <ul className="teacher-list">
              {teachers.map((t, i) => (
                <li key={t.tid} style={{ animationDelay: `${Math.min(i * 30, 240)}ms` }}>
                  <TeacherCard teacher={t} index={i} />
                </li>
              ))}
            </ul>
          ) : (
            <p className="results-count">没有匹配的老师</p>
          )}
        </>
      )}
    </>
  );
}
