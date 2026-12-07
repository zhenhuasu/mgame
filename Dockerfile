# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.26
ARG NODE_VERSION=24
ARG ALPINE_VERSION=3.22

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go-deps
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

FROM go-deps AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/gate ./gate && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/game ./game && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/guild ./guild && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/rank ./rank && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/chat ./chat && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/mail ./mail && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/activity ./activity

FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS web-builder
WORKDIR /src
COPY web/package.json web/package-lock.json ./web/
RUN --mount=type=cache,target=/root/.npm cd web && npm ci
COPY web ./web
RUN cd web && npm run build

FROM go-deps AS center-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
COPY . .
COPY --from=web-builder /src/center/webui/dist ./center/webui/dist
RUN test -f center/webui/dist/index.html
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/center ./center

FROM alpine:${ALPINE_VERSION} AS runtime-base
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 10001 -S mgame && \
    adduser -u 10001 -S -G mgame -h /app mgame && \
    mkdir -p /app/config /app/data/generated /app/certs && \
    chown -R mgame:mgame /app
WORKDIR /app
ENV TZ=Asia/Shanghai
USER 10001:10001
STOPSIGNAL SIGTERM

FROM runtime-base AS gate
COPY --from=go-builder --chown=10001:10001 /out/gate /app/server
COPY --chown=10001:10001 deploy/docker/config/gate.yaml deploy/docker/config/gate.wss.yaml /app/config/
EXPOSE 8801 9101 8802 9111
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9101/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/gate.yaml"]

FROM runtime-base AS game
COPY --from=go-builder --chown=10001:10001 /out/game /app/server
COPY --chown=10001:10001 deploy/docker/config/game.yaml deploy/docker/config/game2.yaml /app/config/
COPY --chown=10001:10001 data/generated/items.pb data/generated/tasks.pb /app/data/generated/
EXPOSE 8901 9102 8902 9103
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9102/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/game.yaml"]

FROM runtime-base AS guild
COPY --from=go-builder --chown=10001:10001 /out/guild /app/server
COPY --chown=10001:10001 deploy/docker/config/guild.yaml /app/config/
EXPOSE 8903 9104
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9104/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/guild.yaml"]

FROM runtime-base AS rank
COPY --from=go-builder --chown=10001:10001 /out/rank /app/server
COPY --chown=10001:10001 deploy/docker/config/rank.yaml /app/config/
EXPOSE 8904 9105
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9105/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/rank.yaml"]

FROM runtime-base AS chat
COPY --from=go-builder --chown=10001:10001 /out/chat /app/server
COPY --chown=10001:10001 deploy/docker/config/chat.yaml /app/config/
EXPOSE 8905 9106
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9106/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/chat.yaml"]

FROM runtime-base AS mail
COPY --from=go-builder --chown=10001:10001 /out/mail /app/server
COPY --chown=10001:10001 deploy/docker/config/mail.yaml /app/config/
EXPOSE 8906 9107
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9107/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/mail.yaml"]

FROM runtime-base AS activity
COPY --from=go-builder --chown=10001:10001 /out/activity /app/server
COPY --chown=10001:10001 deploy/docker/config/activity.yaml /app/config/
COPY --chown=10001:10001 data/generated/activities.pb /app/data/generated/
EXPOSE 8907 9108
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9108/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/activity.yaml"]

FROM runtime-base AS center
COPY --from=center-builder --chown=10001:10001 /out/center /app/server
COPY --chown=10001:10001 deploy/docker/config/center.yaml /app/config/
EXPOSE 8808 9109
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:8808/healthz >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/center.yaml"]
