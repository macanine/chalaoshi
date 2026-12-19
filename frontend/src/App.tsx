import { lazy, Suspense, useEffect, useState } from 'react';
import { BrowserRouter, Link, Route, Routes, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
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
import TeacherDetailPage from './pages/TeacherDetailPage';
import CoursesPage from './pages/CoursesPage';

const DocsPage = lazy(() => import('./pages/DocsPage'));
const AdminPage = lazy(() => import('./pages/AdminPage'));

function RouteFallback() {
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
  const { pathname } = useLocation();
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
    { to: '/', label: '查老师', match: (p: string) => p === '/' || p.startsWith('/teacher'), icon: Compass },
    { to: '/course', label: '查绩点', match: (p: string) => p.startsWith('/course'), icon: BookOpen },
    { to: '/docs', label: 'API', match: (p: string) => p.startsWith('/docs'), icon: Code2 },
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
                <Link key={item.to} to={item.to} className={`nav-pill ${active ? 'active' : ''}`}>
                  {item.label}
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
        <Routes>
          <Route
            path="/"
            element={<HomePage onOpenAdd={(tab) => setAddModal({ open: true, tab })} />}
          />
          <Route path="/teacher/:tid" element={<TeacherDetailPage />} />
          <Route path="/course" element={<CoursesPage />} />
          <Route path="/course/:name" element={<CoursesPage />} />
          <Route
            path="/docs"
            element={
              <Suspense fallback={<RouteFallback />}>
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
      </main>

      <nav className="mobile-nav" aria-label="底部导航">
        {navItems.map(({ to, label, match, icon: Icon }) => (
          <Link key={to} to={to} aria-current={match(pathname) ? 'page' : undefined} className={`mobile-nav-item ${match(pathname) ? 'active' : ''}`}>
            <Icon size={18} />
            <span>{label}</span>
          </Link>
        ))}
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
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <BrowserRouter>
          <Shell />
        </BrowserRouter>
      </ThemeProvider>
    </QueryClientProvider>
  );
}
