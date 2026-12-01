# Development tasks. CI runs the same targets (.github/workflows/ci.yml).

GO_PROJECT := github.com/entrepotproj/crossplane-provider
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
WORK       := $(CURDIR)/.work
IMAGE      ?= provider-entrepot:dev
XPKG       ?= provider-entrepot.xpkg

.PHONY: help generate build test test-integration lint image xpkg run

help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-18s %s\n", $$1, $$2}'

generate: ## Regenerate the schema, metadata, APIs, controllers, CRDs and examples
	go build -o $(WORK)/bin/goimports golang.org/x/tools/cmd/goimports
	cd apis && PATH=$(WORK)/bin:$$PATH go generate -tags generate .

build: ## Build the provider binary into bin/
	go build -o bin/provider -ldflags "-X $(GO_PROJECT)/internal/version.Version=$(VERSION)" ./cmd/provider

test: ## Unit tests (integration tests skip without a server)
	go test ./...

test-integration: ## Integration tests: ENTREPOT_BINARY (and Postgres) or ENTREPOT_URL/ENTREPOT_TOKEN
	go test -count=1 -v ./test/integration/

lint: ## go vet and gofmt
	go vet ./...
	test -z "$$(gofmt -l apis cmd config internal test)"

image: ## Build the provider image for this platform
	docker buildx build --load --build-arg VERSION=$(VERSION) -t $(IMAGE) .

xpkg: image ## Build the Crossplane package (needs the crossplane CLI)
	crossplane xpkg build --package-root=package --examples-root=examples \
	  --embed-runtime-image=$(IMAGE) --package-file=$(XPKG)

run: ## Run the provider against the current kubeconfig, after applying the CRDs
	kubectl apply --server-side -f package/crds
	go run ./cmd/provider --debug --certs-dir=
