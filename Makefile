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
