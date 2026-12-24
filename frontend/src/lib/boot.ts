import type { QueryClient } from '@tanstack/react-query';
import {
  api,
  normalizeCommentPage,
  normalizeCourseDetail,
  normalizeCourseList,
  normalizeDiscover,
  normalizeRecent,
  normalizeTeacher,
} from './api';
import { TeacherDetailPage } from './routes';
import type {
  CommentPage,
  CourseDetailResult,
  CourseListResult,
  DiscoverResult,
  RecentQueries,
  TeacherDetail,
} from './types';

export interface BootPayload {
  discover?: DiscoverResult;
  recent?: RecentQueries;
  teacher?: TeacherDetail;
  comments?: CommentPage;
  course?: CourseDetailResult;
  courseList?: CourseListResult;
  servedAt?: number;
}

export function readBoot(): BootPayload | null {
  const node = document.getElementById('chalaoshi-boot');
  if (!node?.textContent) return null;
  try {
    const parsed = JSON.parse(node.textContent);
    return parsed && typeof parsed === 'object' ? (parsed as BootPayload) : null;
  } catch {
    return null;
  }
}

/** Boot data is best-effort: a malformed section must never stop the app from mounting. */
function seed(write: () => void) {
  try {
    write();
  } catch {
    // ignore; the page falls back to a normal fetch
  }
}

export function applyBootData(qc: QueryClient, boot: BootPayload | null) {
  if (!boot) return;
  const now = Date.now();
  const servedAt =
    typeof boot.servedAt === 'number' && Number.isFinite(boot.servedAt) && boot.servedAt > 0
      ? Math.min(boot.servedAt, now)
      : now;
  // Viewer-independent data is fresh as of when the server rendered it, so mounting does not refetch it.
  const shared = { updatedAt: servedAt };
  // Teacher and comments lack the viewer's own rating / votes: age them so the page refetches on mount.
  const viewerSpecific = { updatedAt: Math.max(0, servedAt - 120_000) };

  if (boot.discover) seed(() => qc.setQueryData(['discover'], normalizeDiscover(boot.discover!), shared));
  if (boot.recent) seed(() => qc.setQueryData(['recent'], normalizeRecent(boot.recent!), shared));
  if (boot.courseList) {
    seed(() => qc.setQueryData(['courses-list', ''], normalizeCourseList(boot.courseList!), shared));
  }
  if (boot.course?.course) {
    seed(() => {
      const normalized = normalizeCourseDetail(boot.course!);
      qc.setQueryData(['course', normalized.course], normalized, shared);
      // Also seed under the raw URL path segment when a user opens an unnormalized course URL (e.g. halfwidth parens).
      if (typeof location !== 'undefined' && location.pathname.startsWith('/course/')) {
        try {
          const urlCourse = decodeURIComponent(location.pathname.slice('/course/'.length)).trim();
          if (urlCourse && urlCourse !== normalized.course) {
            qc.setQueryData(['course', urlCourse], normalized, shared);
          }
        } catch {
          // ignore malformed percent-encoding
        }
      }
    });
  }
  if (boot.teacher?.tid) {
    seed(() => {
      const teacher = normalizeTeacher(boot.teacher!);
      qc.setQueryData(['teacher', teacher.tid], teacher, viewerSpecific);
    });
  }
  if (boot.comments?.tid) {
    seed(() => {
      const page = normalizeCommentPage(boot.comments!);
      qc.setQueryData(['comments', String(page.tid), 'time', 1, 'all', '', '', ''], page, viewerSpecific);
    });
  }
}

export function prefetchTeacherPage(qc: QueryClient, tid: string) {
  TeacherDetailPage.preload();
  void qc.prefetchQuery({
    queryKey: ['teacher', tid],
    queryFn: ({ signal }) => api.getTeacher(tid, { signal }),
    staleTime: 60_000,
  });
  void qc.prefetchQuery({
    queryKey: ['comments', tid, 'time', 1, 'all', '', '', ''],
    queryFn: ({ signal }) =>
      api.getComments(
        tid,
        {
          sort: 'time',
          source: 'all',
          limit: 20,
          offset: 0,
        },
        { signal }
      ),
    staleTime: 30_000,
  });
}
