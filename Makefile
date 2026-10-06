MODULES := $(shell go list -m -f '{{.Dir}}')

.PHONY: build vet test check

build:
	@for d in $(MODULES); do echo "==> build $$d"; (cd "$$d" && go build ./...) || exit 1; done

vet:
	@for d in $(MODULES); do echo "==> vet $$d"; (cd "$$d" && go vet ./...) || exit 1; done

test:
	@for d in $(MODULES); do echo "==> test $$d"; (cd "$$d" && go test ./...) || exit 1; done

check: build vet test
