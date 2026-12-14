# Dotty 自托管部署

Dotty 的生产进程只有一个 Go 二进制 `app`。Web 和 worker 启动同一个二进制，分别执行默认服务命令和
`worker` 命令；浏览器界面由 Vite 预先构建到 `public/build`，生产环境不需要 Node.js 服务。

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

推荐用 Docker 多阶段构建：

```bash
docker build -t dotty-app:latest .
```

也可以在没有 Docker 的机器上构建：

```bash
npm ci
npm run build
go build -trimpath -ldflags="-s -w" -o app .
```

代码沙箱镜像使用 Docker 构建：

```bash
CONTAINER_BIN=docker deploy/sandbox/build.sh
```

## 3. 配置与数据库

以 `.env.example` 为模板创建 `/opt/dotty/.env`。至少需要：

```dotenv
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...
APP_URL=https://dotty.example.com
CHAT_PUBLIC_URL=https://dotty.example.com
DATABASE_URL=postgresql://dotty:password@127.0.0.1:5432/dotty
DEEPSEEK_API_KEY=...
SEARXNG_URL=http://127.0.0.1:8080
```

已有 Dotty PostgreSQL 数据库可以直接继续使用，不需要重复执行迁移。只有新建空数据库时才运行：

```bash
./app migrate --force
```

## 4. SearXNG、Caddy 和 systemd

安装 `deploy/Caddyfile` 到 `/etc/caddy/Caddyfile`，设置 `DOMAIN` 与 `ACME_EMAIL`。安装三个
systemd unit：

```bash
cp deploy/systemd/dotty*.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now dotty dotty-worker dotty-searxng caddy
```

健康检查：

```bash
curl -fsS https://$DOMAIN/up
curl -fsS https://$DOMAIN/api/metrics | head
systemctl status dotty dotty-worker dotty-searxng caddy
journalctl -u dotty-worker -f
```
