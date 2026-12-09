REGISTRY ?= registry.example.com/mgame
TAG ?= dev
PLATFORMS ?= linux/amd64,linux/arm64
GOPROXY ?= https://proxy.golang.org,direct
COMPOSE ?= docker compose -f deploy/docker/docker-compose.yml
DOCKER_BUILD_ARGS ?= --build-arg GOPROXY=$(GOPROXY)
SERVICES := gate game guild rank chat mail activity pay center

.PHONY: data data-test docker-build docker-buildx docker-push compose-up compose-down compose-logs k8s-dev k8s-prod k8s-render

data:
	./tools/excelgen/gen.sh

data-test:
	PYTHONPATH=tools/excelgen python3 -m unittest discover -s tools/excelgen -p 'test_*.py'

docker-build:
	@for service in $(SERVICES); do \
		echo "==> building $$service"; \
		docker build $(DOCKER_BUILD_ARGS) --target $$service -t $(REGISTRY)/$$service:$(TAG) . || exit 1; \
	done

docker-buildx:
	@for service in $(SERVICES); do \
		echo "==> building $$service for $(PLATFORMS)"; \
		docker buildx build $(DOCKER_BUILD_ARGS) --platform $(PLATFORMS) --target $$service \
			-t $(REGISTRY)/$$service:$(TAG) --push . || exit 1; \
	done

docker-push: docker-buildx

compose-up:
	$(COMPOSE) up -d --build

compose-down:
	$(COMPOSE) down

compose-logs:
	$(COMPOSE) logs -f --tail=200

k8s-dev:
	kubectl apply -k deploy/k8s/overlays/dev

k8s-prod:
	kubectl apply -k deploy/k8s/overlays/prod

k8s-render:
	kubectl kustomize deploy/k8s/overlays/dev
