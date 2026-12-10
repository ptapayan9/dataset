.PHONY: up run web test e2e

up:
	docker compose up -d --wait

run:
	go run ./cmd/server

web:
	cd web && npm install && npm run dev

test:
	MES_REQUIRE_DB=1 go test -race ./...
	cd db && MES_REQUIRE_DB=1 go test ./...

e2e:
	scripts/e2e.sh

SWAG := go run github.com/swaggo/swag/cmd/swag@v1.16.6

.PHONY: swagger swagger-check

# Regenerate the OpenAPI spec from handler annotations, then the page's client.
swagger:
	$(SWAG) fmt -d ./api,./cmd/server
	$(SWAG) init -g main.go -d ./cmd/server,./api -o docs/swagger --parseDependency --requiredByDefault --outputTypes json,yaml
	cd web && npx orval --config orval.config.ts

# Fail if the committed spec or client is stale.
swagger-check: swagger
	git diff --exit-code -- docs/swagger web/src/api api cmd/server

.PHONY: scaffold
# Create a new entity package: make scaffold DOMAIN=quality ENTITY=widget
scaffold:
	go run ./cmd/scaffold -domain $(DOMAIN) -entity $(ENTITY)

.PHONY: image image-push

# Image tag: the commit, plus -dirty for uncommitted changes (ECR tags are immutable).
TAG ?= $(shell git rev-parse --short HEAD)$(shell git diff --quiet HEAD || echo -dirty)

image:
	docker buildx build --platform linux/amd64 -t mes:$(TAG) --load .

# Build and push to the cluster's ECR repository; prints the tag for infra/app.
image-push:
	$(eval REPO := $(shell terraform -chdir=infra/cluster output -raw ecr_repository_url))
	$(eval REGION := $(shell terraform -chdir=infra/cluster output -raw region))
	aws ecr get-login-password --region $(REGION) | docker login --username AWS --password-stdin $(firstword $(subst /, ,$(REPO)))
	docker buildx build --platform linux/amd64 -t $(REPO):$(TAG) --push .
	@echo "image_tag = \"$(TAG)\""
