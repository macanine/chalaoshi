'use client';

import { useEffect, useRef } from 'react';
import { armHoverPrefetch, prefetch } from './prefetch';

/**
 * 把「悬停/聚焦/按下即预取」挂到 next/link 渲染出的 <a> 上。
 *
 * 不能写成 <Link ref={(el) => armHoverPrefetch(el, ...)}>: next/link 是 forwardRef 组件,
 * 传进去的 ref 会被 forwardRef 消费掉, 既不会作为普通 prop 透传到 restProps(所以回调
 * 永远拿不到元素, 悬停预取静默失效), 又在 React 19 的类型里被声明成合法写法, tsc 发现不了。
 * 这里改成在 effect 里拿 ref.current, 元素一定是渲染完成后的真实节点。
 *
 * 传 url 时额外挂原生 pointerenter: touchstart / focusin 由 lib/prefetch.ts 里的
 * document 级委托处理, 每个链接各挂一个监听器只为悬停计时。
 */
export function useHoverPrefetch<T extends HTMLElement>(
  url: string,
  index: number
): React.RefObject<T | null> {
  const ref = useRef<T | null>(null);

  useEffect(() => {
    armHoverPrefetch(ref.current, url, index);
  }, [url, index]);

  return ref;
}

/** 新标签页打开的链接(详情页的课程 chip): 不会再回到本页, 按下即预取。
 *  与 useHoverPrefetch 配合使用, 返回的事件处理器直接铺在 Link 上。 */
export function prefetchOnPointerDown(url: string): { onPointerDown: () => void } {
  return { onPointerDown: () => prefetch(url) };
}
