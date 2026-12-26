import type {
  Announcement,
  CommentPage,
  CommentItem,
  CommentSort,
  CourseDetailResult,
  CourseListResult,
  DiscoverResult,
  RecentQueries,
  SectionsPage,
  SiteConfig,
  SuggestResult,
  TeacherBreakdown,
  TeacherDetail,
  TeacherHit,
  TeacherListResult,
} from './types';
import { clearChannelTicket, sealEnvelope } from './secureChannel';
import { ApiError } from './errors';

export { ApiError, describeError, isNotFound } from './errors';

const FP_KEY = 'chalaoshi_client_fp_v2';
const READ_TIMEOUT_MS = 15_000;
const WRITE_TIMEOUT_MS = 25_000;

let memoryFingerprint: string | null = null;

function randomHex(bytes: number): string {
  const buf = new Uint8Array(bytes);
  crypto.getRandomValues(buf);
  return Array.from(buf, (b) => b.toString(16).padStart(2, '0')).join('');
}

export function getClientFingerprint(): string {
  try {
    const existing = localStorage.getItem(FP_KEY);
    if (existing && existing.length >= 16) return existing;
    const hex = randomHex(16);
    localStorage.setItem(FP_KEY, hex);
    return hex;
  } catch {
    // Storage blocked (private mode / disabled cookies): keep one stable id per tab instead of a shared constant.
    memoryFingerprint ??= randomHex(16);
    return memoryFingerprint;
  }
}

function statusMessage(status: number): string {
  if (status === 400) return '请求参数有误';
  if (status === 403) return '暂无权限执行此操作';
  if (status === 404) return '请求的内容不存在';
  if (status === 408) return '请求超时，请稍后重试';
  if (status === 413) return '提交内容过长';
  if (status === 429) return '请求过于频繁，请稍后再试';
  if (status === 502 || status === 503 || status === 504) return '服务暂时不可用，请稍后重试';
  if (status >= 500) return '服务器开小差了，请稍后重试';
  return `请求失败（${status}）`;
}

function parseRetryAfter(header: string | null): number | undefined {
  if (!header) return undefined;
  const secs = Number(header);
  if (Number.isFinite(secs) && secs >= 0) return Math.ceil(secs);
  const at = Date.parse(header);
  return Number.isFinite(at) ? Math.max(0, Math.ceil((at - Date.now()) / 1000)) : undefined;
}

type RequestOptions = RequestInit & { timeoutMs?: number };
export type ReadOptions = { signal?: AbortSignal };

/**
 * JSON fetch with a hard timeout, caller cancellation (TanStack Query passes `signal`),
 * stable ApiError codes for network/timeout failures and no raw HTML leaking into the UI.
 */
async function request<T>(path: string, init: RequestOptions = {}): Promise<T> {
  const { timeoutMs = READ_TIMEOUT_MS, signal: outer, ...rest } = init;
  const headers = new Headers(rest.headers);
  headers.set('Accept', 'application/json');
  headers.set('X-Client-FP', getClientFingerprint());
  if (rest.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  const controller = new AbortController();
  let timedOut = false;
  const timer = window.setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, timeoutMs);
  const forwardAbort = () => controller.abort(outer?.reason);
  if (outer) {
    if (outer.aborted) forwardAbort();
    else outer.addEventListener('abort', forwardAbort, { once: true });
  }

  let res: Response;
  let text: string;
  try {
    res = await fetch(path, { ...rest, headers, signal: controller.signal });
    text = await res.text();
  } catch (err) {
    if (outer?.aborted) throw err; // cancelled by the caller: let TanStack Query swallow it
    if (timedOut) throw new ApiError('请求超时，请稍后重试', 0, 'timeout');
    throw new ApiError('网络连接异常，请检查网络后重试', 0, 'network_error');
  } finally {
    window.clearTimeout(timer);
    outer?.removeEventListener('abort', forwardAbort);
  }

  let data: unknown = undefined;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = undefined;
    }
  }
  const obj = data !== null && typeof data === 'object' ? (data as Record<string, unknown>) : null;

  if (!res.ok) {
    const msg = typeof obj?.error === 'string' && obj.error.trim() ? obj.error : statusMessage(res.status);
    const code = typeof obj?.code === 'string' ? obj.code : 'http_error';
    const retryAfter =
      typeof obj?.retryAfter === 'number' ? obj.retryAfter : parseRetryAfter(res.headers.get('Retry-After'));
    throw new ApiError(msg, res.status, code, retryAfter);
  }
  if (!text) return {} as T;
  if (obj === null) {
    // e.g. a captive portal or proxy answering with an HTML page and status 200
    throw new ApiError('服务器返回了无法识别的数据，请稍后重试', res.status, 'bad_response');
  }
  return obj as T;
}

