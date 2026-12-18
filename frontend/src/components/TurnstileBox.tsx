import { useEffect, useRef } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ShieldAlert, ShieldCheck } from 'lucide-react';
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
}: {
  onToken: (token: string) => void;
}) {
  const { dark } = useTheme();
  const { data: config, refetch, isFetching } = useQuery({
    queryKey: ['config'],
    queryFn: api.getConfig,
    staleTime: 30 * 1000,
  });
  const containerRef = useRef<HTMLDivElement>(null);
  const widgetIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (!config?.turnstileEnabled || !config.turnstileSiteKey) return;
    let alive = true;
    void loadTurnstileScript()
      .then(() => {
        if (!alive || !containerRef.current || !window.turnstile) return;
        widgetIdRef.current = window.turnstile.render(containerRef.current, {
          sitekey: config.turnstileSiteKey,
          theme: dark ? 'dark' : 'light',
          callback: (token) => onToken(token),
          'expired-callback': () => onToken(''),
          'error-callback': () => onToken(''),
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
  }, [config?.turnstileEnabled, config?.turnstileSiteKey, dark, onToken]);

  if (!config) return null;
  const blockedByCampus = config.campusWriteRequired && !config.campusVerified;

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
            <span>{config.campusWriteRequired ? '校园网认证已通过 · 匿名提交' : '匿名提交 · 已启用防刷保护'}</span>
          </>
        )}
      </div>
      {config.turnstileEnabled && config.turnstileSiteKey && <div ref={containerRef} />}
    </div>
  );
}
