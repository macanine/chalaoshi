import { QueryClient } from '@tanstack/react-query';
import { ApiError } from './errors';

function shouldRetry(failureCount: number, error: unknown): boolean {
  if (error instanceof ApiError) {
    // Client errors (bad params, not found, rate limited, campus gate…) will not heal by retrying.
    if (error.status >= 400 && error.status < 500 && error.status !== 408) return false;
    if (error.code === 'bad_response') return false;
  }
  return failureCount < 2;
}

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: shouldRetry,
      retryDelay: (attempt) => Math.min(700 * 2 ** attempt, 4000),
      refetchOnWindowFocus: false,
      // Keep visited pages around long enough for back/forward navigation to render instantly.
      gcTime: 10 * 60_000,
      // navigator.onLine is unreliable on campus networks/VPNs; always try and surface a retryable error.
      networkMode: 'always',
    },
    mutations: {
      retry: false,
      networkMode: 'always',
    },
  },
});
