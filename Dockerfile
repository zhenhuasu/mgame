# syntax=docker/dockerfile:1.7
#
# mgame 多服务镜像构建文件。
#
# 设计说明：
# - 一个 Dockerfile 提供 10 个最终 target：gate/game/guild/rank/chat/mail/activity/pay/world/center。
#   构建时用 `docker build --target <service> ...` 只产出对应服务，避免维护 10 份重复 Dockerfile。
# - 9 个非 center 的 Go 服务在 go-builder 阶段统一交叉编译；center 额外依赖 Web-GM 前端产物，
#   因此单独使用 center-builder 阶段：先由 web-builder 生成 dist，再复制进源码供 go:embed 使用。
# - builder 阶段使用 `--platform=$BUILDPLATFORM`，在宿主机架构上运行 Go/Node 工具链；
#   最终运行时才使用 TARGETOS/TARGETARCH 编译出的二进制。多架构 buildx 构建无需模拟慢速工具链。
# - 最终镜像基于 Alpine，使用非 root 用户 10001:10001，仅安装 ca-certificates/tzdata。
#   每个 target 内置对应 deploy/docker/config/*.yaml；game/activity/pay 额外内置数据表。
# - 容器内配置统一关闭文件日志，日志写 stdout/stderr，交给 Docker / Kubernetes 收集。
#
# 常用命令：
#   docker build --target gate -t registry.example.com/mgame/gate:dev .
#   docker buildx build --platform linux/amd64,linux/arm64 --target game --push ...
#   网络受限时可追加：--build-arg GOPROXY=https://goproxy.cn,direct

# 基础镜像版本参数，可通过 --build-arg 覆盖。
ARG GO_VERSION=1.26
ARG NODE_VERSION=24
ARG ALPINE_VERSION=3.22

# go-deps：只复制 go.mod/go.sum 并下载依赖。
# 独立成 stage 后，业务源码变化时依赖层仍可复用缓存；BuildKit cache mount 不把模块缓存写进镜像。
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go-deps
# Go module 代理；国内/受限网络可覆盖为 https://goproxy.cn,direct。
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

# go-builder：统一编译 9 个非 center Go 服务：
# gate、game、guild、rank、chat、mail、activity、pay、world。
# - TARGETOS/TARGETARCH 由 buildx 自动注入，用于交叉编译。
# - CGO_ENABLED=0 生成静态二进制，可直接运行在 Alpine。
# - -trimpath 去掉构建机路径；-s -w 去掉调试信息，减小镜像体积。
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
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/activity ./activity && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/pay ./pay && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/world ./world

# web-builder：构建 Web-GM 前端（Vue3 + Vite + Element Plus）。
# 先复制 package 文件安装依赖，再复制 web 源码构建，尽量复用 npm 与 Docker 层缓存。
# 产物默认输出到 center/webui/dist，由 center 的 //go:embed 打进 Go 二进制。
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS web-builder
WORKDIR /src
COPY web/package.json web/package-lock.json ./web/
RUN --mount=type=cache,target=/root/.npm cd web && npm ci
COPY web ./web
RUN cd web && npm run build

# center-builder：center 依赖 Web-GM 静态产物，不能直接复用 go-builder。
# 先复制全部源码，再用 web-builder 的构建结果覆盖 center/webui/dist；
# test 确保 dist/index.html 存在，避免 go:embed 打出空前端。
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

# runtime-base：所有服务共享的最小运行时。
# - ca-certificates：供 HTTPS / wss / 外部服务客户端校验证书。
# - tzdata：保证 TZ=Asia/Shanghai 及活动/邮件时间逻辑正常。
# - uid/gid 10001：非 root 运行；/app/config、/app/data/generated、/app/certs 预建并授权。
# - STOPSIGNAL SIGTERM：配合各服务的 net.SignalContext 做优雅下线。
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

# gate：WebSocket 网关。
# - 业务端口 8801，metrics 9101；镜像同时内置 wss 配置，供 gate-wss profile 复用。
# - 健康检查访问 metrics；EXPOSE 仅作文档提示，实际监听以配置文件为准。
FROM runtime-base AS gate
COPY --from=go-builder --chown=10001:10001 /out/gate /app/server
COPY --chown=10001:10001 deploy/docker/config/gate.yaml deploy/docker/config/gate.wss.yaml /app/config/
EXPOSE 8801 9101 8802 9111
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9101/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/gate.yaml"]

