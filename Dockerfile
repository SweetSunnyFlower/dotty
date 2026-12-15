ARG NPM_REGISTRY=https://registry.npmjs.org

FROM docker:cli AS docker-cli

FROM node:22-bookworm-slim AS assets
ARG NPM_REGISTRY
ARG VITE_REVERB_APP_KEY
ARG VITE_REVERB_HOST=127.0.0.1
ARG VITE_REVERB_PORT=8081
ARG VITE_REVERB_SCHEME=http
ENV VITE_REVERB_APP_KEY=${VITE_REVERB_APP_KEY} \
    VITE_REVERB_HOST=${VITE_REVERB_HOST} \
    VITE_REVERB_PORT=${VITE_REVERB_PORT} \
    VITE_REVERB_SCHEME=${VITE_REVERB_SCHEME}
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --registry=${NPM_REGISTRY} --no-audit --no-fund
COPY tsconfig.json vite.config.ts ./
COPY resources ./resources
RUN npm run build

FROM golang:1.27-bookworm AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=assets /app/public/build ./public/build
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/flower-bot .

FROM debian:bookworm-slim AS runner
WORKDIR /app
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates git \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir -p /app/storage/framework/cache /app/storage/framework/sessions /app/storage/logs
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=builder /out/flower-bot ./app
COPY --from=assets /app/public ./public

ENV APP_ENV=production \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8000
EXPOSE 8000
CMD ["./app"]
