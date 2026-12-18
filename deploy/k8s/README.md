# mgame Kubernetes 部署说明

本文档说明如何在 Kubernetes 中部署 mgame 的 10 个服务：

`gate`、`game`、`guild`、`rank`、`chat`、`mail`、`activity`、`pay`、`world`、`center`。

部署清单使用 Kustomize 管理，分为三层：

- `base/`：所有环境共用的 Deployment / Service / Ingress / 基础配置，默认连接**外部** etcd、MongoDB、Redis、NATS。
- `dev-deps/`：仅开发环境使用，在集群内部署单副本 etcd / MongoDB / Redis / NATS JetStream。
- `overlays/dev/`：开发环境 overlay，引入 `dev-deps` 并替换为开发配置。
- `overlays/prod/`：生产环境 overlay，只切换镜像 tag，依赖外部 etcd / MongoDB / Redis。

> 当前所有服务都是**单副本**，且 `advertise` 是静态配置（写死在每个服务的 YAML 中）。
> 直接扩成多副本会让多个 Pod 注册相同地址，因此当前清单使用 `strategy: Recreate`，不支持滚动多副本。

---

## 1. 前置条件

### 1.1 本地工具

需要至少安装：

- `kubectl`（推荐 1.28+，自带 `kubectl kustomize`）
- 可选：独立 `kustomize`（v5+）
- 可选：`docker` / `docker buildx`，用于构建和推送镜像

检查：

```bash
kubectl version --client
kubectl kustomize deploy/k8s/overlays/dev >/dev/null && echo "kustomize ok"
```

### 1.2 集群依赖

生产 / base 部署需要提前准备：

- 可访问的 etcd：`etcd.example.com:2379`（占位地址，需替换）
- 可访问的 MongoDB：`mongodb://mongo.example.com:27017`（占位地址，需替换）
- 可访问的 Redis：`redis.example.com:6379`（占位地址，需替换）
- 可访问的 NATS JetStream：`nats.example.com:4222`（占位地址，需替换；game/chat 默认 `chatTransport: mq` 必填，或两端改 `tcp` 降级）
- 镜像仓库可被集群拉取
- Ingress Controller（默认清单使用 `ingressClassName: nginx`）
- TLS 证书 Secret（默认名为 `mgame-tls`）

开发 overlay 会自带 etcd / MongoDB / Redis / NATS，但要求集群有可用的默认 `StorageClass`，因为四个依赖都使用 PVC：

| 依赖 | 存储请求 |
|---|---|
| etcd | `1Gi` |
| MongoDB | `2Gi` |
| Redis | `1Gi` |
| NATS | `1Gi` |

如果没有默认 StorageClass，需要先给 `deploy/k8s/dev-deps/*.yaml` 的 `volumeClaimTemplates` 补上 `storageClassName`。

### 1.3 端口规划

| 服务 | 业务端口 | metrics 端口 |
|---|---:|---:|
| gate | 8801 | 9101 |
| game | 8901 | 9102 |
| guild | 8903 | 9104 |
| rank | 8904 | 9105 |
| chat | 8905 | 9106 |
| mail | 8906 | 9107 |
| activity | 8907 | 9108 |
| pay | 8908 / HTTP 8809 | 9110 |
| world | 8910 | 9112 |
| center | 8808 | 9109 |

业务端口通过 `Service` 在集群内暴露；外部访问通过 Ingress 或 `kubectl port-forward`。

---

## 2. 目录结构与文件职责

