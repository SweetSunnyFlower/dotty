# Dotty on Kubernetes

清单描述的是完整的新集群部署：一个 Go Web Deployment、一个 worker Deployment、PostgreSQL、
SearXNG，以及 Prometheus/Grafana/Loki。生产环境通常由外部 PostgreSQL 托管，不要为了使用本目录而
覆盖已有数据库。

## 构建与加载镜像

```bash
docker build -t dotty-app:dev .
minikube image load dotty-app:dev
```

## 第一次部署

复制密钥模板并替换全部占位值：

```bash
cp k8s/10-secret.example.yaml k8s/10-secret.yaml
```

`k8s/10-secret.yaml` 不应提交到版本库。修改 `k8s/20-configmap.yaml` 中的
`APP_URL` 与 `CHAT_PUBLIC_URL`，然后按顺序执行：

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
```

全新数据库需要迁移 Job。连接已有 Dotty 数据库时，把 Secret 中的 `DATABASE_URL` 指向外部数据库，
并跳过 `30-postgres.yaml` 与 `50-migrate-job.yaml`。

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
