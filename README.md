# Flower Bot

Flower Bot 是 Dotty 的 Laravel for Go 重构版本。后端、认证、AI 编排、后台 worker 与静态页面都由
同一个 Go 二进制提供，浏览器 UI 使用 Inertia + React + Vite；生产运行不依赖 Next.js。

## 架构

```text
浏览器
  → Laravel for Go（Inertia 页面、表单与局部重载 + CSRF/Session + Reverb WebSocket）
  → DeepSeek / SearXNG / Laravel Mail（qq / email / Resend / SES）/ GitHub / 企业微信 / 钉钉 / 飞书 / Docker 沙箱
  → PostgreSQL（由 Laravel for Go 模型与迁移管理，配合框架数据库队列与缓存）

后台进程
  → ./app queue:work
  → ./app schedule:work
  → ./app reverb:start
```

Go 进程负责：

- 使用 Laravel for Go 模型和迁移管理工作空间、办公快照、Bot、任务、审批、例行任务和设置。
- 邮箱密码注册、确认密码、邮箱验证、登录、退出和加密 Cookie Session。
- DeepSeek 流式聊天、工具循环、后台 `bot-run` Agent、失败重试和委派链汇报。
- Laravel for Go Queue、Schedule 驱动的任务入队、并发控制、重试、例行任务与去重。
- SearXNG 搜索、网页提取、Laravel for Go 邮件（含 QQ 邮箱 SMTP transport）、GitHub App、代码沙箱与审批门禁。
- 企业微信、钉钉与飞书群机器人推送，包括任务完成报告、审批待办、提问和权限申请提醒。
- Laravel Event + Reverb 私有频道广播，浏览器通过 Laravel Echo 接收并触发 Inertia 局部重载。
- Prometheus 指标 `/metrics` 与内存限流。

Composio 连接器没有迁移，相关操作会明确返回“未迁移”；GitHub App、邮件、搜索和代码沙箱使用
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

首次运行前，先为应用密钥、PostgreSQL 连接和 DeepSeek API Key 填入可用值。运行迁移以创建应用所需的表：

```bash
go run . migrate
```

数据库结构完全由 Laravel for Go 迁移管理。当前版本不再使用旧 Dotty SQL schema；本地测试库可以直接清空重建：

```bash
go run . migrate:fresh
```

已有业务数据的数据库请先备份，再按部署流程执行前向迁移，不要随意运行 `migrate:fresh`。

最少的核心配置：

```dotenv
APP_KEY=base64:...
APP_URL=http://localhost:8000
DATABASE_URL=postgresql://dotty:password@127.0.0.1:5432/dotty
DEEPSEEK_API_KEY=...
DEEPSEEK_BASE_URL=https://api.deepseek.com
```

启动 Web、队列 worker、调度器、Reverb 和 Vite：

```bash
npm ci
npm run dev
```

`npm run dev` 会同时启动 Web、队列 worker、调度器、Reverb 和 Vite 开发服务器。开发期间保持该终端运行；停止时按 Ctrl+C。只有 Web 服务在运行时，入队任务会留在队列中，不会被处理。

也可以分开运行：

```bash
npm run dev:vite         # Vite 前端开发服务器
go run .                 # Go Web 服务，默认 http://127.0.0.1:8000
go run . queue:work      # Laravel Queue worker
go run . schedule:work   # 到期任务调度器
go run . reverb:start    # Laravel Reverb WebSocket 服务
```

分开运行时，需要分别启动 Web、`queue:work`、`schedule:work` 和 `reverb:start`；如果开发前端，再运行 `npm run dev:vite`。

新数据库执行 `go run . migrate` 即可创建完整结构。旧版 Dotty SQL schema 与当前框架迁移不兼容；如果数据库里只有测试数据，运行 `migrate:fresh` 重建即可。

