# Cloudflare Workers 上游反代

`chalaoshi.de` 在国内校园网直连会被 TLS / HTTP RST，但 Cloudflare 边缘节点可以正常回源。这个 Worker 就是给 Go 后端用的**上游中转站**：Go 端把 Worker 域名放进上游池第一顺位，直连源站只作为兜底。

## 路由

| 请求路径 | 回源 |
|---|---|
| `/search?...`、`/t/:tid/`、`/` 等页面路径 | `ORIGIN_WEB` → `ORIGIN_WEB_FALLBACKS` |
| `/gpa...`、`/comments/...`、`/api/...` | `ORIGIN_API` → `ORIGIN_API_FALLBACKS` |
| `/__health` | 不回源，直接返回配置摘要（无需 token） |

只接受 `GET` / `HEAD`，其余方法返回 `405`。

## 回退规则

按顺序尝试每个源站，遇到下列情况立即切到下一个：

- HTTP `403` / `408` / `429` / `5xx`
- 返回额度用尽页、Cloudflare 挑战页或拦截页（HTTP 200 但内容是拦截提示）
- 空响应体
- 连接失败或超过 `ORIGIN_TIMEOUT_MS`
- HTTP `404` 默认**不**回退（避免把「老师不存在」误判成源站故障）；需要时设 `FALLBACK_ON_404=true`

全部源站失败时返回 `502`，响应体列出每次尝试的 `origin` / `status` / `reason`。

## 安全

- 设置 `PROXY_TOKEN` secret 后，除 `/__health` 外所有请求都必须带 `X-Upstream-Token`，常量时间比较。
- `X-Upstream-Token`、`Cookie`、`Authorization` 以及所有 `cf-*` / `X-Forwarded-*` 请求头**不会**转发给源站。
- 响应里的 `Set-Cookie` / `Cookie` 与 hop-by-hop 头会被剥离，响应统一 `cache-control: no-store`。
- 响应头 `X-Upstream-Origin` 与 `X-Upstream-Attempts` 便于排查实际命中的源站。

## 部署

```bash
cd deploy/cloudflare-upstream
corepack pnpm exec wrangler login          # 首次
corepack pnpm exec wrangler secret put PROXY_TOKEN   # 建议开启
corepack pnpm exec wrangler deploy
```

本地自测（不需要 Cloudflare 账号）：

```bash
cd deploy/cloudflare-upstream
node test.mjs
```

### 自定义域名

`*.workers.dev` 在国内校园网经常直连超时，**建议绑定自定义域名**并套 Cloudflare CDN：

```bash
corepack pnpm exec wrangler domains add <你的子域名>
```

绑定后在 Go 端配置：

```bash
CHALAOSHI_WORKER_BASE=https://<你的子域名>
CHALAOSHI_WORKER_TOKEN=<与 PROXY_TOKEN 相同的值>
```

Worker 域名会自动排在 Web 与 API 上游列表最前面，直连源站作为后续兜底。

## 变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `ORIGIN_WEB` | `https://chalaoshi.de` | 页面主源站 |
| `ORIGIN_WEB_FALLBACKS` | `https://dahua309.uk` | 页面备用源站，逗号分隔 |
| `ORIGIN_API` | `https://api.chalaoshi.de` | API 主源站 |
| `ORIGIN_API_FALLBACKS` | `https://api.dahua309.uk` | API 备用源站，逗号分隔 |
| `ORIGIN_TIMEOUT_MS` | `8000` | 单个源站超时 |
| `FALLBACK_ON_404` | `false` | 404 是否也回退 |
| `PROXY_TOKEN` | 空 | secret，留空则不校验 |
