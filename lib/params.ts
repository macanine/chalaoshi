/**
 * 页面 searchParams 归一化。
 * App Router 里同名查询参数出现多次时(如 ?q=a&q=b), 值类型是 string[], 而不是 string;
 * 直接当字符串用(trim/encodeURIComponent)会在服务端渲染时抛错并整页 500。
 * 这里统一取第一个值, 语义与 URLSearchParams.get() 一致。
 */
export function firstParam(value: string | string[] | undefined): string {
  if (Array.isArray(value)) return value[0] ?? '';
  return value ?? '';
}
