/**
 * 预取 URL → clientCache 键 的映射。
 *
 * clientCache 是纯字符串键(直接按 key 查找), 没有现成的「URL → 键」推导规则, 只能显式列出。
 * 放在独立模块里是为了避免循环依赖: prefetch.ts 需要它, 而键的规则来自各组件。
 *
 * 每条规则必须与使用该数据的组件的键拼接方式完全一致, 否则预取结果写进去也命中不了:
 * - TeacherDetail / TeacherSearch: search:<词>、teacher:<tid>
 * - CourseSearch: gpa:<课程名>
 */

const TEACHER_URL = /^\/api\/teacher\/(\d+)(?:\?.*)?$/;

export function cacheKeyForApiUrl(url: string): string | null {
  const teacher = TEACHER_URL.exec(url);
  if (teacher) return `teacher:${teacher[1]}`;

  const queryAt = url.indexOf('?');
  if (queryAt === -1) return null;
  const path = url.slice(0, queryAt);
  const params = new URLSearchParams(url.slice(queryAt + 1));

  if (path === '/api/search') {
    const q = params.get('q')?.trim();
    return q ? `search:${q}` : null;
  }
  if (path === '/api/gpa') {
    const course = params.get('course')?.trim();
    return course ? `gpa:${course}` : null;
  }
  return null;
}