# game：游戏服务。
# - 默认端口 8901、metrics 9102；game2 复用同一镜像并改用 /app/config/game2.yaml。
# - items.pb / tasks.pb 内置进镜像，K8s 部署无需额外挂载数据表。
FROM runtime-base AS game
COPY --from=go-builder --chown=10001:10001 /out/game /app/server
COPY --chown=10001:10001 deploy/docker/config/game.yaml deploy/docker/config/game2.yaml /app/config/
COPY --chown=10001:10001 data/generated/items.pb data/generated/tasks.pb data/generated/activities.pb data/generated/payments.pb /app/data/generated/
EXPOSE 8901 9102 8902 9103
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9102/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/game.yaml"]

# guild：公会服务。
# - 端口 8903、metrics 9104；依赖 Mongo + Redis。
FROM runtime-base AS guild
COPY --from=go-builder --chown=10001:10001 /out/guild /app/server
COPY --chown=10001:10001 deploy/docker/config/guild.yaml /app/config/
EXPOSE 8903 9104
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9104/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/guild.yaml"]

# rank：排行榜服务。
# - 端口 8904、metrics 9105；只依赖 Redis，不依赖 Mongo。
FROM runtime-base AS rank
COPY --from=go-builder --chown=10001:10001 /out/rank /app/server
COPY --chown=10001:10001 deploy/docker/config/rank.yaml /app/config/
EXPOSE 8904 9105
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9105/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/rank.yaml"]

# chat：聊天服务。
# - 端口 8905、metrics 9106；消息/已读在 Mongo，seq/房间在 Redis。
FROM runtime-base AS chat
COPY --from=go-builder --chown=10001:10001 /out/chat /app/server
COPY --chown=10001:10001 deploy/docker/config/chat.yaml /app/config/
EXPOSE 8905 9106
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9106/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/chat.yaml"]

# mail：邮件服务。
# - 端口 8906、metrics 9107；收件箱/任务在 Mongo，mailId/缓存/未读数在 Redis。
FROM runtime-base AS mail
COPY --from=go-builder --chown=10001:10001 /out/mail /app/server
COPY --chown=10001:10001 deploy/docker/config/mail.yaml /app/config/
EXPOSE 8906 9107
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9107/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/mail.yaml"]

# activity：活动服务。
# - 端口 8907、metrics 9108；无 Mongo/Redis。
# - activities.pb 内置进镜像，运行中可通过 SIGHUP 热重载。
FROM runtime-base AS activity
COPY --from=go-builder --chown=10001:10001 /out/activity /app/server
COPY --chown=10001:10001 deploy/docker/config/activity.yaml /app/config/
COPY --chown=10001:10001 data/generated/items.pb data/generated/tasks.pb data/generated/activities.pb data/generated/payments.pb /app/data/generated/
EXPOSE 8907 9108
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9108/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/activity.yaml"]

# pay：支付服务（Apple / Google IAP）。
# - cellnet 8908；HTTP 回调/健康检查 8809；metrics 9110。
# - 商品表 payments.pb 内置；Apple/Google 凭据由挂载配置提供。
FROM runtime-base AS pay
COPY --from=go-builder --chown=10001:10001 /out/pay /app/server
COPY --chown=10001:10001 deploy/docker/config/pay.yaml /app/config/
COPY --chown=10001:10001 data/generated/items.pb data/generated/tasks.pb data/generated/activities.pb data/generated/payments.pb /app/data/generated/
EXPOSE 8908 8809 9110
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9110/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/pay.yaml"]

# world：大地图服务。
# - 端口 8910、metrics 9112；静态地形进程内确定性生成，动态地块/主城存 Mongo，Redis 做 chunk 热缓存。
# - world.pb 内置进镜像；运行中地图版本变化需重启并递增 mapVersion。
FROM runtime-base AS world
COPY --from=go-builder --chown=10001:10001 /out/world /app/server
COPY --chown=10001:10001 deploy/docker/config/world.yaml /app/config/
COPY --chown=10001:10001 data/generated/world.pb /app/data/generated/
EXPOSE 8910 9112
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:9112/metrics >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/world.yaml"]

# center：中心服 + Web-GM。
# - 端口 8808、metrics 9109；前端 dist 已由 web-builder 生成并 go:embed 进二进制。
# - 健康检查使用 /healthz；/readyz 由 K8s readinessProbe 使用。
FROM runtime-base AS center
COPY --from=center-builder --chown=10001:10001 /out/center /app/server
COPY --chown=10001:10001 deploy/docker/config/center.yaml /app/config/
EXPOSE 8808 9109
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O - http://127.0.0.1:8808/healthz >/dev/null || exit 1
ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config/center.yaml"]