```text
deploy/k8s/
├── README.md                         # 本文档
├── base/
│   ├── namespace.yaml                # 命名空间
│   ├── deployments.yaml              # 10 个服务的 Deployment
│   ├── services.yaml                 # 10 个服务的 ClusterIP Service
│   ├── ingress.yaml                  # gate WebSocket + center HTTP 的 Ingress
│   ├── kustomization.yaml            # base 资源入口 + 基础配置 secretGenerator
│   └── config/
│       ├── gate.yaml                 # gate 基础配置（外部依赖占位）
│       ├── game.yaml                 # game 基础配置（外部依赖占位）
│       ├── guild.yaml                # guild 基础配置（外部依赖占位）
│       ├── rank.yaml                 # rank 基础配置（外部依赖占位）
│       ├── chat.yaml                 # chat 基础配置（外部依赖占位）
│       ├── mail.yaml                 # mail 基础配置（外部依赖占位）
│       ├── activity.yaml             # activity 基础配置（外部依赖占位）
│       ├── pay.yaml                  # pay 基础配置（外部依赖占位）
│       ├── world.yaml                # world 基础配置（外部依赖占位）
│       └── center.yaml               # center 基础配置（外部依赖占位）
├── dev-deps/
│   ├── kustomization.yaml            # dev-deps 入口
│   ├── etcd.yaml                     # 开发用单副本 etcd
│   ├── mongo.yaml                    # 开发用单副本 MongoDB
│   ├── nats.yaml                     # 开发用单副本 NATS JetStream
│   └── redis.yaml                    # 开发用单副本 Redis
└── overlays/
    ├── dev/
    │   ├── kustomization.yaml        # 开发环境入口（base + dev-deps + dev 配置）
    │   └── config/
    │       ├── gate.yaml             # 开发环境 gate 配置
    │       ├── game.yaml             # 开发环境 game 配置
    │       ├── guild.yaml            # 开发环境 guild 配置
    │       ├── rank.yaml             # 开发环境 rank 配置
    │       ├── chat.yaml             # 开发环境 chat 配置
    │       ├── mail.yaml             # 开发环境 mail 配置
    │       ├── activity.yaml         # 开发环境 activity 配置
    │       ├── pay.yaml              # 开发环境 pay 配置
    │       ├── world.yaml            # 开发环境 world 配置
    │       └── center.yaml           # 开发环境 center 配置
    └── prod/
        └── kustomization.yaml        # 生产环境入口（base + prod 镜像 tag）
```

### 2.1 `base/` 文件说明

| 文件 | 作用 |
|---|---|
| `namespace.yaml` | 创建 `mgame` 命名空间，所有资源默认部署到该 namespace。 |
| `deployments.yaml` | 定义 10 个服务的 Deployment：单副本、`Recreate` 更新策略、非 root、只读根文件系统、资源限制、启动/存活/就绪探针。 |
| `services.yaml` | 定义 10 个 ClusterIP Service，同时暴露业务端口和 metrics 端口，供集群内部访问与 Prometheus 抓取。 |
| `ingress.yaml` | 定义 nginx Ingress：`game.example.com/ws` 转发到 gate `8801`，`gm.example.com/` 转发到 center `8808`；包含 WebSocket 超时/关闭缓冲配置和 TLS。 |
| `kustomization.yaml` | base 入口：只引用上述资源，**不生成 Secret**；开发配置由 `overlays/dev` 生成，生产要求预创建 `mgame-config`。 |

### 2.2 `base/config/` 文件说明

这些是**配置模板与参考**，默认使用外部依赖占位地址，并包含 `CHANGE_ME_*` 密钥占位。

> 注意：base 已不再用这些文件生成 `mgame-config`。直接 `kubectl apply -k deploy/k8s/base` 不会创建 Secret；生产请以它们为模板，提前创建 Secret 或接入 External Secrets。

| 文件 | 作用与关键点 |
|---|---|
| `gate.yaml` | gate 配置：`protocol: ws`、监听 `8801`、metrics `9101`、`auth.mode: jwt`、etcd `etcd.example.com:2379`、`advertise: wss://game.example.com/ws`。需要替换 JWT/HMAC 密钥和域名。 |
| `game.yaml` | game 配置：监听 `8901`、metrics `9102`、Mongo/Redis/NATS 外部地址、guild/rank/chat/mail/activity/pay/world 外部地址，以及静态数据目录 `data/generated`（含四张 `.pb`）；`chatTransport: mq`。 |
| `guild.yaml` | guild 配置：监听 `8903`、metrics `9104`、Mongo/Redis 外部地址、etcd 发现。 |
| `rank.yaml` | rank 配置：监听 `8904`、metrics `9105`、Redis 外部地址。rank 只依赖 Redis。 |
| `chat.yaml` | chat 配置：MQ 模式不监听业务 TCP（`8905` 仅 tcp 降级）、metrics `9106`、NATS JetStream、Mongo/Redis 外部地址，以及消息保留天数等参数；K8s 探针走 `/metrics`。 |
| `mail.yaml` | mail 配置：监听 `8906`、metrics `9107`、Mongo/Redis 外部地址，以及分页/附件/缓存等参数。 |
| `activity.yaml` | activity 配置：监听 `8907`、metrics `9108`、静态数据目录 `data/generated`（含四张 `.pb`）；不依赖 Mongo/Redis。 |
| `world.yaml` | world 配置：监听 `8910`、metrics `9112`、Mongo/Redis 外部地址、`worldId`/`mapVersion`/`chunkSize` 与静态数据目录 `data/generated`（含 `world.pb`）。 |
| `center.yaml` | center 配置：HTTP 监听 `8808`、metrics `9109`、etcd/Mongo/Redis 外部地址、JWT Secret、初始管理员、CORS。 |

