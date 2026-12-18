import { ApiError } from './api';

export interface DailyStat {
  date: string;
  queries: number;
  searches: number;
  teacherViews: number;
  courseViews: number;
  uv: number;
}

export interface HotStatItem {
  key: string;
  label: string;
  count: number;
}

export interface AdminOverviewPayload {
  overview: {
    today: {
      queries: number;
      searches: number;
      teacherViews: number;
      courseViews: number;
      uv: number;
      visits: number;
      newComments: number;
      newRatings: number;
      newSubmissions: number;
    };
    totals: {
      teachers: number;
      localTeachers: number;
      courses: number;
      comments: number;
      localComments: number;
      ratings: number;
      visits: number;
      queries: number;
      pendingSubmissions: number;
      reportedComments: number;
      hiddenComments: number;
      activeAnnouncements: number;
    };
    crawl: {
      teachersDone: number;
      teachersNotFound: number;
      coursesDone: number;
      lastUpdated?: string;
    };
    dailyTrend: DailyStat[];
    hotTeachersToday: HotStatItem[];
    hotTeachers7d: HotStatItem[];
    hotSearches7d: HotStatItem[];
    hotCourses7d: HotStatItem[];
  };
  system: {
    uptimeSec: number;
    zjuWriteOnly: boolean;
    turnstileEnabled: boolean;
    redisEnabled: boolean;
    readLimitPM: number;
    writeLimitPM: number;
    upstreamSync: boolean;
  };
}

export interface AdminSubmission {
  id: number;
  kind: 'teacher' | 'course' | 'gpa' | 'profile';
  status: 'pending' | 'approved' | 'rejected';
  targetTid?: number;
  targetLabel: string;
  payload: Record<string, unknown>;
  submitterIp: string;
  reviewNote: string;
  reviewedAt?: string;
  createdAt: string;
}

export interface AdminTeacherRow {
  tid: string;
  name: string;
  college: string;
  title: string;
  department: string;
  email: string;
  office: string;
  researchAreas: string;
  bio: string;
  source: string;
  score: string;
  ratingCount: number;
  commentCount: number;
  createdAt: string;
}

export interface AdminCommentRow {
  id: number;
  tid: string;
  teacherName: string;
  source: string;
  courseName: string;
  content: string;
  status: 'visible' | 'hidden';
  reportCount: number;
  netVotes: number;
  createdAt: string;
}

export interface AdminCourseRow {
  id: number;
  name: string;
  code: string;
  college: string;
  source: string;
  teacherCount: number;
  avgGpa?: number;
}

export interface AdminAnnouncementRow {
  id: number;
  level: 'info' | 'update' | 'notice';
  title: string;
  body: string;
  linkUrl: string;
  pinned: boolean;
  active: boolean;
  createdAt: string;
}

async function opsReq<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set('Accept', 'application/json');
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const res = await fetch(path, { ...init, headers, credentials: 'same-origin' });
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
    throw new ApiError(
      typeof data.error === 'string' ? data.error : `请求失败 (${res.status})`,
      res.status,
      typeof data.code === 'string' ? data.code : 'ops_error'
    );
  }
  return data as T;
}

