# docker-bake.hcl
#
# 用途：
#   - 用 Docker Buildx Bake 一次性构建/推送 mgame 的 10 个服务镜像。
#   - 与根目录 Dockerfile 的多 target 设计配合，避免在脚本里重复写 9 条 build 命令。
#   - 支持多架构（linux/amd64 + linux/arm64），供 CI 发布与本地构建复用。
#
# 常用命令：
#   本地单架构构建（不推送）：
#     docker buildx bake --set '*.platform=linux/amd64' --load
#
#   本地多架构构建并推送：
#     REGISTRY=ghcr.io/zhenhuasu/mgame TAG=dev ALIAS_TAG=dev docker buildx bake --push
#
#   只构建某个服务：
#     docker buildx bake gate --set '*.platform=linux/amd64' --load
#
#   只看最终解析出的构建配置（不真正构建）：
#     docker buildx bake --print
#
# 变量说明：
#   - REGISTRY：镜像仓库前缀，默认 GHCR 项目地址。
#   - TAG：主镜像 tag；CI 中 main 分支用 sha-<short>，版本 tag 用 vX.Y.Z。
#   - ALIAS_TAG：可选的浮动别名 tag；main 用 dev，稳定版本用 latest，预发布留空。
#     留空时不会生成 "<repo>:<空>" 这种非法 tag（见 tags 中的条件表达式 + compact）。
#   - GOPROXY：传给 Dockerfile 的 Go 模块代理，网络受限时可覆盖为 goproxy.cn。
#   - PLATFORMS：目标平台列表，默认同时构建 amd64 与 arm64。
#   - SOURCE_URL：写入镜像 label 的源码地址，便于 GHCR 关联仓库。
#
# 注意：
#   - 这里只声明“构建目标”，是否 --push/--load 由命令行或 CI 决定。
#   - CI 的 BuildKit 缓存通过 `--set '*.cache-from=type=gha'` 等参数注入，不写死在本文件，
#     避免本地构建时误连 GitHub Actions 缓存。

# ---------------------------------------------------------------------------
# 可覆盖变量
# ---------------------------------------------------------------------------

variable "REGISTRY" {
  # 默认使用 GHCR；本地私有仓库可传 REGISTRY=registry.example.com/mgame 覆盖。
  default = "ghcr.io/zhenhuasu/mgame"
}

variable "TAG" {
  # 默认 dev；发布流水线会传入 sha-<短哈希> 或 vX.Y.Z。
  default = "dev"
}

variable "ALIAS_TAG" {
  # 浮动别名；留空表示不生成别名 tag。
  default = ""
}

variable "GOPROXY" {
  # 与 Dockerfile 中 ARG GOPROXY 对应。
  default = "https://proxy.golang.org,direct"
}

variable "PLATFORMS" {
  # 多架构构建目标，逗号分隔；在目标里用 split() 转成列表。
  # 之所以用字符串而不是直接写 list.md，是为了让 Makefile / 环境变量覆盖更简单：
  #   PLATFORMS=linux/amd64 docker buildx bake ...
  # CI 的 PR 冒烟构建会通过 --set '*.platform=linux/amd64' 临时覆盖。
  default = "linux/amd64,linux/arm64"
}

variable "SOURCE_URL" {
  # 镜像 label：org.opencontainers.image.source，GHCR 会据此关联仓库。
  default = "https://github.com/zhenhuasu/mgame"
}

# ---------------------------------------------------------------------------
# 公共目标：所有服务共享的上下文、Dockerfile、平台、构建参数与 label
# ---------------------------------------------------------------------------
# 说明：
#   - `target "common"` 本身也可被单独构建，但 group "default" 不包含它。
#   - 各服务通过 inherits = ["common"] 复用这些字段，只覆盖 target 与 tags。

target "common" {
  context    = "."
  dockerfile = "Dockerfile"
  platforms  = split(",", PLATFORMS)

  # 与 Dockerfile 的 ARG GOPROXY 对应，用于 go mod download / go build。
  args = {
    GOPROXY = GOPROXY
  }

  # OCI 标准 label；版本号跟随主 tag，源码地址固定为仓库地址。
  labels = {
    "org.opencontainers.image.source"  = SOURCE_URL
    "org.opencontainers.image.version" = TAG
  }
}

# ---------------------------------------------------------------------------
# 10 个服务目标
# ---------------------------------------------------------------------------
# 每个 target 的 `target` 字段必须与 Dockerfile 中的 stage 名一致：
#   gate / game / guild / rank / chat / mail / activity / pay / world / center。
#
# tags 规则：
#   - 始终推主 tag：       ${REGISTRY}/<service>:${TAG}
#   - 当 ALIAS_TAG 非空时：${REGISTRY}/<service>:${ALIAS_TAG}
#   - compact([...]) 会过滤掉空字符串，避免预发布版本产生非法 tag。

target "gate" {
  inherits = ["common"]
  target   = "gate"
  tags = compact([
    "${REGISTRY}/gate:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/gate:${ALIAS_TAG}" : "",
  ])
}

target "game" {
  inherits = ["common"]
  target   = "game"
  tags = compact([
    "${REGISTRY}/game:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/game:${ALIAS_TAG}" : "",
  ])
}

target "guild" {
  inherits = ["common"]
  target   = "guild"
  tags = compact([
    "${REGISTRY}/guild:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/guild:${ALIAS_TAG}" : "",
  ])
}

target "rank" {
  inherits = ["common"]
  target   = "rank"
  tags = compact([
    "${REGISTRY}/rank:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/rank:${ALIAS_TAG}" : "",
  ])
}

target "chat" {
  inherits = ["common"]
  target   = "chat"
  tags = compact([
    "${REGISTRY}/chat:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/chat:${ALIAS_TAG}" : "",
  ])
}

target "mail" {
  inherits = ["common"]
  target   = "mail"
  tags = compact([
    "${REGISTRY}/mail:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/mail:${ALIAS_TAG}" : "",
  ])
}

target "activity" {
  inherits = ["common"]
  target   = "activity"
  tags = compact([
    "${REGISTRY}/activity:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/activity:${ALIAS_TAG}" : "",
  ])
}

target "pay" {
  inherits = ["common"]
  target   = "pay"
  tags = compact([
    "${REGISTRY}/pay:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/pay:${ALIAS_TAG}" : "",
  ])
}

target "world" {
  inherits = ["common"]
  target   = "world"
  tags = compact([
    "${REGISTRY}/world:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/world:${ALIAS_TAG}" : "",
  ])
}

target "center" {
  inherits = ["common"]
  target   = "center"
  tags = compact([
    "${REGISTRY}/center:${TAG}",
    ALIAS_TAG != "" ? "${REGISTRY}/center:${ALIAS_TAG}" : "",
  ])
}

# ---------------------------------------------------------------------------
# 默认分组：`docker buildx bake` 不带目标名时构建全部 10 个服务
# ---------------------------------------------------------------------------
group "default" {
  targets = [
    "gate",
    "game",
    "guild",
    "rank",
    "chat",
    "mail",
    "activity",
    "pay",
    "world",
    "center",
  ]
}
