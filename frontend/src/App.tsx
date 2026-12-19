import { lazy, Suspense, useEffect, useState } from 'react';
import { BrowserRouter, Link, Route, Routes, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { AnimatePresence, motion, MotionConfig } from 'motion/react';
import { api } from './lib/api';
import { applyBootData, readBoot } from './lib/boot';
import {
  Bell,
  BookOpen,
  Code2,
  Compass,
  Monitor,
  Moon,
  Search,
  Sun,
} from 'lucide-react';
import { ThemeProvider, useTheme } from './lib/theme';
import { BrandMark, ProBadge } from './components/BrandMark';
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

const loadTeacherDetailPage = () => import('./pages/TeacherDetailPage');
const loadDocsPage = () => import('./pages/DocsPage');
const loadAdminPage = () => import('./pages/AdminPage');

const TeacherDetailPage = lazy(loadTeacherDetailPage);
const DocsPage = lazy(loadDocsPage);
const AdminPage = lazy(loadAdminPage);

function RouteFallback({ variant = 'default' }: { variant?: 'default' | 'teacher' | 'docs' }) {
  if (variant === 'teacher') {
    return (
      <div className="container" style={{ paddingTop: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 14 }}>
          <div className="skeleton" style={{ width: 68, height: 34, borderRadius: 9999 }} />
          <div className="skeleton" style={{ width: 88, height: 34, borderRadius: 9999 }} />
        </div>
        <div className="detail-grid">
          <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div className="skeleton" style={{ width: 112, height: 24 }} />
            <div className="skeleton" style={{ width: 168, height: 14 }} />
            <div className="skeleton" style={{ width: '100%', height: 68 }} />
          </div>
          <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="skeleton" style={{ width: 120, height: 20 }} />
            <div className="skeleton" style={{ width: '100%', height: 52 }} />
            <div className="skeleton" style={{ width: '100%', height: 96 }} />
          </div>
        </div>
      </div>
    );
  }
  if (variant === 'docs') {
    return (
      <div className="container container-narrow docs-page">
        <div className="docs-header">
          <div className="skeleton" style={{ width: 220, height: 28 }} />
        </div>
        <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 12, marginBottom: 16 }}>
          <div className="skeleton" style={{ width: 180, height: 16 }} />
          <div className="skeleton" style={{ width: '72%', height: 22 }} />
          <div className="skeleton" style={{ width: '100%', height: 76 }} />
        </div>
        <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div className="skeleton" style={{ width: 120, height: 18 }} />
          <div className="skeleton" style={{ width: '100%', height: 56 }} />
          <div className="skeleton" style={{ width: '100%', height: 56 }} />
        </div>
      </div>
    );
  }
  return (
    <div className="container" style={{ paddingTop: 24 }}>
      <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div className="skeleton" style={{ width: 140, height: 22 }} />
        <div className="skeleton" style={{ width: '65%', height: 14 }} />
        <div className="skeleton" style={{ width: '100%', height: 64, marginTop: 4 }} />
      </div>
    </div>
  );
}

function getRouteKey(pathname: string): string {
  if (pathname === '/') return 'home';
  if (pathname.startsWith('/course')) return 'course';
  if (pathname.startsWith('/teacher')) return 'teacher';
  if (pathname.startsWith('/docs')) return 'docs';
  if (pathname === '/_ops') return 'ops';
  return 'not-found';
}

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
});
applyBootData(queryClient, readBoot());

