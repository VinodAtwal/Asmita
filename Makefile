MODULES := $(shell go list -m -f '{{.Dir}}')

COMPOSE := deployments/compose/compose.yaml

.PHONY: fmt build vet lint boundary docs-links test check test-integration demo dev dev-otel dev-down migrate oidc-conformance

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

docs-links:
	@./scripts/check-docs-links.sh

test:
	@for d in $(MODULES); do echo "==> test $$d"; (cd "$$d" && go test ./...) || exit 1; done

check: fmt build vet lint boundary docs-links test

# Integration tests: need a Postgres (make dev) — migrate both schemas, apply the
# login-role passwords from env (Q2=C; the migration carries no secret), then run
# the `integration`-tagged tests serially (-p 1: the migrate replay test drops and
# recreates the login roles, so it must not race the HTTP suites). Skips cleanly
# when DATABASE_URL is unset.
test-integration:
	@set -e; \
	DATABASE_URL=$${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable}; \
	TENANT_LOGIN_PASSWORD=$${TENANT_LOGIN_PASSWORD:-tenantlogin}; \
	SYSTEM_LOGIN_PASSWORD=$${SYSTEM_LOGIN_PASSWORD:-systemlogin}; \
	TENANT_DATABASE_URL=$${TENANT_DATABASE_URL:-postgres://tenant_login:$$TENANT_LOGIN_PASSWORD@localhost:5432/asmita?sslmode=disable}; \
	SYSTEM_DATABASE_URL=$${SYSTEM_DATABASE_URL:-postgres://system_login:$$SYSTEM_LOGIN_PASSWORD@localhost:5432/asmita?sslmode=disable}; \
	LOOKUP_DATABASE_URL=$${LOOKUP_DATABASE_URL:-$$TENANT_DATABASE_URL}; \
	export DATABASE_URL TENANT_LOGIN_PASSWORD SYSTEM_LOGIN_PASSWORD TENANT_DATABASE_URL SYSTEM_DATABASE_URL LOOKUP_DATABASE_URL; \
	go run ./cmd/asmita migrate -schema audit -dir modules/audit/migrations up; \
	go run ./cmd/asmita migrate -schema directory -dir modules/directory/migrations up; \
	go run ./cmd/asmita migrate -schema authn -dir modules/authn/migrations up; \
	go run ./cmd/asmita migrate -schema authz -dir modules/authz/migrations up; \
	go run ./cmd/asmita provision-logins; \
	for d in $(MODULES); do echo "==> test-integration $$d"; (cd "$$d" && go test -tags=integration -p 1 ./...) || exit 1; done

# OIDF conformance suite (D016 §7.12): starts Asmita with the login stub, seeds
# the conformance tenant/clients, drives Config OP + Basic OP via the suite REST
# API and fails on FAILED. Requires docker + the pinned suite image.
oidc-conformance:
	@./scripts/oidc-conformance.sh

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
