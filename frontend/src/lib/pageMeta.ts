import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';

function readSiteOrigin(): string {
  try {
    const canonical = document.querySelector<HTMLLinkElement>('link[rel="canonical"]');
    if (canonical?.href) return new URL(canonical.href).origin;
  } catch {
    // A malformed server-injected canonical must not break module initialisation.
  }
  return location.origin;
}

const siteOrigin = readSiteOrigin();
let serverPage = document.querySelector('meta[name="robots"]') ? location.pathname + location.search : null;

function setMeta(name: string, content: string) {
  const attr = name.startsWith('og:') ? 'property' : 'name';
  const tag = document.querySelector<HTMLMetaElement>(`meta[${attr}="${name}"]`) ?? document.createElement('meta');
  tag.setAttribute(attr, name);
  tag.content = content;
  if (!tag.isConnected) document.head.appendChild(tag);
}

export function usePageMeta(title: string, description: string, noIndex = false) {
  const { pathname, search } = useLocation();
  useEffect(() => {
    if (serverPage === pathname + search) return;
    serverPage = null;
    const url = siteOrigin + pathname;
    document.title = title;
    if (description) setMeta('description', description);
    setMeta('robots', noIndex ? 'noindex, follow' : 'index, follow');
    const link = document.querySelector<HTMLLinkElement>('link[rel="canonical"]') ?? document.createElement('link');
    const schema = document.querySelector<HTMLScriptElement>('script[type="application/ld+json"]') ?? document.createElement('script');
    if (pathname === '/_ops') {
      link.remove();
      schema.remove();
      document.querySelectorAll('meta[property^="og:"],meta[name="twitter:card"]').forEach((tag) => tag.remove());
      setMeta('robots', 'noindex, nofollow, nosnippet');
      return;
    }
    link.rel = 'canonical';
    link.href = url;
    if (!link.isConnected) document.head.appendChild(link);
    setMeta('og:title', title);
    if (description) setMeta('og:description', description);
    setMeta('og:url', url);
    setMeta('og:type', 'website');
    setMeta('og:site_name', '查老师 Pro');
    setMeta('og:locale', 'zh_CN');
    setMeta('og:image', siteOrigin + '/icon.png');
    setMeta('twitter:card', 'summary');
    schema.type = 'application/ld+json';
    schema.textContent = JSON.stringify({
      '@context': 'https://schema.org', '@type': pathname === '/' ? 'WebSite' : 'WebPage',
      name: pathname === '/' ? '查老师 Pro' : title, url, ...(description ? { description } : {}), inLanguage: 'zh-CN',
    });
    if (!schema.isConnected) document.head.appendChild(schema);
  }, [title, description, noIndex, pathname, search]);
}
