/**
 * 意图预取: 指针在链接上停留(桌面悬停)、按下、或用键盘聚焦的瞬间, 预取该页面进入后会立刻
 * 请求的接口, 并把结果写进 clientCache。
 *
 * 为什么要写 clientCache 而不只是靠浏览器 HTTP 缓存: 详情页首屏 3 至 7 秒的等待几乎全在上游,
 * 而这三种响应恰是详情页/绩点页进入后必然要用的数据。只预热 HTTP 缓存的话, 组件挂载后仍会
 * 先渲染一帧骨架屏再命中缓存——用户看得到闪烁。直接把解析好的数据放进 clientCache,
 * 命中时第一次渲染就是成品内容。
 *
 * 三条克制原则, 避免把「优化」变成对上游的额外压力:
 * 1. 只预取列表里排最前的少数几条(优先取前几条即可, 后面的等真正点击时不迟);
 * 2. 全局配额 + 单飞: 同一 URL 只请求一次, 页面生命周期内最多 8 次;
 * 3. 尊重 Save-Data: 省流模式一律不预取。
 *
 * 注意: 这里的 URL 必须是页内相对路径(如 /api/teacher/1902)。跨域 URL 带 CORS 限制,
 * 读取响应体可能失败, 此时只预热 HTTP 缓存, 不写 clientCache。
 */

import { cacheKeyForApiUrl } from './prefetchKeys';
import { clientCacheSet } from './clientCache';

const MAX_PREFETCHES = 8;
const MIN_HOVER_MS = 90;
/** 预取结果的客户端存活时间: 比组件自身的 CACHE_TTL 短, 保证真正打开时还会再校验一次新鲜度 */
const PREFETCH_TTL_MS = 60_000;

let budget = MAX_PREFETCHES;
const done = new Set<string>();
let listenersBound = false;

/** 逐个挂载的事件监听器不算贵, 但悬停/按下/聚焦任意一个目标都只应注册一次 */
function bindGlobalListeners(): void {
  if (listenersBound || typeof document === 'undefined') return;
  listenersBound = true;

  // 触摸端没有悬停: 在 touchstart 就预取, 到点击生效前通常还有几百毫秒
  document.addEventListener(
    'touchstart',
    (e) => {
      const target = targetLink(e.target);
      if (target) trigger(target);
    },
    { passive: true, capture: true }
  );

  // 键盘用户: 焦点落到链接上等同于"打算打开"
  document.addEventListener(
    'focusin',
    (e) => {
      const target = targetLink(e.target);
      if (target) trigger(target);
    },
    { passive: true }
  );
}

function targetLink(node: EventTarget | null): Element | null {
  return node instanceof Element ? node.closest('[data-prefetch-url]') : null;
}

function canPrefetch(): boolean {
  if (typeof navigator === 'undefined') return false;
  const connection = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
  return !connection?.saveData;
}

function trigger(link: Element): void {
  const url = link.getAttribute('data-prefetch-url');
  if (url) prefetch(url);
}

/** 由搜索/绩点列表调用: 只有排在前面且预算未耗尽的卡片才注册悬停预取。
 *  注意调用方要传对象 ref(useRef), 不能传 ref 回调: next/link 是 forwardRef 组件,
 *  <Link ref={...}> 会被 forwardRef 吞掉, 见 lib/useHoverPrefetch.ts 的说明。 */
export function armHoverPrefetch(link: HTMLElement | null | undefined, url: string, index: number): void {
  if (!link || index >= MAX_PREFETCHES || !canPrefetch()) return;
  bindGlobalListeners();

  let timer: ReturnType<typeof setTimeout> | null = null;
  const clear = () => {
    if (timer === null) return;
    clearTimeout(timer);
    timer = null;
  };

  link.addEventListener('pointerenter', () => {
    if (timer !== null) return;
    timer = setTimeout(() => {
      timer = null;
      prefetch(url);
    }, MIN_HOVER_MS);
  });
  for (const event of ['pointerleave', 'pointercancel', 'click']) {
    link.addEventListener(event, clear);
  }
}

/** 立即预取(已打开的新标签页点击、触摸按下、键盘聚焦走这里)。返回是否真的发出了请求。 */
export function prefetch(url: string): boolean {
  if (done.has(url) || budget <= 0 || !canPrefetch()) return false;

  // 先记账再发请求: 同一 URL 的后续调用被单飞挡住, 预算也只在成功排队时扣减
  done.add(url);
  budget -= 1;

  void fetch(url, { priority: 'low' as RequestInit['priority'] })
    .then(async (res) => {
      if (!res.ok) return;
      // 该 URL 对应哪个缓存键由调用方注册(见 registerPrefetchKey); 未注册时不写缓存
      const key = cacheKeyForApiUrl(url);
      if (!key) return;
      const data = await res.json().catch(() => null);
      if (data !== null && typeof data === 'object') clientCacheSet(key, data, PREFETCH_TTL_MS);
    })
    .catch(() => {
      // 预取失败不提示、不重试: 用户真正点击时由页面自己再取一次
    });
  return true;
}