> Pod 通过 `subPath` 只挂载自己需要的那个 YAML 到 `/app/config/<service>.yaml`，
> 因此生产 `mgame-config` Secret 必须一次性包含全部 10 个 key。

### 2.3 `dev-deps/` 文件说明

仅用于开发环境，不要在共享/生产集群直接使用。

| 文件 | 作用 |
|---|---|
| `kustomization.yaml` | 引用 `etcd.yaml`、`mongo.yaml`、`nats.yaml`、`redis.yaml` 四个开发依赖。 |
| `etcd.yaml` | 单副本 etcd 3.5：headless Service `etcd` + StatefulSet + `1Gi` PVC；供服务通过 `etcd:2379` 注册/发现。 |
| `mongo.yaml` | 单副本 MongoDB 7：headless Service `mongo` + StatefulSet + `2Gi` PVC；供 game/guild/chat/mail/world/pay/center 使用。 |
| `nats.yaml` | 单副本 NATS 2.10 JetStream：headless Service `nats`（4222/8222）+ StatefulSet + `1Gi` PVC；game/chat 默认 MQ 模式使用；开发 overlay 通过 `nats:4222` 连接。 |
| `redis.yaml` | 单副本 Redis 7（AOF 开启）：headless Service `redis` + StatefulSet + `1Gi` PVC；供 game/rank/guild/chat/mail/world/pay/center 使用。 |

### 2.4 `overlays/dev/` 文件说明

| 文件 | 作用 |
|---|---|
| `kustomization.yaml` | 组合 `base` + `dev-deps`；把镜像 tag 固定为 `dev`；用 `secretGenerator` 生成 `mgame-config` 开发配置；强制 dev 镜像 `imagePullPolicy: Always`。 |
| `config/gate.yaml` | 开发 gate 配置：`advertise: ws://127.0.0.1:8801/ws`，便于本机 `port-forward` 后客户端连接；使用开发密钥。 |
| `config/game.yaml` | 开发 game 配置：连接 `etcd:2379`、`mongodb://mongo:27017`、`redis:6379`、`nats:4222`。 |
| `config/guild.yaml` | 开发 guild 配置：连接集群内 `etcd:2379`、`mongo:27017`、`redis:6379`。 |
| `config/rank.yaml` | 开发 rank 配置：连接集群内 `etcd:2379`、`redis:6379`。 |
| `config/chat.yaml` | 开发 chat 配置：连接集群内 `etcd:2379`、`mongo:27017`、`redis:6379`。 |
| `config/mail.yaml` | 开发 mail 配置：连接集群内 `etcd:2379`、`mongo:27017`、`redis:6379`。 |
| `config/activity.yaml` | 开发 activity 配置：连接集群内 `etcd:2379`。 |
| `config/center.yaml` | 开发 center 配置：连接集群内 `etcd:2379`、`mongo:27017`、`redis:6379`，`advertise: http://center:8808`。 |

### 2.5 `overlays/prod/` 文件说明

| 文件 | 作用 |
|---|---|
| `kustomization.yaml` | 生产入口：引用 `base`，10 个服务镜像统一为 `ghcr.io/zhenhuasu/mgame/<service>:latest` 兜底。它**不包含** `dev-deps`，因此生产必须提供外部 etcd / MongoDB / Redis。 |

> 生产不生成 `mgame-config`：请提前用 External Secrets / Sealed Secrets 或手工创建完整配置 Secret。
> CI 发布时会在 runner 内用 `kustomize edit set image` 把镜像覆盖为本次 `vX.Y.Z` 不可变 tag，再 `kubectl apply -k`。
> `/deploy/k8s/overlays/prod/config/` 已被 `.gitignore` 忽略；base 不再读取它，仅作本地参考。

