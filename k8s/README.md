# Dotty on Kubernetes

清单描述的是完整部署：Go Web、Laravel Queue worker、Laravel Scheduler、Laravel Reverb、PostgreSQL、
SearXNG，以及 Prometheus/Grafana/Loki。生产环境通常使用外部 PostgreSQL 与托管 Reverb；不要为了
使用本目录而覆盖已有数据库。

## 构建与加载镜像

Reverb 的公开连接参数在 Vite 构建时写入前端资源：

```bash
docker build \
  --build-arg VITE_REVERB_APP_KEY=replace-with-public-reverb-key \
  --build-arg VITE_REVERB_HOST=dotty.example.com \
  --build-arg VITE_REVERB_PORT=443 \
  --build-arg VITE_REVERB_SCHEME=https \
  -t dotty-app:dev .
minikube image load dotty-app:dev
```

## 首次部署与升级

复制密钥模板并替换全部占位值：

```bash
cp k8s/10-secret.example.yaml k8s/10-secret.yaml
```

`k8s/10-secret.yaml` 不应提交到版本库。修改 `k8s/20-configmap.yaml` 中的 `APP_URL`、域名和
Reverb 公开配置，并确保与镜像构建参数一致。然后按顺序执行：

```bash
kubectl apply -f k8s/00-namespace.yaml
kubectl apply -f k8s/10-secret.yaml
kubectl apply -f k8s/20-configmap.yaml
kubectl apply -f k8s/30-postgres.yaml
kubectl wait -n dotty --for=condition=ready pod/dotty-postgres-0 --timeout=180s
kubectl apply -f k8s/40-searxng.yaml
kubectl apply -f k8s/50-migrate-job.yaml
kubectl wait -n dotty --for=condition=complete job/dotty-migrate --timeout=300s
kubectl apply -f k8s/60-web.yaml
kubectl apply -f k8s/70-worker.yaml
kubectl apply -f k8s/75-scheduler.yaml
kubectl apply -f k8s/76-reverb.yaml
```

升级时重新构建镜像并重跑迁移 Job。迁移是前向的，不会删除已有业务数据。连接已有 Dotty 数据库时，把
Secret 中的 `DATABASE_URL` 指向外部数据库，跳过 `30-postgres.yaml`，但仍应运行指向该数据库的迁移 Job。
旧 Dotty SQL schema 不再兼容当前框架迁移；只有测试或可丢弃数据库才应清空后重新执行迁移 Job。
生产环境建议把 `REVERB_*` 指向托管 Reverb，并可移除 `76-reverb.yaml`。

邮件通过 ConfigMap 中的 `MAIL_MAILER=qq`、`MAIL_FROM_ADDRESS`、`MAIL_FROM_NAME` 和 Secret 中的 `MAIL_PASSWORD` 发送；`MAIL_PASSWORD` 填写 QQ 邮箱授权码，不是登录密码。
GitHub App 与企业微信、钉钉、飞书渠道都在网页“设置”中配置并保存到数据库，不需要写入 ConfigMap。

访问 Web：

```bash
kubectl port-forward -n dotty svc/dotty-web 8000:8000
```

浏览器打开 <http://localhost:8000>。

## 监控与日志

Web 进程在 `/api/metrics` 暴露 Prometheus 文本格式的请求计数、状态码、延迟直方图和运行时指标。

```bash
kubectl create secret generic dotty-grafana -n dotty \
  --from-literal=admin-password='change-me'
kubectl apply -f k8s/80-prometheus.yaml
kubectl apply -f k8s/81-loki.yaml
kubectl apply -f k8s/82-promtail.yaml
kubectl apply -f k8s/83-grafana.yaml
kubectl port-forward -n dotty svc/dotty-grafana 3001:3000
```

Prometheus 可单独访问：

```bash
kubectl port-forward -n dotty svc/dotty-prometheus 9090:9090
```

本地清单中的监控数据使用 `emptyDir`，Pod 重建后历史数据会丢失；长期运行应改为 PVC 或外部存储。
