# Railway. Needs the Railway CLI and a project token (RAILWAY_TOKEN in
# cellarport/secrets/deploy, or DEPLOY_FILE=...). One-time setup of the
# service (its Dockerfile path, health check and domain) is in DEPLOYING.md.
#
#   make -C cellarport/deploy/railway deploy
#
# deploy uploads a `git archive` of HEAD, not the working directory, so
# untracked and ignored files (data/, secrets/) can never be sent. Commit
# first: uncommitted changes are not deployed.

SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

REPO       := $(abspath ../../..)
CELLARPORT := $(abspath ../..)
include ../deploy-env.mk
export RAILWAY_TOKEN ?= $(call deploy_var,RAILWAY_TOKEN)
SERVICE ?= $(or $(call deploy_var,RAILWAY_SERVICE_NAME),cellarport)
THEME   ?= spill

.PHONY: help need deploy logs
help:
	@echo "Targets (service $(SERVICE)):"
	@echo "  deploy   Upload HEAD and build it on Railway (THEME=spill|rack)"
	@echo "  logs     Show the service's deploy logs"

need:
	@test -n "$$RAILWAY_TOKEN" || (echo "set RAILWAY_TOKEN (a project token) in the deploy file" && exit 1)

deploy: need
	@src=$$(mktemp -d) && trap 'rm -rf "$$src"' EXIT && \
	  git -C $(REPO) archive HEAD | tar -x -C "$$src" && cd "$$src" && \
	  railway variables --service $(SERVICE) --skip-deploys \
	    --set VERSION=$(VERSION) --set CELLARPORT_THEME=$(THEME) >/dev/null && \
	  railway up --ci --service $(SERVICE)

logs: need
	cd $(REPO) && railway logs --service $(SERVICE)
