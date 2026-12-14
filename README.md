# Flower Bot

Flower Bot 是 Dotty 的 Laravel for Go 重构版本。后端、认证、AI 编排、后台 worker 与静态页面都由
同一个 Go 二进制提供，浏览器 UI 使用 Inertia + React + Vite；生产运行不依赖 Next.js。

## 架构

```text
浏览器
  → Laravel for Go（Inertia 页面 + /api/browser/v1 + CSRF/Session）
  → DeepSeek / SearXNG / SMTP / GitHub / Telegram / Slack / Docker 沙箱
  → PostgreSQL（保留原有 Dotty 表、函数、触发器和 pg-boss 队列）

后台进程
  → ./app worker
  → pg-boss bot-run 队列 + 到期例行任务
```

Go 进程负责：

- 使用原有 PostgreSQL 表结构的工作空间、办公快照、Bot、任务、审批、例行任务和设置。
- 邮箱密码注册、确认密码、邮箱验证、登录、退出和加密 Cookie Session。
- DeepSeek 流式聊天、工具循环、后台 `bot-run` Agent、失败重试和委派链汇报。
- pg-boss 兼容入队、立即运行例行任务、重试任务、到期调度和去重。
- SearXNG 搜索、网页提取、SMTP 邮件、GitHub App、代码沙箱与审批门禁。
- Telegram 与 Slack 的 OAuth、webhook 验签、消息路由、审批按钮和任务结果通知。
- PostgreSQL `LISTEN/NOTIFY` → SSE 实时事件。
- Prometheus 指标 `/metrics` 与内存限流。

Composio 连接器没有迁移，相关操作会明确返回“未迁移”；GitHub App、SMTP、搜索和代码沙箱使用
Go 原生实现。

## 项目截图

### 办公室

![办公室与 Bot 聊天面板](docs/screenshots/office.png)

### 创建工作空间

![创建工作空间](docs/screenshots/create-workspace.png)

### 任务看板

![任务看板与任务详情](docs/screenshots/task-board.png)

### 添加 Bot

![添加 Bot 配置面板](docs/screenshots/add-bot.png)

## 本地开发

要求：

- Go 1.27+
- Node.js 22+
- PostgreSQL 13+

配置 `.env`：

```bash
cp .env.example .env
```

首次运行前，先为应用密钥、PostgreSQL 连接和 DeepSeek API Key 填入可用值。使用数据库缓存时，运行迁移以创建应用所需的表：

```bash
go run . migrate
```

如果连接的是已有 Dotty 数据库，先运行 `go run . migrate:status` 检查迁移状态；不要对包含现有数据的数据库运行 `migrate:fresh`。

最少的核心配置：

```dotenv
APP_URL=http://localhost:8000
DATABASE_URL=postgresql://dotty:password@127.0.0.1:5432/dotty
DEEPSEEK_API_KEY=...
DEEPSEEK_BASE_URL=https://api.deepseek.com
```

启动 Web、后台 worker 和 Vite：

```bash
npm ci
npm run dev
```

`npm run dev` 会同时启动三个进程：Go Web 服务、Go 队列 worker 和 Vite 开发服务器。开发期间保持该终端运行；停止时按 Ctrl+C。只有 Web 服务在运行时，入队任务会留在队列中，不会被处理。

也可以分开运行：

```bash
npm run dev:vite         # Vite 前端开发服务器
go run .                 # Go Web 服务，默认 http://127.0.0.1:8000
go run . worker          # 后台 Agent worker
```

分开运行时，需要在两个终端分别启动 `go run .` 和 `go run . worker`；如果开发前端，再用第三个终端运行 `npm run dev:vite`。

本地 PostgreSQL 尚未创建 Laravel 缓存表时，可临时用进程内缓存运行 Web 和 worker：

```bash
CACHE_STORE=memory go run .
CACHE_STORE=memory go run . worker
```

`memory` 缓存只在各自进程内有效，重启后清空，不适合作为多进程或生产环境的共享缓存。长期使用数据库缓存时，应先确认迁移状态并完成所需迁移。

已有 Dotty 数据库可以直接使用。新数据库先执行上面的 `go run . migrate`，再按需填充初始数据。不要在已有数据的数据库上执行 `migrate:fresh`，它会删除表和数据。

健康检查地址为 `http://127.0.0.1:8000/up`。任务处理依赖 worker 常驻运行；生产环境应使用 systemd 或容器编排保持 Web 与 worker 进程运行。

## 前端

前端源码位于 `resources/js`，由 Laravel Vite 插件构建到 `public/build`：

```bash
npm run types:check
npm run build
```

构建产物是普通静态资源，由 Go 进程直接提供，不启动 Node.js 服务，也不需要 `.next` 目录。

## 渠道

### Telegram

设置 `TELEGRAM_BOT_TOKEN`、`TELEGRAM_BOT_USERNAME`、
`TELEGRAM_WEBHOOK_SECRET_TOKEN` 和公网 HTTPS 地址 `CHAT_PUBLIC_URL`。把 Telegram webhook 指向：

```text
https://你的域名/api/webhooks/telegram
```

在网页的“设置 → 渠道”生成一次性关联链接，然后在 Telegram 中打开并发送 `/start`。关联后可直接
发消息，审批与提问卡片支持按钮操作。

### Slack

设置 `SLACK_CLIENT_ID`、`SLACK_CLIENT_SECRET`、`SLACK_SIGNING_SECRET` 与
`SLACK_ENCRYPTION_KEY`（32 字节的 64 位十六进制或 Base64）。Slack Event Subscriptions 与
Interactivity 共用：

```text
https://你的域名/api/webhooks/slack
```

Slack OAuth 回调地址为：

```text
https://你的域名/api/slack/oauth
```

安装入口是 `/api/slack/install?workspace=<workspace-id>`。

## 代码沙箱

代码沙箱只使用 Docker：

```bash
CONTAINER_BIN=docker deploy/sandbox/build.sh
```

在 `.env` 中设置 `SANDBOX_ENABLED=true`。worker 通过 Docker 启动无网络容器，在临时克隆的仓库
中编辑和测试代码，然后推送 `dotty/*` 分支并创建草稿 PR。需要 Docker daemon 与 GitHub App 权限。
沙箱目录默认使用系统临时目录；如果 worker 本身也运行在容器中，需要把宿主目录同时挂载到 worker
和 Docker daemon 可见的相同路径，并在 `.env` 中设置 `DOTTY_SANDBOX_ROOT`。

## 部署

- systemd、Caddy、SearXNG：见 [deploy/README.md](deploy/README.md)
- Kubernetes、Prometheus、Grafana、Loki：见 [k8s/README.md](k8s/README.md)
- 容器镜像：根目录 `Dockerfile` 使用多阶段构建，最终镜像只保留 Go 二进制、静态资源和运行所需工具。

## 验证

```bash
DATABASE_URL="<postgresql-url>" go test ./...
go vet ./...
npm run types:check
npm run build
```

启动后检查：

```bash
curl -fsS http://localhost:8000/up
curl -fsS http://localhost:8000/api/metrics
```

测试会创建独立的临时数据库，不会修改现有 Dotty 数据。
