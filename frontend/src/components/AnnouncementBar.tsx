import { useQuery } from '@tanstack/react-query';
import { AnimatePresence, motion } from 'motion/react';
import { Bell, ExternalLink, X } from 'lucide-react';
import { api } from '../lib/api';

const READ_KEY = 'chalaoshi_read_notice_id';

function formatDate(iso: string): string {
  try {
    const d = new Date(iso);
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}.${m}.${day}`;
  } catch {
    return '';
  }
}

export function useLatestAnnouncement() {
  const { data } = useQuery({
    queryKey: ['announcements'],
    queryFn: api.getAnnouncements,
    staleTime: 2 * 60 * 1000,
  });
  return data?.announcements?.[0] ?? null;
}

export function markAnnouncementRead(id: number) {
  try {
    localStorage.setItem(READ_KEY, String(id));
  } catch {}
}

export function isAnnouncementUnread(id: number | undefined): boolean {
  if (!id) return false;
  try {
    return Number(localStorage.getItem(READ_KEY) || '0') < id;
  } catch {
    return true;
  }
}

export function AnnouncementSheet({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { data } = useQuery({
    queryKey: ['announcements'],
    queryFn: api.getAnnouncements,
    enabled: open,
    staleTime: 60 * 1000,
  });

  const items = data?.announcements ?? [];

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          className="modal-backdrop"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.16 }}
          onClick={onClose}
        >
          <motion.div
            className="modal-sheet"
            role="dialog" aria-modal="true" aria-label="全站最新通知"
            style={{ maxWidth: 520 }}
            initial={{ opacity: 0, y: 16, scale: 0.985 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 12, scale: 0.985 }}
            transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
            onClick={(e) => e.stopPropagation()}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
              <h2 style={{ margin: 0, fontSize: 17, fontWeight: 600, display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <Bell size={16} style={{ color: 'var(--accent)' }} /> 全站最新通知
              </h2>
              <button type="button" className="icon-btn" style={{ width: 32, height: 32 }} onClick={onClose} aria-label="关闭">
                <X size={15} />
              </button>
            </div>

            {items.length === 0 ? (
              <p style={{ margin: 0, fontSize: 14, color: 'var(--ink-muted)' }}>暂无最新通知。</p>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                {items.map((item) => (
                  <article
                    key={item.id}
                    style={{
                      padding: '13px 15px',
                      borderRadius: 12,
                      background: 'var(--bg-subtle)',
                      border: '1px solid var(--border)',
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, marginBottom: 6 }}>
                      <span className={`badge ${item.level === 'update' ? 'badge-accent' : 'badge-warm'}`}>
                        {item.level === 'update' ? '更新动态' : item.level === 'notice' ? '重要公告' : '通知'}
                      </span>
                      <span className="tabular" style={{ fontSize: 12, color: 'var(--ink-muted)' }}>
                        {formatDate(item.createdAt)}
                      </span>
                    </div>
                    <div style={{ fontWeight: 600, fontSize: 14.5, lineHeight: 1.45 }}>{item.title}</div>
                    {item.body && (
                      <p style={{ margin: '6px 0 0', fontSize: 13.5, color: 'var(--ink-secondary)', lineHeight: 1.6 }}>
                        {item.body}
                      </p>
                    )}
                    {item.linkUrl && (
                      <a
                        href={item.linkUrl}
                        target="_blank"
                        rel="noreferrer"
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 4,
                          marginTop: 8,
                          fontSize: 13,
                          fontWeight: 600,
                          color: 'var(--accent)',
                        }}
                      >
                        查看详情 <ExternalLink size={12} />
                      </a>
                    )}
                  </article>
                ))}
              </div>
            )}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
