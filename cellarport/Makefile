# cellarport: run, test and build locally; deploy with deploy/<platform>.

.DEFAULT_GOAL := help
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: help run test edge-build docker-build check smoke
help:
	@echo "Targets:"
	@echo "  run           Serve on http://localhost:8080"
	@echo "  test          Unit tests, plus a build for Fastly Compute"
	@echo "  edge-build    Build the Fastly Compute (wasip1) binary"
	@echo "  docker-build  Build the container image (tagged cellarport:$(VERSION))"
	@echo "  smoke         Check every deployed site, by platform URL and cellarport.wine name"
	@echo "                (EXPECT=<version> to require it; SITES='<url> ...' for others)"
	@echo "Deploy: make -C deploy/{fly,fastly,exedev,railway,cloudrun} help; Render uses deploy/render/render.yaml"

run:
	go run ./cmd/server

test: edge-build
	go vet ./...
	go test -race ./...
	go test -run TestAllocationBudget ./site   # skipped under -race

edge-build:
	GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -o /dev/null ./cmd/edge

# EXPECT and SITES are optional: the version every site must serve, and
# URLs to check instead of every deployment.
smoke:
	go run ./cmd/smoke $(if $(EXPECT),-version $(EXPECT)) $(SITES)

docker-build:
	cd .. && docker build -f cellarport/deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) -t cellarport:$(VERSION) .
