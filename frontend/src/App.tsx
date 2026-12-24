import { Suspense, useEffect, useLayoutEffect, useMemo, useState, type ReactNode } from 'react';
import { BrowserRouter, Link, Route, Routes, useLocation, useParams } from 'react-router-dom';
import { QueryClientProvider, useQuery } from '@tanstack/react-query';
import { motion, MotionConfig } from 'motion/react';
import { api } from './lib/api';
import {
  Bell,
  BookOpen,
  Code2,
  Compass,
  MapPin,
  Monitor,
  Moon,
  Search,
  SearchX,
  Sun,
} from 'lucide-react';
import { queryClient } from './lib/queryClient';
import { AdminPage, DocsPage, getRouteKey, TeacherDetailPage } from './lib/routes';
import { useScrollRestoration } from './lib/scroll';
import { usePageMeta } from './lib/pageMeta';
import { ThemeProvider, useTheme } from './lib/theme';
import { BrandMark, ProBadge } from './components/BrandMark';
import { CrashFallback, ErrorBoundary } from './components/ErrorBoundary';
import {
  DocsSkeleton,
  GenericPageSkeleton,
  TeacherDetailSkeleton,
} from './components/Skeletons';
import {
  AnnouncementSheet,
  isAnnouncementUnread,
  markAnnouncementRead,
  useLatestAnnouncement,
} from './components/AnnouncementBar';
import CommandPalette from './components/CommandPalette';
import AddEntityModal from './components/AddEntityModal';
import HomePage from './pages/HomePage';
import CoursesPage from './pages/CoursesPage';

type AddTab = 'teacher' | 'course';

const NAV_ITEMS = [
  {
    to: '/',
    label: '查老师',
    match: (p: string) => p === '/' || p.startsWith('/teacher'),
    icon: Compass,
    preload: undefined,
  },
  {
    to: '/course',
    label: '查绩点',
    match: (p: string) => p.startsWith('/course'),
    icon: BookOpen,
    preload: undefined,
  },
  {
    to: '/docs',
    label: 'API',
    match: (p: string) => p.startsWith('/docs'),
    icon: Code2,
    preload: DocsPage.preload,
  },
] as const;

function routeFallback(routeKey: ReturnType<typeof getRouteKey>): ReactNode {
  switch (routeKey) {
    case 'teacher':
      return <TeacherDetailSkeleton />;
    case 'docs':
      return <DocsSkeleton />;
    default:
      return <GenericPageSkeleton />;
  }
}

/** Remount-on-key wrapper that remembers, at mount time, whether it should play the enter animation. */
function RouteStage({ animate, children }: { animate: boolean; children: ReactNode }) {
  const [enter] = useState(animate);
  return <div className={enter ? 'route-stage route-enter' : 'route-stage'}>{children}</div>;
}

/** Keyed by tid so every piece of page state resets when navigating teacher -> teacher. */
function TeacherRoute() {
  const { tid = '' } = useParams();
  return <TeacherDetailPage key={tid} />;
}

function NotFoundPage() {
  usePageMeta('页面未找到 · 查老师 Pro', '', true);
  return (
    <div className="container">
      <div className="panel state-view not-found-panel" role="status">
        <span className="state-view-icon">
          <SearchX size={18} />
        </span>
        <h1 className="state-view-title">页面未找到</h1>
        <p className="state-view-detail">这个地址不存在，可能链接有误或内容已被移动。</p>
        <div className="state-view-actions">
          <Link to="/" className="btn btn-primary btn-sm">
            返回首页
          </Link>
          <Link to="/course" className="btn btn-ghost btn-sm">
            查绩点
          </Link>
        </div>
      </div>
    </div>
  );
}

function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