// ---------------------------------------------------------------------------
// Response normalizers: never let a missing/null list crash a page.
// ---------------------------------------------------------------------------

function arr<T>(value: readonly T[] | null | undefined): T[] {
  return Array.isArray(value) ? (value as T[]) : [];
}

const EMPTY_BREAKDOWN: TeacherBreakdown = {
  upstreamScore: null,
  upstreamRatingCount: 0,
  upstreamRollCallRate: null,
  upstreamCommentCount: 0,
  localScore: null,
  localRatingCount: 0,
  localRollCallYes: 0,
  localRollCallNo: 0,
  localCommentCount: 0,
};

export function normalizeTeacher(t: TeacherDetail): TeacherDetail {
  return {
    ...t,
    tid: String(t.tid ?? ''),
    name: t.name ?? '',
    college: t.college ?? '',
    score: t.score || 'N/A',
    rollCallRate: t.rollCallRate || '数据不足',
    ratingCount: t.ratingCount ?? 0,
    commentCount: t.commentCount ?? 0,
    courses: arr(t.courses),
    sectionTerms: arr(t.sectionTerms),
    totalSections: t.totalSections ?? 0,
    sections: arr(t.sections),
    scoreDistribution: arr(t.scoreDistribution),
    topTags: arr(t.topTags),
    breakdown: { ...EMPTY_BREAKDOWN, ...(t.breakdown ?? {}) },
  };
}

function normalizeComment(c: CommentItem): CommentItem {
  return { ...c, tags: arr(c.tags), viewerVote: c.viewerVote ?? 0, netVotes: c.netVotes ?? 0 };
}

export function normalizeCommentPage(p: CommentPage): CommentPage {
  return { ...p, total: p.total ?? 0, comments: arr(p.comments).map(normalizeComment) };
}

function normalizeTeacherHits(list: TeacherHit[] | null | undefined): TeacherHit[] {
  return arr(list).map((t) => ({ ...t, tid: String(t.tid ?? ''), score: t.score || 'N/A' }));
}

export function normalizeDiscover(d: DiscoverResult): DiscoverResult {
  return {
    ...d,
    topRated: normalizeTeacherHits(d.topRated),
    mostCommented: normalizeTeacherHits(d.mostCommented),
    recentActive: normalizeTeacherHits(d.recentActive),
    hotCourses: arr(d.hotCourses),
    colleges: arr(d.colleges),
    stats: d.stats ?? { teachers: 0, courses: 0, comments: 0, ratings: 0, visits: 0, queries: 0 },
  };
}

export function normalizeRecent(r: RecentQueries): RecentQueries {
  return { teachers: arr(r.teachers), courses: arr(r.courses) };
}

function normalizeSuggest(s: SuggestResult): SuggestResult {
  return { teachers: normalizeTeacherHits(s.teachers), courses: arr(s.courses), colleges: arr(s.colleges) };
}

export function normalizeCourseList(l: CourseListResult): CourseListResult {
  const courses = arr(l.courses);
  return {
    query: l.query ?? '',
    courses,
    total: typeof l.total === 'number' ? l.total : courses.length,
    hasMore: Boolean(l.hasMore),
    limit: l.limit,
    offset: l.offset,
  };
}

