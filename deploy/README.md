# Dotty 自托管部署

Dotty 使用同一个 Go 二进制 `app` 运行 Web、Laravel Queue worker、Laravel Scheduler 和
Laravel Reverb。浏览器界面由 Vite 预先构建到 `public/build`，生产环境不需要 Node.js 服务。

## 1. 系统要求

- Linux
- PostgreSQL 13 或更高版本
- Docker（SearXNG 与可选的代码沙箱）
- Caddy 2

创建专用用户和目录：

```bash
useradd --create-home --shell /bin/bash dotty
install -d -o dotty -g dotty /opt/dotty /var/lib/dotty/sandboxes /var/lib/dotty/searxng-cache
usermod -aG docker dotty
```

## 2. 构建

浏览器需要知道 Reverb 的公开连接信息。这些值会由 Vite 写入静态资源，因此镜像构建时要传入：

```bash
docker build \
  --build-arg VITE_REVERB_APP_KEY=your-public-reverb-key \
  --build-arg VITE_REVERB_HOST=dotty.example.com \
  --build-arg VITE_REVERB_PORT=443 \
  --build-arg VITE_REVERB_SCHEME=https \
  -t dotty-app:latest .
```

也可以在没有 Docker 的机器上构建；此时 Vite 从项目 `.env` 读取 `VITE_REVERB_*`：

```bash
npm ci
npm run build
go build -trimpath -ldflags="-s -w" -o app .
```

代码沙箱使用单个多语言 Docker 镜像（默认 `localhost/dotty-sandbox:latest`，包含 Node.js、Python、Go、Rust、Ruby）：

```bash
CONTAINER_BIN=docker deploy/sandbox/build.sh
```

设置 `SANDBOX_ENABLED=true` 后，Bot 可以在该沙箱中读写文件、运行命令和生成可下载产物，不需要连接 GitHub；GitHub 代码任务也复用同一镜像。容器无网络且根文件系统只读，运行依赖应使用镜像预装工具。生产机可设置 `DOTTY_SANDBOX_ROOT=/var/lib/dotty/sandboxes`，并确保 worker 与 Docker daemon 看到同一路径。

## 3. 配置与数据库

以 `.env.example` 为模板创建 `/opt/dotty/.env`。至少需要：

```dotenv
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...
APP_URL=https://dotty.example.com
DATABASE_URL=postgresql://dotty:password@127.0.0.1:5432/dotty
DEEPSEEK_API_KEY=...
SEARXNG_URL=http://127.0.0.1:8080
CACHE_STORE=database
QUEUE_CONNECTION=database

BROADCAST_CONNECTION=reverb
REVERB_APP_ID=flower-bot
REVERB_APP_KEY=your-public-reverb-key
REVERB_APP_SECRET=openssl-rand-hex-32
REVERB_HOST=dotty.example.com
REVERB_PORT=443
REVERB_SCHEME=https
REVERB_SERVER_HOST=127.0.0.1
REVERB_SERVER_PORT=8081
```

`REVERB_APP_SECRET` 只保存在服务器。`VITE_REVERB_*` 是构建时变量，值应与上面的公开连接信息一致。

每次首次安装或升级都先备份数据库，然后运行前向迁移（保留现有数据）：

```bash
./app migrate --force
```

不要对包含现有数据的数据库执行 `migrate:fresh`。

旧 Dotty SQL schema、RLS 和自定义函数已移除，不再与当前迁移兼容。只有确认数据库里没有需要保留的数据时，才可先清空数据库再运行 `./app migrate --force`。

## 4. SearXNG、Caddy 和 systemd

安装 `deploy/Caddyfile` 到 `/etc/caddy/Caddyfile`，设置 `DOMAIN` 与 `ACME_EMAIL`。Caddy 会把
`/app/*` 和 `/apps/*` 转给本机 Reverb，其余请求转给 Go Web。

安装所有 systemd unit：

```bash
cp deploy/systemd/dotty*.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now dotty dotty-worker dotty-scheduler dotty-reverb dotty-searxng caddy
```

健康检查：

```bash
curl -fsS https://$DOMAIN/up
curl -fsS https://$DOMAIN/api/metrics | head
systemctl status dotty dotty-worker dotty-scheduler dotty-reverb dotty-searxng caddy
journalctl -u dotty-worker -f
journalctl -u dotty-reverb -f
```

`reverb:start` 是单进程 Reverb，适合单机或开发环境。需要多节点水平扩展时，将 `.env` 中的
`REVERB_*` 指向托管的 Reverb 服务，并停止本地 `dotty-reverb` 进程。