---

## 3. 部署前准备

### 3.1 构建并推送镜像

镜像默认发布到 GHCR：

```text
ghcr.io/zhenhuasu/mgame/<service>:<tag>
```

本地单架构构建：

```bash
make docker-build TAG=dev
# 网络受限时：
GOPROXY=https://goproxy.cn,direct make docker-build TAG=dev
```

多架构构建并推送（需要先 `docker login ghcr.io` 并创建 buildx builder）：

```bash
make docker-push REGISTRY=ghcr.io/zhenhuasu/mgame TAG=dev ALIAS_TAG=dev
```

也可以直接用 bake 单独构建某个服务：

```bash
docker buildx bake gate --set '*.platform=linux/amd64' --load
```

如果使用其他仓库，覆盖 `REGISTRY`，并同步修改 `overlays/*/kustomization.yaml` 中的 `images.name`。

### 3.2 配置外部 etcd / MongoDB / Redis

生产 / base 部署前至少修改：

- `base/config/gate.yaml`、`game.yaml`、`guild.yaml`、`rank.yaml`、`chat.yaml`、`mail.yaml`、`activity.yaml`、`pay.yaml`、`world.yaml`、`center.yaml` 中的 `registry.endpoints`。
- 所有使用 Mongo / Redis 的服务配置中的 `mongo.uri`、`redis.addr`、密码和 DB。
- 所有 `CHANGE_ME_*`：
  - `gate.auth.jwtSecret`
  - `gate.gateSecret`
  - `gate.rankSecret`
  - `game.gateSecret`
  - `game.guildSecret`
  - `game.rankSecret`
  - `game.chatSecret`
  - `game.mailSecret`
  - `game.activitySecret`
  - `game.paySecret` / `pay.paySecret`
  - `game.worldSecret` / `world.worldSecret`
  - `center.admin.jwtSecret` / `admin.bootstrapUsername` / `admin.bootstrapPassword`

> `config.LoadYAML` **不支持环境变量插值**，所以不要把 `${VAR}` 写进 YAML。
> 生产建议使用 External Secrets / Sealed Secrets，把完整 YAML 内容注入为 `mgame-config` Secret。

### 3.3 配置域名、advertise 和 Ingress

需要保证 `advertise` 是客户端/其他服务真实可达的地址：

- `base/config/gate.yaml`：`advertise: wss://game.example.com/ws`
- `base/config/center.yaml`：`advertise: https://gm.example.com`
- 其他服务使用集群内 Service DNS，如 `game:8901`、`guild:8903`、`rank:8904`、`chat:8905`、`mail:8906`、`activity:8907`、`pay:8908`、`world:8910`。

`base/ingress.yaml` 默认：

| Host | Path | Backend |
|---|---|---|
| `game.example.com` | `/ws` | `gate:8801` |
| `gm.example.com` | `/` | `center:8808` |

按实际域名修改 `ingress.yaml` 的 hosts、TLS hosts，以及上面的 `advertise`。

### 3.4 创建命名空间和 TLS Secret

`base` / `dev` / `prod` 的 Kustomization 都会创建 `mgame` 命名空间。
如果希望先创建 TLS Secret，可先单独应用命名空间：

```bash
kubectl apply -f deploy/k8s/base/namespace.yaml
```

使用自签或正式证书创建 Ingress TLS Secret：

```bash
kubectl -n mgame create secret tls mgame-tls \
  --cert=/path/to/fullchain.pem \
  --key=/path/to/privkey.pem
```

如果使用 cert-manager 或其他证书管理方案，可以保留 `mgame-tls` 名称并让证书控制器创建，或修改 `base/ingress.yaml` 的 `tls.secretName`。

---

## 4. 部署开发环境

开发 overlay 会同时部署：

- `mgame` 命名空间
- 10 个业务服务
- 单副本 etcd / MongoDB / Redis / NATS JetStream（带 PVC）

命令：

```bash
make k8s-dev
# 等价于：
kubectl apply -k deploy/k8s/overlays/dev
```

等待就绪：

```bash
kubectl -n mgame get pods
kubectl -n mgame get svc
kubectl -n mgame get pvc
kubectl -n mgame rollout status deploy/game
```

本地访问：