健康检查地址为 `http://127.0.0.1:8000/up`。任务处理、定时调度和实时更新分别依赖 queue worker、scheduler 和 Reverb 常驻运行；生产环境使用 systemd 或容器编排保持这些进程运行。

## 环境变量

`.env` 只保留当前项目实际读取的配置，完整模板见 `.env.example`。

- 应用：`APP_NAME`、`APP_ENV`、`APP_KEY`、`APP_DEBUG`、`APP_URL`、`LOG_CHANNEL`、`LOG_LEVEL`。
- 数据库缓存与会话：`DATABASE_URL`、`CACHE_STORE=database`、`DB_CACHE_TABLE`、`DB_CACHE_LOCK_TABLE`、`SESSION_DRIVER=cookie`、`SESSION_LIFETIME`。
- 队列与调度：`QUEUE_CONNECTION=database`；Web、`queue:work`、`schedule:work` 必须使用同一个数据库队列。
- 实时广播：`BROADCAST_CONNECTION=reverb`、`REVERB_APP_ID`、`REVERB_APP_KEY`、`REVERB_APP_SECRET`、`REVERB_HOST`、`REVERB_PORT`、`REVERB_SCHEME`、`REVERB_SERVER_HOST`、`REVERB_SERVER_PORT`，以及暴露给 Vite 构建的 `VITE_REVERB_*`。
- AI 与搜索：`DEEPSEEK_API_KEY`、`DEEPSEEK_BASE_URL`、`SEARXNG_URL`、`SEARXNG_ENGINES`。
- 代码沙箱：`SANDBOX_ENABLED`、`CONTAINER_BIN`、`SANDBOX_IMAGE` 与 `DOTTY_SANDBOX_ROOT`。
- 邮件：`MAIL_MAILER`、`MAIL_FROM_ADDRESS`、`MAIL_FROM_NAME` 与 `MAIL_PASSWORD`，见下文。
- 可选：`BACKEND_SHARED_SECRET` 仅在使用 `/api/v1` 签名接口时需要；`DOTTY_SANDBOX_ROOT` 仅在 worker 与沙箱容器路径映射不同时需要。

Telegram/Slack 渠道配置与 GitHub App 环境变量不再使用：GitHub App 在“设置 → GitHub”保存到数据库，渠道在“设置 → 渠道”保存到数据库。SMS、Telnyx、SQS、Redis 等未使用的 starter 配置也已从模板删除。

### 邮件（Laravel for Go mail + QQ / SMTP transport）

注册验证邮件和 Bot 邮件统一通过 Laravel for Go 的 `go.laravel.com/mail` 发送。注册验证链接使用框架的
`auth.SendVerificationLinkWith`、`verification.verify` 签名路由和 `auth.VerifyEmail`，邮件通过队列发送，
因此需要保持 `queue:work` 运行。`bootstrap/app.go` 的 `Register` 函数实现了框架的 `mail.Transport` 接口，
并注册了两个自定义 mailer：

- `MAIL_MAILER=qq`：QQ 邮箱预设，固定使用 `smtp.qq.com`；端口默认 `587`（STARTTLS，也支持 `MAIL_PORT=465` 走隐式 TLS），用户名默认取 `MAIL_FROM_ADDRESS`（也可用 `MAIL_USERNAME` 覆盖），密码读取 `MAIL_PASSWORD`。
- `MAIL_MAILER=email`（也注册为 `smtp`）：通用 SMTP，读取 `MAIL_HOST`、`MAIL_PORT`（默认 587）、`MAIL_USERNAME`（默认取 `MAIL_FROM_ADDRESS`）和 `MAIL_PASSWORD`。

框架自带的 `log`、`resend`、`ses`、`failover` 仍可继续通过 `MAIL_MAILER` 切换。发件人统一由框架内置的 `MAIL_FROM_ADDRESS` 和 `MAIL_FROM_NAME` 决定。

当前 `.env` 使用 QQ 邮箱：

