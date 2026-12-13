# 默认镜像仓库改为 GHCR，与 CI/CD 发布保持一致。
# 本地仍可覆盖：make docker-build REGISTRY=registry.example.com/mgame TAG=dev
REGISTRY ?= ghcr.io/zhenhuasu/mgame
TAG ?= dev
# 可选浮动别名 tag（main=dev，稳定版本=latest，预发布留空）。
ALIAS_TAG ?=
PLATFORMS ?= linux/amd64,linux/arm64
GOPROXY ?= https://proxy.golang.org,direct
COMPOSE ?= docker compose -f deploy/docker/docker-compose.yml
DOCKER_BUILD_ARGS ?= --build-arg GOPROXY=$(GOPROXY)
SERVICES := gate game guild rank chat mail activity pay world center

.PHONY: data data-test check docker-build docker-bake docker-buildx docker-push compose-up compose-down compose-logs k8s-dev k8s-prod k8s-render

# 从 Excel 重新生成 schema / proto / loader / validator / pb。
data:
	./tools/excelgen/gen.sh

# 生成器单元测试。
data-test:
	PYTHONPATH=tools/excelgen python3 -m unittest discover -s tools/excelgen -p 'test_*.py'

# 本地聚合检查：与 CI 的 data / go 关键步骤保持一致。
check:
	$(MAKE) data-test
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then \
		echo "以下文件未 gofmt："; \
		echo "$$files"; \
		exit 1; \
	fi
	go build ./...
	go vet ./...
	go test ./...

# 单架构本地构建（逐个 target，不推送）。
docker-build:
	@for service in $(SERVICES); do \
		echo "==> building $$service"; \
		docker build $(DOCKER_BUILD_ARGS) --target $$service -t $(REGISTRY)/$$service:$(TAG) . || exit 1; \
	done

# 使用 docker-bake.hcl 构建（默认不推送；多架构需要一个 buildx builder）。
# 只构建单个服务：make docker-bake SERVICE=gate 暂不支持，请直接用 docker buildx bake gate。
docker-bake:
	REGISTRY=$(REGISTRY) TAG=$(TAG) ALIAS_TAG=$(ALIAS_TAG) GOPROXY=$(GOPROXY) PLATFORMS=$(PLATFORMS) \
		docker buildx bake --file docker-bake.hcl

# 多架构构建并推送（CI 使用 docker/bake-action 完成同样的事）。
docker-buildx:
	REGISTRY=$(REGISTRY) TAG=$(TAG) ALIAS_TAG=$(ALIAS_TAG) GOPROXY=$(GOPROXY) PLATFORMS=$(PLATFORMS) \
		docker buildx bake --file docker-bake.hcl --push

docker-push: docker-buildx

compose-up:
	$(COMPOSE) up -d --build

compose-down:
	$(COMPOSE) down

compose-logs:
	$(COMPOSE) logs -f --tail=200

# 手动部署开发/生产；生产需提前创建 mgame-config Secret。
k8s-dev:
	kubectl apply -k deploy/k8s/overlays/dev

k8s-prod:
	kubectl apply -k deploy/k8s/overlays/prod

k8s-render:
	kubectl kustomize deploy/k8s/overlays/dev