export function normalizeCourseDetail(d: CourseDetailResult): CourseDetailResult {
  return {
    ...d,
    course: d.course ?? '',
    codes: arr(d.codes),
    certTypes: arr(d.certTypes),
    programTags: arr(d.programTags),
    termsOffered: arr(d.termsOffered),
    offerings: arr(d.offerings),
    sectionTerms: arr(d.sectionTerms),
    totalSections: d.totalSections ?? 0,
    sections: arr(d.sections),
    variants: arr(d.variants),
    rows: arr(d.rows),
  };
}

// ---------------------------------------------------------------------------

/** Sends all community writes through the opaque AES-256-GCM encrypted internal channel. */
async function dispatchSecure<T>(op: string, payload: unknown): Promise<T> {
  const fp = getClientFingerprint();
  const attempt = async (forceRefresh: boolean) => {
    const sealed = await sealEnvelope(op, payload, fp, forceRefresh);
    return request<T>('/api/_i/dispatch', {
      method: 'POST',
      body: JSON.stringify(sealed),
      timeoutMs: WRITE_TIMEOUT_MS,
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

function qs(params: Record<string, string | number | undefined | null>): string {
  const sp = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '' || value === 0) continue;
    sp.set(key, String(value));
  }
  return sp.toString();
}

export const api = {
  getConfig: (opts?: ReadOptions) =>
    request<SiteConfig>('/api/v2/config', { cache: 'no-store', signal: opts?.signal }),

  getAnnouncements: async (opts?: ReadOptions) => {
    const res = await request<{ announcements: Announcement[] }>('/api/v2/announcements', { signal: opts?.signal });
    return { announcements: arr(res.announcements) };
  },

  getDiscover: async (opts?: ReadOptions) =>
    normalizeDiscover(await request<DiscoverResult>('/api/v2/discover', { signal: opts?.signal })),

  getRecent: async (opts?: ReadOptions) =>
    normalizeRecent(await request<RecentQueries>('/api/recent', { signal: opts?.signal })),

  suggest: async (
    params: { q?: string; college?: string; sort?: string; minScore?: number; limit?: number },
    opts?: ReadOptions
  ) =>
    normalizeSuggest(
      await request<SuggestResult>(`/api/v2/suggest?${qs(params)}`, { signal: opts?.signal })
    ),

  listTeachers: async (
    params: { q?: string; college?: string; sort?: string; minScore?: number; limit?: number; offset?: number },
    opts?: ReadOptions
  ): Promise<TeacherListResult> => {
    const res = await request<TeacherListResult>(
      `/api/v2/teachers?${qs(params)}`,
      { signal: opts?.signal }
    );
    const teachers = normalizeTeacherHits(res.teachers);
    const limit = res.limit ?? params.limit ?? 24;
    const offset = res.offset ?? params.offset ?? 0;
    const total = typeof res.total === 'number' ? res.total : offset + teachers.length;
    const hasMore = typeof res.hasMore === 'boolean' ? res.hasMore : offset + teachers.length < total;
    return {
      ...res,
      teachers,
      courses: arr(res.courses),
      total,
      hasMore,
      limit,
      offset,
    };
  },

  getTeacher: async (tid: string, opts?: ReadOptions) =>
    normalizeTeacher(
      await request<TeacherDetail>(`/api/v2/teachers/${encodeURIComponent(tid)}`, { signal: opts?.signal })
    ),

  getComments: async (
    tid: string,
    params: {
      sort?: CommentSort;
      source?: 'all' | 'local' | 'upstream';
      course?: string;
      q?: string;
      tag?: string;
      limit?: number;
      offset?: number;
    },
    opts?: ReadOptions
  ) => {
    const sp = new URLSearchParams();
    if (params.sort) sp.set('sort', params.sort);
    if (params.source && params.source !== 'all') sp.set('source', params.source);
    if (params.course) sp.set('course', params.course);
    if (params.q) sp.set('q', params.q);
    if (params.tag) sp.set('tag', params.tag);
    sp.set('limit', String(params.limit ?? 20));
    sp.set('offset', String(params.offset ?? 0));
    return normalizeCommentPage(
      await request<CommentPage>(`/api/v2/teachers/${encodeURIComponent(tid)}/comments?${sp.toString()}`, {
        signal: opts?.signal,
      })
    );
  },

  listCourses: async (q = '', limit = 30, opts?: ReadOptions) => {
    const sp = new URLSearchParams();
    if (q) sp.set('q', q);
    sp.set('limit', String(limit));
    return normalizeCourseList(
      await request<CourseListResult>(`/api/v2/courses?${sp.toString()}`, { signal: opts?.signal })
    );
  },

  listCoursesFiltered: async (
    params: {
      q?: string;
      category?: string;
      group?: string;
      badge?: string;
      cert?: string;
      tag?: string;
      college?: string;
      hasGpa?: boolean;
      limit?: number;
      offset?: number;
    },
    opts?: ReadOptions
  ) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.category) sp.set('category', params.category);
    if (params.group) sp.set('group', params.group);
    if (params.badge) sp.set('badge', params.badge);
    if (params.cert) sp.set('cert', params.cert);
    if (params.tag) sp.set('tag', params.tag);
    if (params.college) sp.set('college', params.college);
    if (params.hasGpa) sp.set('hasGpa', '1');
    if (params.limit) sp.set('limit', String(params.limit));
    if (params.offset) sp.set('offset', String(params.offset));
    return normalizeCourseList(
      await request<CourseListResult>(`/api/v2/courses?${sp.toString()}`, { signal: opts?.signal })
    );
  },

  getCourseDetail: async (name: string, opts?: ReadOptions) =>
    normalizeCourseDetail(
      await request<CourseDetailResult>(`/api/v2/courses/${encodeURIComponent(name)}`, { signal: opts?.signal })
    ),

  getCourseSections: async (name: string, term = '', opts?: ReadOptions): Promise<SectionsPage> => {
    const sp = new URLSearchParams();
    if (term) sp.set('term', term);
    const res = await request<SectionsPage>(
      `/api/v2/courses/${encodeURIComponent(name)}/sections${sp.toString() ? `?${sp.toString()}` : ''}`,
      { signal: opts?.signal }
    );
    return {
      term: res.term ?? term,
      terms: arr(res.terms),
      total: res.total ?? 0,
      sections: arr(res.sections),
    };
  },

  getTeacherSections: async (tid: string, term = '', opts?: ReadOptions): Promise<SectionsPage> => {
    const sp = new URLSearchParams();
    if (term) sp.set('term', term);
    const res = await request<SectionsPage>(
      `/api/v2/teachers/${encodeURIComponent(tid)}/sections${sp.toString() ? `?${sp.toString()}` : ''}`,
      { signal: opts?.signal }
    );
    return {
      term: res.term ?? term,
      terms: arr(res.terms),
      total: res.total ?? 0,
      sections: arr(res.sections),
    };
  },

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

  rateTeacher: async (tid: string, payload: { score?: number; rollCall?: -1 | 0 | 1; turnstileToken?: string }) =>
    normalizeTeacher(await dispatchSecure<TeacherDetail>('t.rate', { tid, ...payload })),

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

  createComment: async (
    tid: string,
    payload: {
      courseName?: string;
      content: string;
      tags?: string[];
      score?: number;
      rollCall?: number;
      turnstileToken?: string;
    }
  ) => {
    const res = await dispatchSecure<{ comment: CommentItem; teacher?: TeacherDetail }>('m.add', { tid, ...payload });
    return { ...res, teacher: res.teacher ? normalizeTeacher(res.teacher) : undefined };
  },

  voteComment: (id: number, vote: -1 | 0 | 1) =>
    dispatchSecure<{ id: number; likes: number; dislikes: number; netVotes: number; viewerVote: number }>(
      'm.vote',
      { id, vote }
    ),

  reportComment: (id: number) => dispatchSecure<{ ok: boolean }>('m.rep', { id }),
};