```dotenv
MAIL_MAILER=qq
MAIL_FROM_ADDRESS=844540467@qq.com
MAIL_FROM_NAME="${APP_NAME}"
MAIL_PASSWORD=
```

在 QQ 邮箱“设置 → 账户 → POP3/IMAP/SMTP 服务”中开启 SMTP 并生成授权码，将授权码填入 `MAIL_PASSWORD`（不是 QQ 登录密码），然后重启 Web 和 worker 即可发信。

## 前端

前端源码位于 `resources/js`，由 Laravel Vite 插件构建到 `public/build`：

```bash
npm run types:check
npm run build
```

构建产物是普通静态资源，由 Go 进程直接提供，不启动 Node.js 服务，也不需要 `.next` 目录。

## GitHub App

在网页的“设置 → GitHub”中直接填写并保存 GitHub App 参数，不需要在 `.env` 中配置 GitHub 凭据：

- App ID
- App slug（用于生成 GitHub 安装链接）
- Client ID / Client Secret
- Webhook Secret
- Private key（PEM）

GitHub App 的 Webhook URL 设置为 `https://你的域名/api/webhooks/github`，Webhook Secret 与页面填写的值保持一致。
配置按工作空间保存在 `github_app_configs` 表中，私钥与密钥不会通过接口返回浏览器；保存后再点击“连接 GitHub”安装 App 并授权仓库。

## 渠道

在网页的“设置 → 渠道”中可以直接配置企业微信、钉钉或飞书群机器人，不需要额外环境变量或公网回调地址。

- **企业微信**：在群设置中添加消息推送机器人，复制官方 Webhook 地址。
- **钉钉**：在群设置中添加自定义机器人，复制 Webhook 地址；开启“加签”时同时填写 `SEC...` 密钥。
- **飞书**：在群设置中添加自定义机器人，复制 Webhook 地址；开启“签名校验”时同时填写签名密钥。

保存时会发送一条测试消息，校验通过后才会保存配置。后续任务完成报告和审批、提问、权限申请会附带进入
Dotty 的链接，推送到已连接的群聊。渠道地址与签名密钥只保存在 PostgreSQL 中，不会返回到浏览器。

## 代码沙箱

代码沙箱只使用 Docker：

```bash
CONTAINER_BIN=docker deploy/sandbox/build.sh
```

只需构建一个 `localhost/dotty-sandbox:latest` 镜像，其中集成 Node.js、Python、Go、Rust、Ruby 与常用构建工具；不会为不同语言创建不同镜像。在 `.env` 中设置 `SANDBOX_ENABLED=true` 和 `SANDBOX_IMAGE`（默认 `localhost/dotty-sandbox:latest`）。

启用后，所有 Bot 都会获得 `run_sandbox_task` 工具，不依赖 GitHub。Bot 可以在自己的隔离工作目录中创建、读取和修改文件，运行编译或测试命令，并在回复中给出产物下载链接。每个 Bot 的沙箱文件会持续保留，点击聊天中的“下载产物”会下载该 Bot 沙箱的 ZIP（跳过依赖和构建缓存目录）；用户要求清空沙箱时 Bot 可以重置它。

每次运行都会从同一个镜像启动 Docker 容器，并启用无网络（`--network none`）、只读根文件系统、可执行临时 `/tmp`、非特权与资源上限。运行时不能联网安装缺少的依赖，应使用标准库和镜像预装工具。

GitHub 代码任务也使用同一镜像：把临时克隆的仓库挂载进沙箱，编辑和测试后推送 `dotty/*` 分支并创建草稿 PR，需要 Docker daemon 与 GitHub App 权限。

沙箱目录默认使用系统临时目录；如果 worker 本身也运行在容器中，需要把宿主目录同时挂载到 worker 和 Docker daemon 可见的相同路径，并在 `.env` 中设置 `DOTTY_SANDBOX_ROOT`。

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