export const adminApi = {
  me: () => opsReq<{ authenticated: boolean }>('/api/_ops/me'),
  login: (password: string) =>
    opsReq<{ authenticated: boolean }>('/api/_ops/login', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),
  logout: () => opsReq<{ ok: boolean }>('/api/_ops/logout', { method: 'POST' }),
  overview: () => opsReq<AdminOverviewPayload>('/api/_ops/overview'),
  flushCache: () => opsReq<{ ok: boolean }>('/api/_ops/cache/flush', { method: 'POST' }),

  listSubmissions: (status = 'pending', limit = 50, offset = 0) =>
    opsReq<{ submissions: AdminSubmission[]; total: number }>(
      `/api/_ops/submissions?status=${encodeURIComponent(status)}&limit=${limit}&offset=${offset}`
    ),
  approveSubmission: (id: number, reviewNote = '') =>
    opsReq<{ ok: boolean }>(`/api/_ops/submissions/${id}/approve`, {
      method: 'POST',
      body: JSON.stringify({ reviewNote }),
    }),
  rejectSubmission: (id: number, reviewNote = '') =>
    opsReq<{ ok: boolean }>(`/api/_ops/submissions/${id}/reject`, {
      method: 'POST',
      body: JSON.stringify({ reviewNote }),
    }),

  listTeachers: (q = '', source = 'all', limit = 30, offset = 0) =>
    opsReq<{ teachers: AdminTeacherRow[]; total: number }>(
      `/api/_ops/teachers?q=${encodeURIComponent(q)}&source=${encodeURIComponent(source)}&limit=${limit}&offset=${offset}`
    ),
  createTeacher: (payload: {
    name: string;
    college: string;
    title?: string;
    department?: string;
    email?: string;
    office?: string;
    researchAreas?: string;
    bio?: string;
    courses?: string[];
  }) =>
    opsReq<{ teacher: unknown; existed: boolean }>('/api/_ops/teachers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateTeacher: (
    tid: string,
    payload: {
      name: string;
      college: string;
      title: string;
      department: string;
      email: string;
      office: string;
      researchAreas: string;
      bio: string;
    }
  ) =>
    opsReq<{ ok: boolean }>(`/api/_ops/teachers/${encodeURIComponent(tid)}`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteTeacher: (tid: string) =>
    opsReq<{ ok: boolean }>(`/api/_ops/teachers/${encodeURIComponent(tid)}`, {
      method: 'DELETE',
    }),

  listComments: (filter = 'reported', q = '', limit = 30, offset = 0) =>
    opsReq<{ comments: AdminCommentRow[]; total: number }>(
      `/api/_ops/comments?filter=${encodeURIComponent(filter)}&q=${encodeURIComponent(q)}&limit=${limit}&offset=${offset}`
    ),
  setCommentStatus: (id: number, status: 'visible' | 'hidden', clearReports = false) =>
    opsReq<{ ok: boolean }>(`/api/_ops/comments/${id}/status`, {
      method: 'POST',
      body: JSON.stringify({ status, clearReports }),
    }),
  deleteComment: (id: number) =>
    opsReq<{ ok: boolean }>(`/api/_ops/comments/${id}`, { method: 'DELETE' }),

  listCourses: (q = '', limit = 40, offset = 0) =>
    opsReq<{ courses: AdminCourseRow[]; total: number }>(
      `/api/_ops/courses?q=${encodeURIComponent(q)}&limit=${limit}&offset=${offset}`
    ),
  createCourse: (payload: {
    name: string;
    code?: string;
    college?: string;
    teacherName?: string;
    gpa?: number;
  }) =>
    opsReq<{ course: unknown }>('/api/_ops/courses', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteCourse: (id: number) =>
    opsReq<{ ok: boolean }>(`/api/_ops/courses/${id}`, { method: 'DELETE' }),

  listAnnouncements: () =>
    opsReq<{ announcements: AdminAnnouncementRow[] }>('/api/_ops/announcements'),
  createAnnouncement: (payload: {
    level: 'info' | 'update' | 'notice';
    title: string;
    body: string;
    linkUrl: string;
    pinned: boolean;
    active: boolean;
  }) =>
    opsReq<{ announcement: AdminAnnouncementRow }>('/api/_ops/announcements', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAnnouncement: (
    id: number,
    payload: {
      level: 'info' | 'update' | 'notice';
      title: string;
      body: string;
      linkUrl: string;
      pinned: boolean;
      active: boolean;
    }
  ) =>
    opsReq<{ ok: boolean }>(`/api/_ops/announcements/${id}`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteAnnouncement: (id: number) =>
    opsReq<{ ok: boolean }>(`/api/_ops/announcements/${id}`, { method: 'DELETE' }),
};
