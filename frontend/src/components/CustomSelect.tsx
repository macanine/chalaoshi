import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import { Check, ChevronDown, Search, X } from 'lucide-react';

export interface SelectOption {
  value: string;
  label: string;
  meta?: string | number;
  disabled?: boolean;
}

interface Props {
  value: string;
  options: SelectOption[];
  placeholder?: string;
  searchable?: boolean;
  remote?: boolean;
  loading?: boolean;
  searchPlaceholder?: string;
  highlightWhenSet?: boolean;
  onChange: (value: string) => void;
  onSearchChange?: (query: string) => void;
  ariaLabel?: string;
  className?: string;
}

interface MenuCoords {
  isMobile: boolean;
  top?: number;
  bottom?: number;
  left: number;
  width: number;
  maxHeight: number;
  origin: string;
}

export default function CustomSelect({
  value,
  options,
  placeholder = '请选择',
  searchable = false,
  remote = false,
  loading = false,
  searchPlaceholder = '筛选选项…',
  highlightWhenSet = true,
  onChange,
  onSearchChange,
  ariaLabel,
  className,
}: Props) {
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  const [activeValue, setActiveValue] = useState<string | null>(null);
  const [coords, setCoords] = useState<MenuCoords | null>(null);
  const baseId = useId();
  const listId = `${baseId}-list`;
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const pointerSelectRef = useRef(false);

  const selected = options.find((o) => o.value === value);
  const showSearch = searchable || remote || options.length > 10;

  const filtered = useMemo(() => {
    if (remote) return options;
    const kw = filter.trim().toLowerCase();
    if (!kw) return options;
    return options.filter((o) => o.label.toLowerCase().includes(kw));
  }, [options, filter, remote]);

  const activeIndex = useMemo(() => {
    const matched = filtered.findIndex((o) => !o.disabled && o.value === activeValue);
    if (matched >= 0) return matched;
    return filtered.findIndex((o) => !o.disabled);
  }, [filtered, activeValue]);

  function firstEnabled(list: SelectOption[]) {
    return list.find((o) => !o.disabled && o.value === value) ?? list.find((o) => !o.disabled);
  }

  const closeMenu = useCallback((restoreFocus = false) => {
    setOpen(false);
    setActiveValue(null);
    if (restoreFocus) {
      requestAnimationFrame(() => triggerRef.current?.focus({ preventScroll: true }));
    }
  }, []);

  function openMenu() {
    const initial = firstEnabled(options);
    pointerSelectRef.current = false;
    setFilter('');
    setActiveValue(initial?.value ?? null);
    setOpen(true);
  }

  function moveActive(delta: 1 | -1) {
    const enabled = filtered
      .map((opt, idx) => ({ opt, idx }))
      .filter(({ opt }) => !opt.disabled);
    if (enabled.length === 0) return;
    const current = enabled.findIndex(({ idx }) => idx === activeIndex);
    const next = current < 0
      ? (delta > 0 ? 0 : enabled.length - 1)
      : (current + delta + enabled.length) % enabled.length;
    setActiveValue(enabled[next].opt.value);
  }

  function moveEdge(edge: 'first' | 'last') {
    const enabled = filtered.filter((o) => !o.disabled);
    if (enabled.length === 0) return;
    setActiveValue((edge === 'first' ? enabled[0] : enabled[enabled.length - 1]).value);
  }

  function chooseActive() {
    const opt = filtered[activeIndex];
    if (!opt || opt.disabled) return;
    onChange(opt.value);
    closeMenu(true);
  }

  function updateFilter(next: string) {
    setFilter(next);
    onSearchChange?.(next);
    if (remote) {
      setActiveValue(null);
      return;
    }
    const kw = next.trim().toLowerCase();
    const nextList = kw ? options.filter((o) => o.label.toLowerCase().includes(kw)) : options;
    setActiveValue(firstEnabled(nextList)?.value ?? null);
  }

  function onTriggerKeyDown(e: React.KeyboardEvent<HTMLButtonElement>) {
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        openMenu();
      }
      return;
    }
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      moveActive(1);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      moveActive(-1);
    } else if (e.key === 'Home') {
      e.preventDefault();
      moveEdge('first');
    } else if (e.key === 'End') {
      e.preventDefault();
      moveEdge('last');
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      chooseActive();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      closeMenu(true);
    } else if (e.key === 'Tab') {
      closeMenu(false);
    }
  }

  function onSearchKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      moveActive(1);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      moveActive(-1);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      chooseActive();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      closeMenu(true);
    } else if (e.key === 'Tab') {
      e.preventDefault();
      closeMenu(true);
    }
  }

  const computePosition = useCallback(() => {
    const btn = triggerRef.current;
    if (!btn) return;
    const vw = document.documentElement.clientWidth;
    const vh = window.innerHeight;
    const viewport = window.visualViewport;
    const visibleTop = viewport?.offsetTop ?? 0;
    const visibleHeight = viewport?.height ?? vh;
    const visibleBottom = visibleTop + visibleHeight;

    if (vw <= 720 || window.matchMedia('(pointer: coarse) and (max-height: 520px)').matches) {
      const bottomGap = vw > 720 || visibleBottom < vh - 64 ? 12 : 64;
      const width = Math.min(vw - 24, 560);
      setCoords({
        isMobile: true, left: (vw - width) / 2, width, origin: 'bottom center',
        bottom: Math.max(0, vh - visibleBottom) + bottomGap,
        maxHeight: Math.max(0, visibleHeight - bottomGap - 12),
      });
      return;
    }

    const rect = btn.getBoundingClientRect();
    const pad = 12;
    const estWidth = Math.min(Math.max(220, Math.round(rect.width)), 560, vw - pad * 2);

    // Prefer aligning left edge, but align right on right-side fields or when the menu would overflow.
    let left = rect.left;
    let alignRight = false;
    const preferRight = estWidth > rect.width && rect.left + rect.width / 2 > vw / 2;
    if (preferRight || left + estWidth > vw - pad) {
      left = rect.right - estWidth;
      alignRight = true;
    }
    left = Math.max(pad, Math.min(left, vw - estWidth - pad));

    const spaceBelow = visibleBottom - rect.bottom - pad - 6;
    const spaceAbove = rect.top - visibleTop - pad - 6;
    const openUp = spaceBelow < 330 && spaceAbove > spaceBelow;

    if (openUp) {
      setCoords({
        isMobile: false,
        bottom: vh - rect.top + 6,
        maxHeight: Math.max(0, spaceAbove),
        left,
        width: estWidth,
        origin: alignRight ? 'bottom right' : 'bottom left',
      });
    } else {
      setCoords({
        isMobile: false,
        top: rect.bottom + 6,
        maxHeight: Math.max(0, spaceBelow),
        left,
        width: estWidth,
        origin: alignRight ? 'top right' : 'top left',
      });
    }
  }, []);

  useLayoutEffect(() => {
    if (!open) return;
    computePosition();
  }, [open, computePosition]);

  useEffect(() => {
    if (!open) {
      setFilter('');
      onSearchChange?.('');
      return;
    }
    let focusTimer: number | undefined;
    // Only auto-focus the search input on non-touch desktop screens; on mobile, popping up the
    // virtual keyboard immediately obscures the scrollable bottom sheet options.
    const isCoarseMobile =
      document.documentElement.clientWidth <= 720 ||
      window.matchMedia('(pointer: coarse)').matches;
    if (showSearch && !isCoarseMobile) {
      focusTimer = window.setTimeout(() => inputRef.current?.focus({ preventScroll: true }), 20);
    }
    function onDocClick(e: MouseEvent) {
      const target = e.target as Node;
      if (
        triggerRef.current?.contains(target) ||
        menuRef.current?.contains(target)
      ) {
        return;
      }
      closeMenu(false);
    }
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        e.preventDefault();
        closeMenu(true);
      }
    }
    function onReposition() {
      computePosition();
    }
    function onScroll(e: Event) {
      if (e.target instanceof Node && menuRef.current?.contains(e.target)) return;
      computePosition();
    }
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKeyDown);
    window.addEventListener('resize', onReposition);
    window.visualViewport?.addEventListener('resize', onReposition);
    window.visualViewport?.addEventListener('scroll', onReposition);
    window.addEventListener('scroll', onScroll, true);
    return () => {
      if (focusTimer) window.clearTimeout(focusTimer);
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('resize', onReposition);
      window.visualViewport?.removeEventListener('resize', onReposition);
      window.visualViewport?.removeEventListener('scroll', onReposition);
      window.removeEventListener('scroll', onScroll, true);
    };
  }, [open, showSearch, computePosition, onSearchChange, closeMenu]);

  useEffect(() => {
    if (!open || activeIndex < 0) return;
    const list = listRef.current;
    const el = list?.querySelector<HTMLElement>(`[data-option-index="${activeIndex}"]`);
    if (!list || !el) return;
    const listRect = list.getBoundingClientRect();
    const elRect = el.getBoundingClientRect();
    if (elRect.top < listRect.top) {
      list.scrollTop -= listRect.top - elRect.top;
    } else if (elRect.bottom > listRect.bottom) {
      list.scrollTop += elRect.bottom - listRect.bottom;
    }
  }, [open, activeIndex]);

  const portalMenu =
    typeof document !== 'undefined'
      ? createPortal(
          <AnimatePresence>
            {open && coords && (
              <>
                {coords.isMobile && (
                  <motion.div
                    className="cselect-mobile-backdrop"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.14 }}
                    onClick={() => setOpen(false)}
                  />
                )}
                <motion.div
                  ref={menuRef}
                  className={`cselect-menu ${coords.isMobile ? 'cselect-menu-mobile' : 'cselect-menu-desktop'}`}
                  role="listbox"
                  aria-label={ariaLabel}
                  style={{
                    top: coords.top,
                    bottom: coords.isMobile ? `calc(${coords.bottom}px + env(safe-area-inset-bottom))` : coords.bottom,
                    maxHeight: coords.isMobile ? `calc(${coords.maxHeight}px - env(safe-area-inset-bottom))` : coords.maxHeight,
                    left: coords.left,
                    width: coords.width,
                    transformOrigin: coords.origin,
                  }}
                  initial={
                    coords.isMobile
                      ? { opacity: 0, y: 18 }
                      : { opacity: 0, y: coords.bottom !== undefined ? 4 : -4, scale: 0.97 }
                  }
                  animate={{ opacity: 1, y: 0, scale: 1 }}
                  exit={
                    coords.isMobile
                      ? { opacity: 0, y: 14 }
                      : { opacity: 0, y: coords.bottom !== undefined ? 4 : -4, scale: 0.97 }
                  }
                  transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
                >
                  {coords.isMobile && (
                    <div className="cselect-sheet-head">
                      <span className="cselect-sheet-grab" aria-hidden="true" />
                      <div className="cselect-sheet-title-row">
                        <span className="cselect-sheet-title">{ariaLabel || placeholder}</span>
                        <button
                          type="button"
                          className="cselect-sheet-close"
                          aria-label="关闭"
                          onClick={() => closeMenu(false)}
                        >
                          <X size={16} />
                        </button>
                      </div>
                    </div>
                  )}
                  {showSearch && (
                    <div className="cselect-search">
                      <Search size={13} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                      <input
                        ref={inputRef}
                        value={filter}
                        onChange={(e) => updateFilter(e.target.value)}
                        onKeyDown={onSearchKeyDown}
                        placeholder={searchPlaceholder}
                        aria-label={searchPlaceholder}
                        aria-controls={listId}
                        aria-activedescendant={activeIndex >= 0 ? `${baseId}-opt-${activeIndex}` : undefined}
                        className="cselect-search-input"
                      />
                      {loading && <span className="cselect-search-spinner" aria-label="正在搜索" />}
                    </div>
                  )}
                  <div className="cselect-list" id={listId} ref={listRef}>
                    {filtered.length === 0 ? (
                      <div className="cselect-empty">无匹配项</div>
                    ) : (
                      filtered.map((opt, idx) => {
                        const isActive = opt.value === value;
                        const isHighlighted = idx === activeIndex;
                        return (
                          <button
                            key={opt.value}
                            id={`${baseId}-opt-${idx}`}
                            data-option-index={idx}
                            type="button"
                            role="option"
                            aria-selected={isActive}
                            aria-disabled={opt.disabled || undefined}
                            disabled={opt.disabled}
                            tabIndex={-1}
                            className={`cselect-option ${isActive ? 'active' : ''} ${isHighlighted ? 'highlighted' : ''} ${opt.disabled ? 'is-disabled' : ''}`}
                            onPointerDown={() => {
                              pointerSelectRef.current = true;
                            }}
                            onMouseDown={(e) => e.preventDefault()}
                            onMouseEnter={() => {
                              if (!opt.disabled) setActiveValue(opt.value);
                            }}
                            onClick={() => {
                              const restoreFocus = !pointerSelectRef.current;
                              pointerSelectRef.current = false;
                              onChange(opt.value);
                              closeMenu(restoreFocus);
                            }}
                          >
                            <span className="cselect-option-label">{opt.label}</span>
                            <span className="cselect-option-right">
                              {opt.meta !== undefined && (
                                <span className="cselect-option-meta tabular">{opt.meta}</span>
                              )}
                              {isActive && <Check size={13.5} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />}
                            </span>
                          </button>
                        );
                      })
                    )}
                  </div>
                </motion.div>
              </>
            )}
          </AnimatePresence>,
          document.body
        )
      : null;

  return (
    <div className={`cselect-wrap${className ? ` ${className}` : ''}`}>
      <button
        ref={triggerRef}
        type="button"
        className={`cselect-trigger ${open ? 'open' : ''} ${highlightWhenSet && value ? 'has-value' : ''}`}
        onClick={() => (open ? closeMenu(false) : openMenu())}
        onKeyDown={onTriggerKeyDown}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={open && activeIndex >= 0 ? `${baseId}-opt-${activeIndex}` : undefined}
        aria-label={ariaLabel}
        title={selected?.label ?? placeholder}
      >
        <span className="cselect-trigger-label">{selected?.label ?? placeholder}</span>
        <ChevronDown size={13.5} className={`cselect-chevron ${open ? 'rotated' : ''}`} />
      </button>
      {portalMenu}
    </div>
  );
}
