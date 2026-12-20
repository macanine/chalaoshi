import { RefreshCw, TriangleAlert, WifiOff } from 'lucide-react';
import { describeError } from '../lib/errors';

/** Inline error state with optional retry; never leaves a skeleton spinning forever. */
export function ErrorState({
  error,
  onRetry,
  retrying = false,
  title,
  compact = false,
}: {
  error: unknown;
  onRetry?: () => void;
  retrying?: boolean;
  title?: string;
  compact?: boolean;
}) {
  const info = describeError(error);
  return (
    <div className={`state-view${compact ? ' state-view-compact' : ''}`} role="alert">
      <span className="state-view-icon">{info.offline ? <WifiOff size={18} /> : <TriangleAlert size={18} />}</span>
      <p className="state-view-title">{title ?? info.title}</p>
      {info.detail && <p className="state-view-detail">{info.detail}</p>}
      {onRetry && (
        <div className="state-view-actions">
          <button type="button" className="btn btn-ghost btn-sm" onClick={onRetry} disabled={retrying}>
            <RefreshCw size={13} className={retrying ? 'spin' : undefined} /> {retrying ? '重试中…' : '重试'}
          </button>
        </div>
      )}
    </div>
  );
}
