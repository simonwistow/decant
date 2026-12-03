# decant and cellarport: build, check and release. Run `make help` for a list.
# cellarport's own tasks (run it, deploy it) are in cellarport/Makefile.

SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)
BIN      ?= bin
GOLANGCI := golangci-lint

# The golangci-lint version CI pins (.github/workflows/ci.yml), such as v2.15.
CI_LINT_VERSION = $(shell sed -n 's/^ *version: *\(v[0-9.]*\).*/\1/p' .github/workflows/ci.yml 2>/dev/null | head -1)

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make <target>\n\n"} /^[a-zA-Z0-9_%-]+:.*##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)

##@ Build

.PHONY: build
build: ## Build decant and the cellarport server into bin/ (BIN=, GOOS=, GOARCH= to change)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/decant ./cmd/decant
	cd cellarport && CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(abspath $(BIN))/cellarport ./cmd/server

.PHONY: edge-build
edge-build: ## Build cellarport for Fastly Compute (wasip1) into bin/cellarport.wasm
	cd cellarport && GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(abspath $(BIN))/cellarport.wasm ./cmd/edge

.PHONY: docker-build
docker-build: ## Build cellarport's container image
	$(MAKE) -C cellarport docker-build VERSION=$(VERSION)

##@ Quality

.PHONY: test
test: ## Race-enabled tests of both modules, the wasip1 build and cellarport's memory budget
	go test -race -count=1 ./...
	$(MAKE) -C cellarport test

.PHONY: lint
lint: ## golangci-lint (the version CI pins) on both modules, the changelog lint, the wasip1 vet
	@have=$$($(GOLANGCI) --version | sed -n 's/.*version v\{0,1\}\([0-9.]*\).*/\1/p'); \
	case "$$have" in "$(CI_LINT_VERSION:v%=%)"*) ;; *) \
	  echo "warning: golangci-lint is $$have but CI pins $(CI_LINT_VERSION): findings can differ (upgrade: brew upgrade golangci-lint)" >&2;; esac
	$(GOLANGCI) run --config .github/golangci.yml ./...
	cd cellarport && $(GOLANGCI) run --config ../.github/golangci.yml ./...
	go run ./internal/cmd/changelog lint
	cd cellarport && GOOS=wasip1 GOARCH=wasm go vet ./cmd/edge

.PHONY: vuln
vuln: ## Scan both modules for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	cd cellarport && go run golang.org/x/vuln/cmd/govulncheck@latest ./...

.PHONY: smoke-local
smoke-local: ## Build cellarport, serve it locally and run the smoke test against it
	tools/smoke-local.sh

# Everything .github/workflows/ci.yml runs, on this machine. The image build
# needs Docker.
.PHONY: check
check: lint vuln test smoke-local build edge-build docker-build ## Everything CI runs (needs Docker)

##@ Release

# What release.yml does, before you tag: CI, then the packaged binaries for
# this platform... and every other: they cross-compile here, though the
# workflow builds each on its own runner. Pass the version you are about to
# tag, once `changelog release` has written its section:
# `make release-check VERSION=v0.2.0`. The image push is left to the workflow.
.PHONY: release-check
release-check: check ## Everything a release runs (VERSION=vX.Y.Z)
	tools/package-release.sh $(VERSION)
ifeq ($(origin VERSION),command line)
	go run ./internal/cmd/changelog check $(VERSION)
	go run ./internal/cmd/changelog notes $(VERSION) > /dev/null
else
	@echo "No VERSION given, so CHANGELOG.md was not checked for a release section: pass VERSION=vX.Y.Z."
endif

.PHONY: clean
clean: ## Remove build output
	rm -rf $(BIN) build dist