function Shell() {
  useQuery({
    queryKey: ['config'],
    queryFn: api.getConfig,
    staleTime: 30_000,
    refetchOnWindowFocus: (query) => query.state.data?.campusVerified ? false : 'always',
    refetchOnReconnect: 'always',
  });
  const location = useLocation();
  const { pathname } = location;
  const routeKey = getRouteKey(pathname);
  const { mode, cycle } = useTheme();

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
  const [hasUnread, setHasUnread] = useState(false);

  useEffect(() => {
    setHasUnread(isAnnouncementUnread(latestNotice?.id));
  }, [latestNotice?.id]);

  function openNotices() {
    if (latestNotice?.id) {
      markAnnouncementRead(latestNotice.id);
      setHasUnread(false);
    }
    setNoticeOpen(true);
  }
  const [addModal, setAddModal] = useState<{ open: boolean; tab: 'teacher' | 'course' }>({
    open: false,
    tab: 'teacher',
  });

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((v) => !v);
      } else if (
        e.key === '/' &&
        !cmdOpen &&
        document.activeElement?.tagName !== 'INPUT' &&
        document.activeElement?.tagName !== 'TEXTAREA'
      ) {
        e.preventDefault();
        setCmdOpen(true);
      }
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [cmdOpen]);

  useEffect(() => {
    window.scrollTo({ top: 0 });
  }, [pathname]);

  const navItems = [
    { to: '/', label: '查老师', match: (p: string) => p === '/' || p.startsWith('/teacher'), icon: Compass, preload: undefined },
    { to: '/course', label: '查绩点', match: (p: string) => p.startsWith('/course'), icon: BookOpen, preload: undefined },
    { to: '/docs', label: 'API', match: (p: string) => p.startsWith('/docs'), icon: Code2, preload: loadDocsPage },
  ];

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
            {navItems.map((item) => {
              const active = item.match(pathname);
              return (
                <Link
                  key={item.to}
                  to={item.to}
                  className={`nav-pill nav-pill-spring ${active ? 'active' : ''}`}
                  onMouseEnter={() => item.preload?.()}
                  onFocus={() => item.preload?.()}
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
              className="icon-btn header-icon-btn"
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
        <AnimatePresence mode="wait" initial={false}>
          <motion.div
            key={routeKey}
            className="route-stage"
            initial={{ opacity: 0, y: 10 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -6 }}
            transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
          >
            <Routes location={location}>
              <Route
                path="/"
                element={<HomePage onOpenAdd={(tab) => setAddModal({ open: true, tab })} />}
              />
              <Route
                path="/teacher/:tid"
                element={
                  <Suspense fallback={<RouteFallback variant="teacher" />}>
                    <TeacherDetailPage />
                  </Suspense>
                }
              />
              <Route path="/course" element={<CoursesPage />} />
              <Route path="/course/:name" element={<CoursesPage />} />
              <Route
                path="/docs"
                element={
                  <Suspense fallback={<RouteFallback variant="docs" />}>
                    <DocsPage />
                  </Suspense>
                }
              />
              <Route
                path="/_ops"
                element={
                  <Suspense fallback={<RouteFallback />}>
                    <AdminPage />
                  </Suspense>
                }
              />
              <Route
                path="*"
                element={<div className="container"><h1>页面未找到</h1><Link to="/">返回首页</Link></div>}
              />
            </Routes>
          </motion.div>
        </AnimatePresence>
      </main>

      <nav className="mobile-nav" aria-label="底部导航">
        {navItems.map(({ to, label, match, icon: Icon, preload }) => {
          const active = match(pathname);
          return (
            <Link
              key={to}
              to={to}
              aria-current={active ? 'page' : undefined}
              className={`mobile-nav-item ${active ? 'active' : ''}`}
              onTouchStart={() => preload?.()}
              onFocus={() => preload?.()}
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

      <CommandPalette
        open={cmdOpen}
        onClose={() => setCmdOpen(false)}
        onOpenAdd={(tab) => setAddModal({ open: true, tab })}
      />

      <AddEntityModal
        open={addModal.open}
        initialTab={addModal.tab}
        onClose={() => setAddModal((m) => ({ ...m, open: false }))}
      />
    </div>
  );
}

export default function App() {
  return (
    <MotionConfig reducedMotion="user">
      <QueryClientProvider client={queryClient}>
        <ThemeProvider>
          <BrowserRouter>
            <Shell />
          </BrowserRouter>
        </ThemeProvider>
      </QueryClientProvider>
    </MotionConfig>
  );
}
