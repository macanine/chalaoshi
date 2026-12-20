import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './styles/index.css';
import App from './App';
import { reloadForFreshAssets } from './components/ErrorBoundary';
import { applyBootData, readBoot } from './lib/boot';
import { queryClient } from './lib/queryClient';
import { lazyPageFor, preloadLikelyRoutes } from './lib/routes';

// A deploy removes old hashed chunks; reload once to pick up the fresh build instead of showing a broken page.
window.addEventListener('vite:preloadError', (event) => {
  if (reloadForFreshAssets()) event.preventDefault();
});

/** How long a directly opened lazy route may delay first paint so it renders content instead of skeleton -> content. */
const INITIAL_PAGE_WAIT_MS = 1200;

async function waitForInitialPage() {
  const page = lazyPageFor(location.pathname);
  if (!page || page.isLoaded()) return;
  let timer = 0;
  const timeout = new Promise<void>((resolve) => {
    timer = window.setTimeout(resolve, INITIAL_PAGE_WAIT_MS);
  });
  try {
    await Promise.race([page.load().then(() => undefined, () => undefined), timeout]);
  } finally {
    window.clearTimeout(timer);
  }
}

async function bootstrap() {
  applyBootData(queryClient, readBoot());
  await waitForInitialPage();
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>
  );
  preloadLikelyRoutes();
}

void bootstrap();
