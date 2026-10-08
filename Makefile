MODULES := $(shell go list -m -f '{{.Dir}}')

COMPOSE := deployments/compose/compose.yaml

.PHONY: fmt build vet lint boundary test check test-integration demo dev dev-otel dev-down migrate

fmt:
	@out=$$(gofmt -l $(MODULES)); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

build:
	@for d in $(MODULES); do echo "==> build $$d"; (cd "$$d" && go build -o /dev/null ./...) || exit 1; done

vet:
	@for d in $(MODULES); do echo "==> vet $$d"; (cd "$$d" && go vet ./...) || exit 1; done

lint:
	@golangci-lint --version >/dev/null 2>&1 || { \
		echo "golangci-lint not installed: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0"; \
		exit 1; }
	@for d in $(MODULES); do echo "==> lint $$d"; (cd "$$d" && golangci-lint run ./...) || exit 1; done

boundary:
	@./scripts/check-boundaries.sh

test:
	@for d in $(MODULES); do echo "==> test $$d"; (cd "$$d" && go test ./...) || exit 1; done

check: fmt build vet lint boundary test

# Integration tests: need a Postgres (make dev) — run schema migrations then
# the `integration`-tagged tests. Skips cleanly when DATABASE_URL is unset.
test-integration:
	@DATABASE_URL=$${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable} \
		go run ./cmd/asmita migrate -schema audit -dir modules/audit/migrations up
	@DATABASE_URL=$${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable} \
		go run ./cmd/asmita migrate -schema directory -dir modules/directory/migrations up
	@for d in $(MODULES); do echo "==> test-integration $$d"; (cd "$$d" && go test -tags=integration ./...) || exit 1; done

# M0.7 end-to-end traced proof: request -> outbox -> audit -> inbox (D006).
demo:
	@DATABASE_URL=$${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable} \
		./scripts/demo.sh

dev:
	docker compose -f $(COMPOSE) up -d --wait

dev-otel:
	docker compose -f $(COMPOSE) --profile otel up -d --wait

dev-down:
	docker compose -f $(COMPOSE) down

migrate:
	@test -n "$(schema)" || (echo "usage: make migrate schema=<name> dir=<migrations-dir> [direction=up|down] [dsn=<DATABASE_URL>]" && exit 1)
	@test -n "$(dir)" || (echo "usage: make migrate schema=<name> dir=<migrations-dir> [direction=up|down]" && exit 1)
	@test "$(direction)" = "up" -o "$(direction)" = "down" -o -z "$(direction)" \
		|| (echo "direction must be up or down" && exit 1)
	@DATABASE_URL=$(if $(dsn),$(dsn),postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable) \
		go run ./cmd/asmita migrate -schema $(schema) -dir $(dir) $(if $(direction),$(direction),up)