function Shell() {
  const { data: siteConfig } = useQuery({
    queryKey: ['config'],
    queryFn: ({ signal }) => api.getConfig({ signal }),
    staleTime: 30_000,
    refetchOnWindowFocus: (query) =>
      query.state.data?.campusWriteRequired && !query.state.data?.campusVerified ? 'always' : false,
    refetchOnReconnect: 'always',
  });
  const location = useLocation();
  const { pathname } = location;
  const routeKey = getRouteKey(pathname);
  const { mode, cycle } = useTheme();

  useScrollRestoration();

  // Only animate route entries after the first navigation; the initial render must paint without any motion.
  const [firstKey] = useState(location.key);
  const [hasNavigated, setHasNavigated] = useState(false);
  if (!hasNavigated && location.key !== firstKey) setHasNavigated(true);

  useEffect(() => {
    const viewport = window.visualViewport;
    if (!viewport) return;
    const root = document.documentElement;
    function updateViewport() {
      if (!viewport) return;
      root.style.setProperty('--visible-height', `${viewport.height}px`);
      root.style.setProperty('--viewport-top', `${viewport.offsetTop}px`);
      root.toggleAttribute('data-keyboard', viewport.scale === 1 && window.innerHeight - viewport.height > 100);
    }
    updateViewport();
    viewport.addEventListener('resize', updateViewport);
    viewport.addEventListener('scroll', updateViewport);
    return () => {
      viewport.removeEventListener('resize', updateViewport);
      viewport.removeEventListener('scroll', updateViewport);
    };
  }, []);

  const [cmdOpen, setCmdOpen] = useState(false);
  const [noticeOpen, setNoticeOpen] = useState(false);
  const latestNotice = useLatestAnnouncement();
  const latestNoticeId = latestNotice?.id;
  // Derived synchronously from localStorage so the dot never flashes in or out; state only tracks "read just now".
  const [readNowId, setReadNowId] = useState<number | null>(null);
  const hasUnread = useMemo(
    () => !!latestNoticeId && readNowId !== latestNoticeId && isAnnouncementUnread(latestNoticeId),
    [latestNoticeId, readNowId]
  );

  function openNotices() {
    if (latestNoticeId) {
      markAnnouncementRead(latestNoticeId);
      setReadNowId(latestNoticeId);
    }
    setNoticeOpen(true);
  }

  const [addModal, setAddModal] = useState<{ open: boolean; tab: AddTab }>({
    open: false,
    tab: 'teacher',
  });
  const openAdd = (tab: AddTab) => setAddModal({ open: true, tab });

  // The palette and the add-entity form are heavy and rarely used: mount them on first open, keep them afterwards.
  const [cmdMounted, setCmdMounted] = useState(false);
  if (cmdOpen && !cmdMounted) setCmdMounted(true);
  const [addMounted, setAddMounted] = useState(false);
  if (addModal.open && !addMounted) setAddMounted(true);

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.defaultPrevented || e.isComposing) return;
      if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((v) => !v);
      } else if (
        e.key === '/' &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        !isTypingTarget(e.target) &&
        !isTypingTarget(document.activeElement)
      ) {
        e.preventDefault();
        setCmdOpen(true);
      }
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const ThemeIcon = mode === 'dark' ? Moon : mode === 'light' ? Sun : Monitor;

  return (
    <div className="app-shell">
      <header className="site-header">
        <div className="container header-inner">
          <Link to="/" className="brand-link" aria-label="查老师 Pro 首页">
            <BrandMark size={26} />
            <span className="brand-wordmark">
              <span>查老师</span>
              <ProBadge size="sm" />
            </span>
          </Link>

          <nav className="header-nav" aria-label="主导航">
            {NAV_ITEMS.map((item) => {
              const active = item.match(pathname);
              return (
                <Link
                  key={item.to}
                  to={item.to}
                  className={`nav-pill nav-pill-spring ${active ? 'active' : ''}`}
                  onMouseEnter={item.preload}
                  onFocus={item.preload}
                  onTouchStart={item.preload}
                >
                  {active && (
                    <motion.span
                      layoutId="header-nav-pill"
                      className="nav-pill-bg"
                      transition={{ type: 'spring', stiffness: 460, damping: 36 }}
                    />
                  )}
                  <span className="nav-pill-inner">{item.label}</span>
                </Link>
              );
            })}
          </nav>

          <div className="header-actions">
            <button
              type="button"
              className="cmd-trigger"
              onClick={() => setCmdOpen(true)}
              aria-label="打开全局搜索"
            >
              <Search size={14} />
              <span className="cmd-trigger-text">检索</span>
              <span className="kbd">⌘K</span>
            </button>

            <a
              href="https://github.com/macanine/chalaoshi"
              target="_blank"
              rel="noopener noreferrer"
              className="icon-btn header-icon-btn header-github-btn"
              title="GitHub 开源仓库"
              aria-label="GitHub 开源仓库"
            >
              <svg
                viewBox="0 0 24 24"
                width="15"
                height="15"
                fill="currentColor"
                aria-hidden="true"
              >
                <path d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12" />
              </svg>
            </a>

            <button
              type="button"
              className="icon-btn header-icon-btn"
              style={{ position: 'relative' }}
              onClick={openNotices}
              title="全站通知"
              aria-label="全站通知"
            >
              <Bell size={15} />
              {hasUnread && <span className="bell-unread-dot" aria-hidden="true" />}
            </button>

            <button
              type="button"
              className="icon-btn header-icon-btn"
              onClick={cycle}
              title={`切换主题（当前：${mode === 'system' ? '跟随系统' : mode === 'dark' ? '深色' : '浅色'}）`}
              aria-label="切换明暗主题"
            >
              <ThemeIcon size={15} />
            </button>
          </div>
        </div>
      </header>

      <main className="page-main">
        <ErrorBoundary resetKey={pathname}>
          {/* Suspense stays outside the keyed stage: during a transition React keeps the old page on screen
              instead of flashing this fallback; the fallback only shows for the very first paint. */}
          <Suspense fallback={routeFallback(routeKey)}>
            <RouteStage key={routeKey} animate={hasNavigated}>
              <Routes location={location}>
                <Route path="/" element={<HomePage onOpenAdd={openAdd} />} />
                <Route path="/teacher/:tid" element={<TeacherRoute />} />
                <Route path="/course" element={<CoursesPage />} />
                <Route path="/course/:name" element={<CoursesPage />} />
                <Route path="/docs" element={<DocsPage />} />
                <Route path="/_ops" element={<AdminPage />} />
                <Route path="*" element={<NotFoundPage />} />
              </Routes>
            </RouteStage>
          </Suspense>
        </ErrorBoundary>
      </main>

      {!pathname.startsWith('/_ops') && (
        <footer className="site-footer" aria-label="当前网络信息">
          <div className="container site-footer-inner">
            {siteConfig?.clientIp && (
              <span className="site-footer-ip">
                <MapPin size={12} aria-hidden="true" />
                <span>当前 IP</span>
                <code className="site-footer-ip-addr tabular">{siteConfig.clientIp}</code>
                {siteConfig.clientIpLocation && (
                  <>
                    <span className="site-footer-sep" aria-hidden="true">·</span>
                    <span>{siteConfig.clientIpLocation}</span>
                  </>
                )}
                {siteConfig.isZjuCampus && (
                  <>
                    <span className="site-footer-sep" aria-hidden="true">·</span>
                    <span className="site-footer-campus">已识别为浙大校园网</span>
                  </>
                )}
              </span>
            )}
          </div>
        </footer>
      )}

      <nav className="mobile-nav" aria-label="底部导航">
        {NAV_ITEMS.map(({ to, label, match, icon: Icon, preload }) => {
          const active = match(pathname);
          return (
            <Link
              key={to}
              to={to}
              aria-current={active ? 'page' : undefined}
              className={`mobile-nav-item ${active ? 'active' : ''}`}
              onTouchStart={preload}
              onMouseEnter={preload}
              onFocus={preload}
            >
              {active && (
                <motion.span
                  layoutId="mobile-nav-indicator"
                  className="mobile-nav-indicator"
                  transition={{ type: 'spring', stiffness: 460, damping: 36 }}
                />
              )}
              <motion.span
                className="mobile-nav-icon"
                animate={{ y: active ? -1 : 0, scale: active ? 1.06 : 1 }}
                transition={{ type: 'spring', stiffness: 420, damping: 30 }}
              >
                <Icon size={18} />
              </motion.span>
              <span>{label}</span>
            </Link>
          );
        })}
      </nav>

      <AnnouncementSheet open={noticeOpen} onClose={() => setNoticeOpen(false)} />

      {(cmdMounted || cmdOpen) && (
        <CommandPalette open={cmdOpen} onClose={() => setCmdOpen(false)} onOpenAdd={openAdd} />
      )}

      {(addMounted || addModal.open) && (
        <AddEntityModal
          open={addModal.open}
          initialTab={addModal.tab}
          onClose={() => setAddModal((m) => ({ ...m, open: false }))}
        />
      )}
    </div>
  );
}

export default function App() {
  // Runs after the first commit, so the SSR fallback and the header placeholder stay hidden until React has painted.
  useLayoutEffect(() => {
    document.documentElement.classList.remove('js-boot');
  }, []);

  return (
    <ErrorBoundary fallback={(p) => <CrashFallback {...p} fullPage />}>
      <MotionConfig reducedMotion="user">
        <QueryClientProvider client={queryClient}>
          <ThemeProvider>
            <BrowserRouter>
              <Shell />
            </BrowserRouter>
          </ThemeProvider>
        </QueryClientProvider>
      </MotionConfig>
    </ErrorBoundary>
  );
}
