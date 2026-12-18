import type { QueryClient } from '@tanstack/react-query';
import { api } from './api';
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

export function applyBootData(qc: QueryClient, boot: BootPayload | null) {
  if (!boot) return;
  const updatedAt = Math.max(0, (boot.servedAt ?? Date.now()) - 120_000);
  const options = { updatedAt };

  if (boot.discover) qc.setQueryData(['discover'], boot.discover, options);
  if (boot.recent) qc.setQueryData(['recent'], boot.recent, options);
  if (boot.courseList) qc.setQueryData(['courses-list', ''], boot.courseList, options);
  if (boot.course?.course) qc.setQueryData(['course', boot.course.course], boot.course, options);
  if (boot.teacher?.tid) {
    qc.setQueryData(['teacher', boot.teacher.tid], boot.teacher, options);
  }
  if (boot.comments?.tid) {
    qc.setQueryData(
      ['comments', boot.comments.tid, 'time', 1, 'all', '', '', ''],
      boot.comments,
      options
    );
  }
}

export function prefetchTeacherPage(qc: QueryClient, tid: string) {
  void qc.prefetchQuery({
    queryKey: ['teacher', tid],
    queryFn: () => api.getTeacher(tid),
    staleTime: 60_000,
  });
  void qc.prefetchQuery({
    queryKey: ['comments', tid, 'time', 1, 'all', '', '', ''],
    queryFn: () =>
      api.getComments(tid, {
        sort: 'time',
        source: 'all',
        limit: 20,
        offset: 0,
      }),
    staleTime: 30_000,
  });
}
