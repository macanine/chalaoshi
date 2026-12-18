import type {
  Announcement,
  CommentItem,
  CommentSort,
  CourseHit,
  CourseTeacherRow,
  DiscoverResult,
  RecentQueries,
  SiteConfig,
  SuggestResult,
  TeacherDetail,
  TeacherHit,
} from './types';
import { clearChannelTicket, sealEnvelope } from './secureChannel';

const FP_KEY = 'chalaoshi_client_fp_v2';

export function getClientFingerprint(): string {
  try {
    const existing = localStorage.getItem(FP_KEY);
    if (existing && existing.length >= 16) return existing;
    const bytes = new Uint8Array(16);
    crypto.getRandomValues(bytes);
    const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
    localStorage.setItem(FP_KEY, hex);
    return hex;
  } catch {
    return 'anon-session-fallback';
  }
}

export class ApiError extends Error {
  status: number;
  code: string;
  retryAfter?: number;

  constructor(message: string, status: number, code = 'error', retryAfter?: number) {
    super(message);
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set('Accept', 'application/json');
  headers.set('X-Client-FP', getClientFingerprint());
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  const res = await fetch(path, { ...init, headers });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const msg = typeof data.error === 'string' ? data.error : `请求失败 (${res.status})`;
    const code = typeof data.code === 'string' ? data.code : 'http_error';
    const retryAfter = typeof data.retryAfter === 'number' ? data.retryAfter : undefined;
    throw new ApiError(msg, res.status, code, retryAfter);
  }
  return data as T;
}

/** Sends all community writes through the opaque AES-256-GCM encrypted internal channel. */
async function dispatchSecure<T>(op: string, payload: unknown): Promise<T> {
  const fp = getClientFingerprint();
  const attempt = async (forceRefresh: boolean) => {
    const sealed = await sealEnvelope(op, payload, fp, forceRefresh);
    return request<T>('/api/_i/dispatch', {
      method: 'POST',
      body: JSON.stringify(sealed),
    });
  };

  try {
    return await attempt(false);
  } catch (err) {
    // Auto-retry once if the short-lived session ticket expired
    if (err instanceof ApiError && err.code === 'invalid_envelope') {
      clearChannelTicket();
      return await attempt(true);
    }
    throw err;
  }
}

export const api = {
  getConfig: () => request<SiteConfig>('/api/v2/config', { cache: 'no-store' }),
  getAnnouncements: () => request<{ announcements: Announcement[] }>('/api/v2/announcements'),
  getDiscover: () => request<DiscoverResult>('/api/v2/discover'),
  getRecent: () => request<RecentQueries>('/api/recent'),

  suggest: (params: { q?: string; college?: string; sort?: string; minScore?: number; limit?: number }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.college) sp.set('college', params.college);
    if (params.sort) sp.set('sort', params.sort);
    if (params.minScore) sp.set('minScore', String(params.minScore));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<SuggestResult>(`/api/v2/suggest?${sp.toString()}`);
  },

  listTeachers: (params: {
    q?: string;
    college?: string;
    sort?: string;
    minScore?: number;
    limit?: number;
    offset?: number;
  }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.college) sp.set('college', params.college);
    if (params.sort) sp.set('sort', params.sort);
    if (params.minScore) sp.set('minScore', String(params.minScore));
    if (params.limit) sp.set('limit', String(params.limit));
    if (params.offset) sp.set('offset', String(params.offset));
    return request<{ teachers: TeacherHit[]; limit: number; offset: number }>(
      `/api/v2/teachers?${sp.toString()}`
    );
  },

  getTeacher: (tid: string) => request<TeacherDetail>(`/api/v2/teachers/${encodeURIComponent(tid)}`),

  getComments: (
    tid: string,
    params: {
      sort?: CommentSort;
      source?: 'all' | 'local' | 'upstream';
      course?: string;
      q?: string;
      tag?: string;
      limit?: number;
      offset?: number;
    }
  ) => {
    const sp = new URLSearchParams();
    if (params.sort) sp.set('sort', params.sort);
    if (params.source && params.source !== 'all') sp.set('source', params.source);
    if (params.course) sp.set('course', params.course);
    if (params.q) sp.set('q', params.q);
    if (params.tag) sp.set('tag', params.tag);
    sp.set('limit', String(params.limit ?? 20));
    sp.set('offset', String(params.offset ?? 0));
    return request<{
      tid: string;
      sort: CommentSort;
      total: number;
      offset: number;
      limit: number;
      comments: CommentItem[];
    }>(`/api/v2/teachers/${encodeURIComponent(tid)}/comments?${sp.toString()}`);
  },

  listCourses: (q = '', limit = 30) => {
    const sp = new URLSearchParams();
    if (q) sp.set('q', q);
    sp.set('limit', String(limit));
    return request<{ query: string; courses: CourseHit[] }>(`/api/v2/courses?${sp.toString()}`);
  },

  getCourseDetail: (name: string) =>
    request<{ course: string; rows: CourseTeacherRow[] }>(
      `/api/v2/courses/${encodeURIComponent(name)}`
    ),

  // --- Encrypted Internal Write Operations ---

  createTeacher: (payload: {
    name: string;
    college: string;
    title?: string;
    department?: string;
    email?: string;
    office?: string;
    researchAreas?: string;
    bio?: string;
    courseName?: string;
    courses?: string[];
    turnstileToken?: string;
  }) => dispatchSecure<{ queued: boolean; submissionId: number; message: string }>('t.add', payload),

  updateTeacherProfile: (
    tid: string,
    payload: {
      college?: string;
      title?: string;
      department?: string;
      email?: string;
      office?: string;
      researchAreas?: string;
      bio?: string;
      turnstileToken?: string;
    }
  ) => dispatchSecure<{ queued: boolean; submissionId: number; message: string }>('t.prof', { tid, ...payload }),

  rateTeacher: (
    tid: string,
    payload: { score?: number; rollCall?: number; turnstileToken?: string }
  ) => dispatchSecure<TeacherDetail>('t.rate', { tid, ...payload }),

  createCourse: (payload: {
    name: string;
    code?: string;
    college?: string;
    teacherTid?: string;
    teacherName?: string;
    gpa?: number;
    turnstileToken?: string;
  }) => dispatchSecure<{ queued: boolean; submissionId: number; message: string }>('c.add', payload),

  reportGPA: (payload: {
    courseName: string;
    teacherName: string;
    teacherTid?: string;
    gpa: number;
    turnstileToken?: string;
  }) => dispatchSecure<{ queued: boolean; submissionId: number; message: string }>('c.gpa', payload),

  createComment: (
    tid: string,
    payload: {
      courseName?: string;
      content: string;
      tags?: string[];
      score?: number;
      rollCall?: number;
      turnstileToken?: string;
    }
  ) => dispatchSecure<{ comment: CommentItem; teacher: TeacherDetail }>('m.add', { tid, ...payload }),

  voteComment: (id: number, vote: -1 | 0 | 1) =>
    dispatchSecure<{ id: number; likes: number; dislikes: number; netVotes: number; viewerVote: number }>(
      'm.vote',
      { id, vote }
    ),

  reportComment: (id: number) => dispatchSecure<{ ok: boolean }>('m.rep', { id }),
};
