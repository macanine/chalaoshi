import { useEffect, useRef } from 'react';
import { useQuery } from '@tanstack/react-query';
import { MapPin, ShieldAlert, ShieldCheck } from 'lucide-react';
import { api } from '../lib/api';
import { useTheme } from '../lib/theme';

declare global {
  interface Window {
    turnstile?: {
      render: (
        container: HTMLElement,
        opts: {
          sitekey: string;
          theme?: 'light' | 'dark' | 'auto';
          callback?: (token: string) => void;
          'expired-callback'?: () => void;
          'error-callback'?: () => void;
        }
      ) => string;
      reset?: (widgetId: string) => void;
      remove: (widgetId: string) => void;
    };
  }
}

let scriptPromise: Promise<void> | null = null;

function loadTurnstileScript(): Promise<void> {
  if (typeof window === 'undefined') return Promise.resolve();
  if (window.turnstile) return Promise.resolve();
  if (!scriptPromise) {
    scriptPromise = new Promise((resolve, reject) => {
      const s = document.createElement('script');
      s.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit';
      s.async = true;
      s.defer = true;
      s.onload = () => resolve();
      s.onerror = () => reject(new Error('Turnstile failed to load'));
      document.head.appendChild(s);
    });
  }
  return scriptPromise;
}

export default function TurnstileBox({
  onToken,
  resetKey = 0,
}: {
  onToken: (token: string) => void;
  resetKey?: number;
}) {
  const { dark } = useTheme();
  const { data: config, refetch, isFetching } = useQuery({
    queryKey: ['config'],
    queryFn: ({ signal }) => api.getConfig({ signal }),
    staleTime: 30 * 1000,
  });
  const containerRef = useRef<HTMLDivElement>(null);
  const widgetIdRef = useRef<string | null>(null);
  const onTokenRef = useRef(onToken);
  onTokenRef.current = onToken;

  useEffect(() => {
    if (!config?.turnstileEnabled || !config.turnstileSiteKey) return;
    let alive = true;
    void loadTurnstileScript()
      .then(() => {
        if (!alive || !containerRef.current || !window.turnstile) return;
        widgetIdRef.current = window.turnstile.render(containerRef.current, {
          sitekey: config.turnstileSiteKey,
          theme: dark ? 'dark' : 'light',
          callback: (token) => onTokenRef.current(token),
          'expired-callback': () => onTokenRef.current(''),
          'error-callback': () => onTokenRef.current(''),
        });
      })
      .catch(() => {});

    return () => {
      alive = false;
      if (widgetIdRef.current && window.turnstile) {
        try {
          window.turnstile.remove(widgetIdRef.current);
        } catch {}
        widgetIdRef.current = null;
      }
    };
  }, [config?.turnstileEnabled, config?.turnstileSiteKey, dark]);

  useEffect(() => {
    if (resetKey <= 0) return;
    onTokenRef.current('');
    if (widgetIdRef.current && window.turnstile?.reset) {
      try {
        window.turnstile.reset(widgetIdRef.current);
      } catch {}
    }
  }, [resetKey]);

  if (!config) return null;
  const blockedByCampus = config.campusWriteRequired && !config.campusVerified;
  const statusText = config.campusWriteRequired
    ? '校园网认证已通过 · 匿名提交'
    : config.turnstileEnabled
      ? '匿名提交 · 已启用防刷保护'
      : '匿名提交 · 暂不限制校园网';

  return (
    <div className="verification">
      <div className="verification-status" role="status">
        {blockedByCampus ? (
          <>
            <ShieldAlert size={14} style={{ color: 'var(--warm)' }} />
            <span>首次请连接浙大校园网或 <span className="verification-vpn">ZJU VPN</span>，认证一次即可。</span>
            <button type="button" disabled={isFetching} onClick={() => void refetch()}>
              {isFetching ? '检测中…' : '重新检测'}
            </button>
          </>
        ) : (
          <>
            <ShieldCheck size={14} style={{ color: 'var(--green)' }} />
            <span>{statusText}</span>
          </>
        )}
      </div>
      {config.clientIp && (
        <div className="verification-ip">
          <MapPin size={14} aria-hidden="true" />
          <span className="verification-ip-text">
            <span>当前 IP</span>
            <code className="verification-ip-addr tabular">{config.clientIp}</code>
            {config.clientIpLocation && (
              <>
                <span className="verification-ip-sep" aria-hidden="true">·</span>
                <span>{config.clientIpLocation}</span>
              </>
            )}
            {config.isZjuCampus && (
              <>
                <span className="verification-ip-sep" aria-hidden="true">·</span>
                <span className="verification-ip-campus">校园网</span>
              </>
            )}
          </span>
        </div>
      )}
      {config.turnstileEnabled && config.turnstileSiteKey && <div ref={containerRef} />}
    </div>
  );
}
