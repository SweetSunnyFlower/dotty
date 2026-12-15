FROM golang:1.27-bookworm AS go

FROM node:22-bookworm

COPY --from=go /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
ENV GOPATH=/tmp/go
ENV GOMODCACHE=/tmp/go/pkg/mod
ENV GOCACHE=/tmp/go-build
ENV PIP_NO_CACHE_DIR=1
ENV PYTHONDONTWRITEBYTECODE=1

RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      bash \
      ca-certificates \
      git \
      build-essential \
      pkg-config \
      libssl-dev \
      python3 \
      python3-dev \
      python3-pip \
      python3-venv \
      python3-pytest \
      ruby-full \
      ruby-bundler \
      rustc \
      cargo \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /workspace
