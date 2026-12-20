import { Component, type ErrorInfo, type ReactNode } from 'react';
import { RefreshCw, TriangleAlert } from 'lucide-react';

const CHUNK_ERROR_RE =
  /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS|Loading (?:CSS )?chunk [\w-]+ failed|ChunkLoadError|MIME type/i;

export function isChunkLoadError(err: unknown): boolean {
  if (!err) return false;
  const text = err instanceof Error ? `${err.name}: ${err.message}` : String(err);
  return CHUNK_ERROR_RE.test(text);
}

const RELOAD_KEY = 'chalaoshi_asset_reload_at';

/**
 * A new deploy removes the previous hashed chunks, so a tab opened before it can no longer
 * lazy-load pages. Reload once (rate-limited through sessionStorage) to pick up the fresh build.
 * Returns false when a reload is not safe (already tried recently or storage unavailable).
 */
export function reloadForFreshAssets(): boolean {
  try {
    const last = Number(sessionStorage.getItem(RELOAD_KEY) || '0');
    if (Date.now() - last < 20_000) return false;
    sessionStorage.setItem(RELOAD_KEY, String(Date.now()));
  } catch {
    return false; // cannot guard against reload loops without storage
  }
  window.location.reload();
  return true;
}

interface FallbackProps {
  error: unknown;
  reset: () => void;
}

interface Props {
  children: ReactNode;
  /** When this value changes the boundary clears its error (e.g. on navigation). */
  resetKey?: unknown;
  fallback?: (props: FallbackProps) => ReactNode;
}

interface State {
  hasError: boolean;
  error: unknown;
}

export class ErrorBoundary extends Component<Props, State> {
  state: State = { hasError: false, error: null };

  static getDerivedStateFromError(error: unknown): State {
    return { hasError: true, error };
  }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    if (isChunkLoadError(error) && reloadForFreshAssets()) return;
    console.error('[chalaoshi] render error', error, info.componentStack);
  }

  componentDidUpdate(prev: Props) {
    if (this.state.hasError && !Object.is(prev.resetKey, this.props.resetKey)) {
      this.setState({ hasError: false, error: null });
    }
  }

  reset = () => this.setState({ hasError: false, error: null });

  render() {
    if (!this.state.hasError) return this.props.children;
    const render = this.props.fallback ?? ((p: FallbackProps) => <CrashFallback {...p} />);
    return render({ error: this.state.error, reset: this.reset });
  }
}

export function CrashFallback({ error, reset, fullPage = false }: FallbackProps & { fullPage?: boolean }) {
  const chunk = isChunkLoadError(error);
  return (
    <div className={fullPage ? 'crash-screen' : 'container'}>
      <div className="panel state-view crash-panel" role="alert">
        <span className="state-view-icon">
          <TriangleAlert size={18} />
        </span>
        <p className="state-view-title">{chunk ? '站点刚刚更新' : '页面出了点问题'}</p>
        <p className="state-view-detail">
          {chunk ? '页面资源已更新，请刷新后继续使用。' : '已记录这次异常。可以重试，或刷新页面后再试。'}
        </p>
        <div className="state-view-actions">
          {!chunk && (
            <button type="button" className="btn btn-ghost btn-sm" onClick={reset}>
              重试
            </button>
          )}
          <button type="button" className="btn btn-primary btn-sm" onClick={() => window.location.reload()}>
            <RefreshCw size={13} /> 刷新页面
          </button>
          {fullPage && (
            <a className="btn btn-ghost btn-sm" href="/">
              返回首页
            </a>
          )}
        </div>
      </div>
    </div>
  );
}
