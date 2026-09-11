/**
 * 环境变量读取工具。
 * 所有配置都必须在请求时读取(不能模块级缓存): Cloudflare Worker 的 env->process.env
 * 填充发生在 worker 初始化之后, 模块加载时读会拿到空值而落到默认值。
 */

/** 读取数值型环境变量; 未设置、空白或非有限数返回 null, 由调用方回退到默认值。
 *  留空必须按"未设置"处理: Cloudflare dashboard 里留空的变量会注入空串, 而 Number('') === 0
 *  会把 TTL 静默变成 0(等于关掉缓存)、把冷却期变成 0(等于关掉熔断)、把限流上限变成 0(等于关掉限流)。 */
export function numEnv(name: string): number | null {
  const raw = process.env[name];
  if (raw === undefined || raw.trim() === '') return null;
  const value = Number(raw);
  return Number.isFinite(value) ? value : null;
}
