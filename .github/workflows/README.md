# CI/CD 使用说明

本目录包含 mgame 的 GitHub Actions 工作流：

| 文件 | 作用 |
|---|---|
| `ci.yml` | 可复用 CI：PR 检查 + 供 `release.yml` 调用；检查数据表、协议、Go、Web-GM、K8s 清单、镜像冒烟构建。 |
| `release.yml` | 发布：`main` 推 dev 镜像并部署开发环境；稳定 `v*` tag 推版本镜像，审批后部署生产。 |

镜像统一推送到 **GitHub Container Registry (GHCR)**：

```text
ghcr.io/<owner>/<repo>/<service>:<tag>
```

本仓库默认即：

```text
ghcr.io/zhenhuasu/mgame/<service>:<tag>
```

---

## 1. 触发规则与 tag 策略

| 事件 | 主 tag | 浮动别名 | 部署目标 |
|---|---|---|---|
| Pull Request | 不推送（仅冒烟构建） | — | 无 |
| push `main` | `sha-<7位短哈希>` | `dev` | 开发环境（自动） |
| push `v1.2.3` | `v1.2.3` | `latest` | 生产环境（Environment 审批后自动） |
| push `v1.2.3-rc1` | `v1.2.3-rc1` | 无 | 仅出镜像，不自动部署 |

约定：

- **部署始终使用不可变 tag**：开发用 `sha-*`，生产用 `vX.Y.Z`。
- `dev` / `latest` 只是便于人工查看和手动部署的浮动别名，不作为自动部署依据。
- 预发布版本（tag 中含 `-`）不会打 `latest`，也不会自动部署生产。
- 10 个服务共用同一个 tag，保证一次发布内版本一致。

---

## 2. 首次接入（仓库配置）

### 2.1 Environments

在仓库 `Settings -> Environments` 创建：

| Environment | 建议配置 |
|---|---|
| `development` | 无保护规则即可。 |
| `production` | 配置 **Required reviewers**（人工审批），可选限制可部署分支为 `v*` tag。 |

`release.yml` 的 `deploy-prod` 会停在 `production` Environment，审批通过后才执行。

### 2.2 Secrets

在仓库 `Settings -> Secrets and variables -> Actions -> Secrets` 添加：

| Secret | 内容 |
|---|---|
| `KUBE_CONFIG_DEV` | 开发集群 kubeconfig 的 **base64** 编码 |
| `KUBE_CONFIG_PROD` | 生产集群 kubeconfig 的 **base64** 编码 |

生成 base64（注意不要换行丢失）：

```bash
# macOS
base64 -i ~/.kube/config-dev | tr -d '\n' | pbcopy
# Linux
base64 -w0 ~/.kube/config-dev
```

工作流会用 `base64 -d` 还原成 `$RUNNER_TEMP` 下的临时 kubeconfig，不落盘到仓库。

### 2.3 Variables（可选）

| Variable | 默认值 | 说明 |
|---|---|---|
| `GOPROXY` | `https://proxy.golang.org,direct` | 构建镜像时的 Go 模块代理，网络受限可改为 `https://goproxy.cn,direct`。 |

> `ci.yml` / `release.yml` 已把 `vars.GOPROXY` 注入 bake；未配置时回退默认值。

### 2.4 GHCR 包可见性

首次推送后，10 个镜像包默认可能是 **private**。若集群不配置拉取凭据，需要把它们改为 public：

1. 打开仓库首页右侧 `Packages`，或访问 `https://github.com/users/<owner>/packages?repo_name=<repo>`。
2. 进入每个 `<service>` 包 → `Package settings` → `Change visibility` → `Public`。

若必须保持 private，则需要：

```bash
kubectl -n mgame create secret docker-registry ghcr-pull \
  --docker-server=ghcr.io \
  --docker-username=<github-user> \
  --docker-password=<PAT-with-read:packages>
```

并在 `deploy/k8s/base/deployments.yaml` 的 Pod `spec` 中加入：

```yaml
imagePullSecrets:
  - name: ghcr-pull
```

### 2.5 生产 Kubernetes 前置

`deploy/k8s/base` **不再生成** `mgame-config`，生产必须提前准备：

```bash
# 1. 命名空间
kubectl create namespace mgame --dry-run=client -o yaml | kubectl apply -f -

# 2. 10 份完整配置（内容参考 deploy/k8s/base/config/，替换外部地址与密钥）
kubectl -n mgame create secret generic mgame-config \
  --from-file=gate.yaml=/path/to/gate.yaml \
  --from-file=game.yaml=/path/to/game.yaml \
  --from-file=guild.yaml=/path/to/guild.yaml \
  --from-file=rank.yaml=/path/to/rank.yaml \
  --from-file=chat.yaml=/path/to/chat.yaml \
  --from-file=mail.yaml=/path/to/mail.yaml \
  --from-file=activity.yaml=/path/to/activity.yaml \
  --from-file=pay.yaml=/path/to/pay.yaml \
  --from-file=world.yaml=/path/to/world.yaml \
  --from-file=center.yaml=/path/to/center.yaml

# 3. Ingress TLS
kubectl -n mgame create secret tls mgame-tls \
  --cert=/path/to/fullchain.pem \
  --key=/path/to/privkey.pem
```

生产更推荐用 **External Secrets / Sealed Secrets / KMS** 管理完整 YAML，而不是把明文配置提交到仓库。

`deploy-prod` 在 apply 前会执行：

```bash
kubectl -n mgame get secret mgame-config
```

缺失会直接失败，避免用占位配置覆盖生产。

---

## 3. 工作流细节

### 3.1 `ci.yml`