```bash
# center Web-GM / API
kubectl -n mgame port-forward svc/center 8808:8808
curl -s http://127.0.0.1:8808/healthz
curl -s http://127.0.0.1:8808/api/v1/client/servers

# gate WebSocket（开发配置 advertise 为 ws://127.0.0.1:8801/ws）
kubectl -n mgame port-forward svc/gate 8801:8801
go run ./client -addr ws://127.0.0.1:8801/ws -account k8s-dev -uid 990001 -token t -version v1.0.0 -wait 1s -logout
```

查看 etcd 注册结果：

```bash
kubectl -n mgame exec -it etcd-0 -- \
  etcdctl get --prefix /mgame/services/
```

开发 overlay 默认不依赖 Ingress；如果集群已有 nginx Ingress，也可以按需修改 hosts 和 TLS 后通过域名访问。

---

## 5. 部署生产 / 外部依赖环境

生产 overlay 不部署 etcd / MongoDB / Redis / NATS，使用外部依赖。部署前确认：

1. 已准备好生产 `mgame-config` Secret（内容参考 `base/config/*.yaml`，替换外部地址与密钥）。
2. 已确认 `advertise`、Ingress host、TLS Secret 与实际域名一致。
3. 镜像 `vX.Y.Z` 已推送到 GHCR，且集群可拉取（公开包或配置 imagePullSecret）。
4. 外部 etcd / MongoDB / Redis 已允许 `mgame` 命名空间内的 Pod 访问。

部署：

```bash
make k8s-prod
# 等价于：
kubectl apply -k deploy/k8s/overlays/prod
```

或先只渲染检查：

```bash
kubectl kustomize deploy/k8s/overlays/prod > /tmp/mgame-prod.yaml
kubectl apply -f /tmp/mgame-prod.yaml
```

推荐通过 GitHub Actions 发布（详见 `.github/workflows/README.md`）：

```bash
git tag v1.2.3
git push origin v1.2.3
# release.yml 会构建并推送 GHCR，生产 Environment 审批通过后自动 apply
```

手动兜底流程：

```bash
# 1. 构建并推送新 tag
make docker-push REGISTRY=ghcr.io/zhenhuasu/mgame TAG=v1.2.3

# 2. 在 prod overlay 内用不可变 tag 覆盖全部 10 个服务
cd deploy/k8s/overlays/prod
for svc in gate game guild rank chat mail activity pay world center; do
  kustomize edit set image "ghcr.io/zhenhuasu/mgame/${svc}:v1.2.3"
done

# 3. 应用并等待就绪
kubectl apply -k .
for svc in gate game guild rank chat mail activity pay world center; do
  kubectl -n mgame rollout status "deploy/${svc}"
done
```

> 当前 Deployment 使用 `strategy: Recreate` + 单副本，更新时会有短暂中断。
> gate/game 进程内的在线态不会跨 Pod 保留，客户端需要重连/重登。

---

## 6. 验证与排障

### 6.1 基础检查

```bash
kubectl -n mgame get pods -o wide
kubectl -n mgame get svc
kubectl -n mgame get ingress
kubectl -n mgame get events --sort-by=.lastTimestamp
```

所有 Pod 应处于 `Running` 且 readiness 通过。

### 6.2 查看日志

```bash
kubectl -n mgame logs deploy/gate --tail=200
kubectl -n mgame logs deploy/game --tail=200
kubectl -n mgame logs deploy/center --tail=200
kubectl -n mgame logs mongo-0 --tail=200
```

### 6.3 健康检查

- center：`/healthz`（存活/启动）、`/readyz`（就绪）
- 其他服务：liveness 使用 metrics `/metrics`，startup/readiness 使用 TCP 业务端口

手动验证 center：

```bash
kubectl -n mgame port-forward svc/center 8808:8808
curl -fsS http://127.0.0.1:8808/healthz
curl -fsS http://127.0.0.1:8808/readyz
curl -fsS 'http://127.0.0.1:8808/api/v1/client/servers'
```

### 6.4 metrics

每个 Service 都暴露 metrics 端口，可在集群内抓取：

```bash
kubectl -n mgame port-forward svc/game 9102:9102
curl -fsS http://127.0.0.1:9102/metrics | grep mgame_
```

Prometheus 在集群内抓取时，target 可直接使用：

