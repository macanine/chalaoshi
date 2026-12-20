export class ApiError extends Error {
  status: number;
  code: string;
  retryAfter?: number;

  constructor(message: string, status: number, code = 'error', retryAfter?: number) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

export function isNotFound(err: unknown): boolean {
  return err instanceof ApiError && err.status === 404;
}

/** Human-friendly title/detail for any thrown value, used by error states. */
export function describeError(err: unknown): { title: string; detail: string; offline: boolean } {
  if (err instanceof ApiError) {
    if (err.code === 'network_error') {
      return { title: '网络连接异常', detail: '请检查网络连接后重试。', offline: true };
    }
    if (err.code === 'timeout') {
      return { title: '请求超时', detail: '服务器响应较慢，请稍后重试。', offline: false };
    }
    if (err.status === 429) {
      return {
        title: '请求过于频繁',
        detail: err.retryAfter ? `请在 ${err.retryAfter} 秒后重试。` : '请稍后再试。',
        offline: false,
      };
    }
    if (err.status === 404) return { title: '内容不存在', detail: err.message, offline: false };
    if (err.status >= 500 || err.status === 0) {
      return { title: '服务暂时不可用', detail: err.message, offline: false };
    }
    return { title: '加载失败', detail: err.message, offline: false };
  }
  return { title: '加载失败', detail: '发生了意外错误，请稍后重试。', offline: false };
}