| Job | 内容 |
|---|---|
| `data` | 安装 Go/Python/protoc 36.2/gogofaster；`make data-test`、`make data`；对 `data/generated`、`gamedata` 做生成物漂移检查。 |
| `proto` | 安装 gogofaster + protoc-gen-msg；执行 `./proto/gen.sh`；对 `proto/` 做生成物漂移检查。 |
| `go` | `go mod tidy` 校验；`gofmt -l .`；`go build ./...`；`go vet ./...`；`go test -race ./...`。 |
| `web` | Node 24；`npm ci`、`npm run typecheck`、`npm run build`，并校验 `center/webui/dist/index.html`。 |
| `manifests` | `kubectl kustomize` 渲染 dev/prod overlay。 |
| `docker` | 仅 PR：QEMU + Buildx，构建全部 10 个 target（amd64、不推送）做冒烟验证。 |

> `data` / `proto` 的漂移检查意味着：改了 Excel 或 `.proto` 后，必须在本地重新生成并提交生成物，否则 CI 失败。

### 3.2 `release.yml`

```
ci -> prepare -> build -> deploy-dev / deploy-prod
```

- `ci`：直接复用 `ci.yml`，发布前强制全绿。
- `prepare`：根据 `main` / 稳定 tag / 预发布 tag 计算 `registry`、`image_tag`、`alias_tag`、`deploy_env`。
- `build`：GHCR 登录 + QEMU + Buildx，`docker/bake-action` 多架构构建并推送。
- `deploy-dev`：用 `sha-*` 覆盖 dev overlay 镜像 tag，`kubectl apply -k`，等待 10 个 Deployment 就绪。
- `deploy-prod`：`production` Environment 审批；校验 `mgame-config`；用版本 tag 覆盖 prod overlay；apply 并等待就绪。

---

## 4. 本地复现

### 4.1 与 CI 相同的检查

```bash
# 数据表
make data-test
make data
git status --porcelain -- data/generated gamedata

# 协议
./proto/gen.sh
git status --porcelain -- proto

# Go
go mod tidy && git diff --exit-code -- go.mod go.sum
gofmt -l .
go build ./...
go vet ./...
go test -race ./...

# Web-GM
cd web && npm ci && npm run typecheck && npm run build && cd ..

# K8s 渲染
kubectl kustomize deploy/k8s/overlays/dev > /dev/null
kubectl kustomize deploy/k8s/overlays/prod > /dev/null
```

### 4.2 本地构建镜像

```bash
# 单架构本地构建
make docker-build TAG=dev

# 用 bake 构建指定服务（单架构并加载到本地）
docker buildx bake gate --set '*.platform=linux/amd64' --load

# 本地多架构构建并推送（需先登录 GHCR）
echo "$GHCR_TOKEN" | docker login ghcr.io -u <user> --password-stdin
make docker-push TAG=dev ALIAS_TAG=dev
```

### 4.3 查看 bake 最终配置

```bash
docker buildx bake --file docker-bake.hcl --print
```

---

## 5. 回滚

方式一：直接回滚 Deployment（最快）：

```bash
kubectl -n mgame rollout undo deploy/gate
kubectl -n mgame rollout status deploy/gate
```

方式二：重新部署上一个稳定版本镜像：

```bash
cd deploy/k8s/overlays/prod
for svc in gate game guild rank chat mail activity pay world center; do
  kustomize edit set image "ghcr.io/zhenhuasu/mgame/${svc}:v1.2.2"
done
kubectl apply -k .
```

> 因为 Deployment 使用 `strategy: Recreate` + 单副本，回滚会有短暂中断；gate/game 在线态不跨 Pod 保留，客户端需重连/重登。

---

## 6. 常见问题

| 现象 | 排查 |
|---|---|
| `ImagePullBackOff` | GHCR 包是否 public；私有则是否配置 `ghcr-pull` imagePullSecret 且有 `read:packages` 权限。 |
| `deploy-prod` 报缺少 Secret | 生产 `mgame` 命名空间是否已创建 `mgame-config`。 |
| Pod 启动但配置是占位值 | 是否误用 `deploy/k8s/base` 或旧版本清单；base 已不再生成 Secret。 |
| `data` job 漂移失败 | 本地执行 `make data` 并提交 `data/generated` 与 `gamedata` 生成物。 |
| `proto` job 漂移失败 | 本地执行 `./proto/gen.sh` 并提交 `proto/`；若仅因 protoc 版本不同，统一到 36.2。 |
| `kustomize edit set image` 找不到镜像 | overlay 中 `images.name` 必须为 `ghcr.io/zhenhuasu/mgame/<service>`。 |
| 多架构构建 arm64 失败 | 是否安装 QEMU；`docker/setup-qemu-action` 是否执行。 |
| GHCR `denied` | 仓库 Actions 权限是否允许 `packages: write`；组织限制时改用 PAT。 |
| Workflow YAML 语法错误 | 本地安装 `actionlint` 后运行 `actionlint`。 |

---

## 7. 安全与限制

- `KUBE_CONFIG_*` 只存在于 GitHub Secrets，工作流解码到 runner 临时目录，不写入仓库。
- `production` 建议强制人工审批；`main` 直接部署 `development`。
- 镜像 tag 不可变（`sha-*` / `vX.Y.Z`）是自动部署的前提；不要手工移动这些 tag。
- 当前 K8s 为单副本 + `Recreate`，不支持滚动多副本；`advertise` 为静态值，多副本需改造。
- `mgame-config` 中的密钥属于敏感信息，生产请使用 External Secrets / Sealed Secrets，而不是提交到 Git。
- 本方案只使用 `GITHUB_TOKEN` 推送 GHCR；若组织策略禁止，需改用具备 `write:packages` 的 PAT。
