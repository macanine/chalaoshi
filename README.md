# 查老师 Pro

浙江大学匿名教评与课程绩点查询平台（`chalaoshi.de` 非官方镜像），提供老师搜索、详情评价、课程绩点对比、开放 JSON API 与选课规划 Agent Skill。

- **线上地址**：[chalaoshi.xhuya.cn](https://chalaoshi.xhuya.cn)
- **后端（`backend/`）**：Go 1.24 + PostgreSQL（`pg_trgm`），内置上游多活（DoH 防污染、TLS 校验、优选 IP）、增量同步、内存/Redis 缓存、校园网 IP 写门禁与隐藏管理台 `/_ops`。
- **前端（`frontend/`）**：Vite 6 + React 19 + React Router + TanStack Query SPA，构建产物由 Go 直接托管。
- **部署（`deploy/`）**：Docker Compose 与 Cloudflare Workers 上游反代，详见 [deploy/README.md](deploy/README.md)。
- **兼容旧版**：仓库根目录仍保留旧的 Next.js 15 应用，用于 Vercel / Cloudflare Workers 部署（说明见 [CLOUDFLARE_DEPLOY.md](CLOUDFLARE_DEPLOY.md)）。

## 本地运行

```bash
# 1. 构建前端
cd frontend && corepack pnpm install && corepack pnpm build

# 2. 启动 Go 后端
cd ../backend
DATABASE_URL=postgres://localhost:5432/chalaoshi?sslmode=disable \
  STATIC_DIR=../frontend/dist \
  SKILLS_DIR=../public/skills \
  go run ./cmd/server
```

前端开发热更新：

```bash
cd frontend && VITE_API_PROXY=http://127.0.0.1:8080 corepack pnpm dev
```

## 验证命令

```bash
cd backend && gofmt -l . && go vet ./... && go test -race ./...
cd frontend && corepack pnpm exec tsc --noEmit && corepack pnpm build
```

## 常用页面与 API

- 页面：`/`（查老师）、`/course`（查绩点）、`/teacher/:tid`（老师详情与评价）、`/docs`（API 文档与 Agent Skill）
- 公开只读 API（JSON，含 CORS）：
  - `GET /api/search?q=<姓名或拼音>`
  - `GET /api/teacher/:tid`
  - `GET /api/comments/:tid?sort=time|rate&limit=20&offset=0`
  - `GET /api/gpa?course=<课程名>`
  - `GET /api/v2/suggest?q=<关键词>&limit=8`
  - `GET /api/v2/discover`
  - `GET /api/v2/courses/:name`
  - `GET /api/recent` · `GET /api/health`

## AI 排课 Skill

`/skills/course-schedule-planner/SKILL.md` 可供兼容 Agent Skills 的 AI 工具读取，结合历史绩点与近期评价生成无冲突课表；在 `/docs` 页面点击「复制给 AI 安装」即可使用。

> 数据来自匿名评价与公开源站，存在幸存者偏差与时效性，仅供参考。