```text
gate.mgame.svc:9101
game.mgame.svc:9102
guild.mgame.svc:9104
rank.mgame.svc:9105
chat.mgame.svc:9106
mail.mgame.svc:9107
activity.mgame.svc:9108
pay.mgame.svc:9110
center.mgame.svc:9109
world.mgame.svc:9112
```

### 6.5 配置不生效

Pod 通过 `subPath` 挂载 `mgame-config` Secret 中的单个文件。
更新 Secret / 配置后，`subPath` 不会自动刷新到运行中的容器，需要重启对应 Deployment：

```bash
kubectl -n mgame rollout restart deploy/gate
kubectl -n mgame rollout restart deploy/game
```

### 6.6 Ingress / WebSocket 排障

```bash
kubectl -n mgame describe ingress mgame
kubectl -n ingress-nginx logs deploy/ingress-nginx-controller --tail=200
```

确认：

- `advertise` 的 host/path 与 Ingress 一致
- TLS Secret 存在且证书匹配域名
- WebSocket 路径为 `/ws`
- Ingress 注解保留了长连接配置（`proxy-read-timeout` / `proxy-send-timeout` / `proxy-buffering`）

---

## 7. 更新、回滚与卸载

### 7.1 更新镜像

自动发布由 `release.yml` 完成；手动发布时用 `kustomize edit set image` 固定不可变 tag，然后：

```bash
kubectl apply -k deploy/k8s/overlays/prod
kubectl -n mgame rollout status deploy/game
```

### 7.2 回滚

```bash
kubectl -n mgame rollout undo deploy/game
kubectl -n mgame rollout undo deploy/gate
```

### 7.3 卸载

```bash
# 开发环境：会删除 dev-deps、业务资源以及命名空间
kubectl delete -k deploy/k8s/overlays/dev

# 生产环境：删除 mgame 命名空间及其中业务资源；外部 etcd/Mongo/Redis 不受影响
kubectl delete -k deploy/k8s/overlays/prod
```

> 删除命名空间会级联删除其中的 PVC。开发环境如需要保留数据，请先备份或单独保留 PVC。

### 7.4 CI/CD 自动发布

- push `main`：构建 `ghcr.io/zhenhuasu/mgame/<service>:sha-<short>` + `dev`，自动部署 `overlays/dev`。
- 稳定 tag `vX.Y.Z`：构建版本镜像 + `latest`，在 `production` Environment 审批后自动部署 `overlays/prod`。
- 预发布 tag（含 `-`）：只出镜像，不部署。
- 生产部署前会校验 `mgame-config` Secret 存在。
- 详细配置、Secrets、回滚与排障见 `.github/workflows/README.md`。

---

## 8. 注意事项与限制

- **镜像仓库**：默认 GHCR `ghcr.io/zhenhuasu/mgame/<service>`；若包为 private，需要给 `mgame` 命名空间配置 `ghcr-pull` imagePullSecret。
- **单副本限制**：当前 `advertise` 是静态配置，多副本会注册相同地址。需要多 game 副本时，应改为 StatefulSet/headless，或为每个 Pod 注入不同配置。
- **更新中断**：`strategy: Recreate` + 单副本意味着更新期间服务短暂不可用。
- **在线态不持久**：gate/game 的在线会话在进程内存中，Pod 重建后客户端需要重连/重登。
- **配置无环境变量插值**：`config.LoadYAML` 不解析 `${VAR}`，配置文件必须直接写具体值，或通过 Secret 管理完整 YAML。
- **Secret 不是加密存储**：K8s Secret 只是 base64 编码，生产应使用 External Secrets / Sealed Secrets / KMS 等方案。
- **etcd client 只支持 endpoints**：当前服务端 etcd 客户端不支持 TLS 证书配置；生产 etcd 需要允许集群内明文访问，或后续扩展客户端 TLS 支持。
- **dev-deps 仅限开发**：单副本、无认证、无 TLS，不要用于生产。
- **数据持久化**：dev-deps 使用 PVC；删除命名空间或 PVC 会丢失数据。
- **activity 热更**：容器内 `activities.pb` 来自镜像。K8s 中如需热更，需要额外挂载可写数据卷并执行 `kill -HUP <pid>`，或直接构建新镜像。
- **metrics 没有 ServiceMonitor**：当前只提供 Service metrics 端口，未包含 Prometheus Operator 的 ServiceMonitor；可复用仓库 `deploy/monitoring` 的抓取方式或自行配置集群内发现。
