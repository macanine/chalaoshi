# 查老师 Pro · 生产部署手册

本目录提供开箱即用的多阶段容器构建（前后端一体打包 + PostgreSQL 17 + Redis 7 + 可选 Caddy 自动 HTTPS）。

## 1. 首次部署

```bash
cd deploy
cp .env.example .env
# 编辑 .env，务必修改 POSTGRES_PASSWORD / ADMIN_PASSWORD / VOTER_HASH_SALT
vim .env
```

将 `DOMAIN` 改为实际域名。规范链接和站点地图默认使用 `https://${DOMAIN}`，也可以在 `SITE_URL` 指定完整的对外访问地址。部署后检查 `/robots.txt` 和 `/sitemap.xml`，并将站点地图提交给搜索引擎。

浏览器首次访问时会静默校验校园网，验证成功后保留 365 天的 HttpOnly 凭据。使用满 30 天后再次访问会自动续期。清除站点数据或更换浏览器后需要重新连接校园网。数据库备份包含签名密钥，请限制备份文件的访问权限。独立运行 Go 默认不信任代理头，Compose 使用可信反代。

### 方案 A：使用内置 Caddy 自动签发 HTTPS 证书（推荐）

确保 `DOMAIN` 的 A/AAAA 记录已解析到服务器公网 IP，并放行 80 / 443 端口：

```bash
docker compose --profile https up -d --build
```

### 方案 B：前置已有 Nginx / Cloudflare Tunnel

默认 `api` 仅绑定 `127.0.0.1:8080`。仅在可信代理会清理或覆盖客户端传入的 `CF-Connecting-IP`、`X-Forwarded-For` 和 `X-Real-IP` 时启用 `TRUST_PROXY=true`。直接对外监听时必须设置 `TRUST_PROXY=false`，以免访客伪造校园网地址。内置 Caddy 按直连访客配置，前置 CDN 时需单独配置可信代理。

```bash
docker compose up -d --build
```

检查服务健康状态：

```bash
docker compose ps
curl -s http://127.0.0.1:8080/api/health
```

---

## 2. 迁移本地已抓取的数据库（推荐，免重复爬取）

如果你已在本地抓完源站数据，直接导出压缩 dump 并导入生产库：

```bash
# 本地机器导出
pg_dump -Fc --no-owner --no-acl -d chalaoshi -f chalaoshi.dump

# 上传到服务器后导入 Docker PostgreSQL
cd deploy
docker compose exec -T postgres pg_restore \
  -U chalaoshi -d chalaoshi --clean --if-exists --no-owner --no-acl < chalaoshi.dump

# 重启 API 以刷新内存缓存
docker compose restart api
```

---

## 3. 在容器内运行全量 / 增量源站抓取

无需在服务器安装 Go，直接复用已构建镜像的 `chalaoshi-seed`：

```bash
cd deploy
docker compose --profile seed run --rm seeder -start-tid 1 -end-tid 11200 -workers 6 -rps 4.5
```

断点状态自动保存在 `crawl_checkpoints` 表，中断后重跑会自动跳过已完成条目。

---

## 3.1 上游多活：Workers 反代 + DNS 防污染

`chalaoshi.de` 在国内校园网直连会被 TLS / HTTP RST。整套上游链路分两层兜底：

1. **Cloudflare Workers 反代**（`deploy/cloudflare-upstream/`）：Go 端把 Worker 域名排在所有上游最前面，直连源站只作为兜底。部署与变量说明见 `deploy/cloudflare-upstream/README.md`，本地自测 `node test.mjs`。
2. **DNS 防污染与保活**（Go 内置，无需额外服务）：
   - 多个 DoH 提供方（AliDNS / DNSPod / Cloudflare / Google）并行解析并投票，DoH 端点走已知 bootstrap IP 直连，不依赖可能被污染的系统 DNS。
   - 自动丢弃私网、loopback、fake-IP（`198.18.0.0/15`）等无效地址。
   - 每个候选 IP 都要通过 **TLS 握手 + 证书校验**（SNI 为上游域名），被污染的 IP 会被淘汰。
   - 后台按 `UPSTREAM_DNS_REFRESH_MS` 增量刷新、按 `UPSTREAM_DNS_HEALTH_MS` 复检保活；失败 IP 进入冷却窗口，不会每次请求都重拨。
   - 命中 Cloudflare 网段时自动加入 `UPSTREAM_PREFERRED_IPS` 优选 IP 候选池，每个优选 IP 使用独立连接池，失败自动换 IP。

相关环境变量见 `.env.example` 的「上游 DNS 防污染 / 保活 / Cloudflare 优选 IP」一节。运行状态可从健康检查读取：

```bash
curl -s http://127.0.0.1:8080/api/health | python3 -m json.tool
```

`upstream.dns.providers` 显示各 DoH 提供方健康度，`upstream.dns.hosts` 显示每个上游域名的候选 IP、投票数、选中 IP、延迟与淘汰原因。

---

## 4. 隐藏运营管理台

- 入口：`https://<你的域名>/_ops`（前台无任何公开入口链接）
- 口令：`.env` 中的 `ADMIN_PASSWORD`
- 认证：`HttpOnly + SameSite=Strict + Secure` 签名 Cookie（24 小时过期），登录口自带防爆破限流。

---

## 5. 每日定时备份 PostgreSQL（建议加入 crontab）

```bash
mkdir -p /var/backups/chalaoshi
# 每天凌晨 03:30 备份并保留最近 14 天
30 3 * * * cd /path/to/chalaoshi/deploy && docker compose exec -T postgres pg_dump -Fc -U chalaoshi chalaoshi > /var/backups/chalaoshi/chalaoshi_$(date +\%F).dump && find /var/backups/chalaoshi -name '*.dump' -mtime +14 -delete
```
