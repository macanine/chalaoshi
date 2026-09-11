import { NextResponse, type NextRequest } from 'next/server';

const VERCEL_HOST = 'chalaoshi.vercel.app';
const CANONICAL_HOST = 'chalaoshi.xhuya.cn';

/** 只对页面与 API 生效, 跳过静态资源: 给图片/JS/CSS/PWA 文件跑中间件没有意义,
 *  只会给每个资源请求多一次边缘调用(Cloudflare 部署下 middleware 还会打进同一个 worker)。 */
export const config = {
  matcher: [
    '/((?!_next/static|_next/image|favicon\\.ico|icon\\.png|icon-\\d+\\.png|icon\\.svg|manifest\\.webmanifest|skills/).*)',
  ],
};

/** 取请求的真实主机名。nextUrl.hostname 会被本地开发服务器归一化成 localhost, 线上才反映真实域名;
 *  Host 头在各平台都保留原始主机, 用它判断才能本地/线上行为一致。优先 Host(Host 由客户端指定、
 *  无法用别的头绕过重定向), 再退回 x-forwarded-host 以兼容把 Host 改写成回源主机的 CDN。
 *  (此处只用于与本项目自己的域名常量比对, 不做任何安全判断。) */
function requestHostname(req: NextRequest): string {
  const raw = req.headers.get('host') ?? req.headers.get('x-forwarded-host') ?? req.nextUrl.hostname;
  return raw.split(',')[0].trim().replace(/:\d+$/, '').toLowerCase();
}

export function middleware(req: NextRequest) {
  if (requestHostname(req) !== VERCEL_HOST) return NextResponse.next();

  const url = req.nextUrl.clone();
  url.protocol = 'https:';
  url.hostname = CANONICAL_HOST;
  url.port = '';

  return NextResponse.redirect(url, 308);
}
