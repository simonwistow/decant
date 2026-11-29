# Fly.io: cellarport's container on machines that stop when idle.
# Needs flyctl and, in cellarport/secrets/deploy: FLY_API_TOKEN,
# FLY_ORGANISATION, FLY_APP_NAME, FLY_REGION.
#
#   make -C cellarport/deploy/fly create   once
#   make -C cellarport/deploy/fly deploy

SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

CELLARPORT := $(abspath ../..)
REPO       := $(abspath ../../..)
include ../deploy-env.mk
export FLY_API_TOKEN ?= $(call deploy_var,FLY_API_TOKEN)
ORG    ?= $(call deploy_var,FLY_ORGANISATION)
APP    ?= $(call deploy_var,FLY_APP_NAME)
REGION ?= $(shell echo '$(call deploy_var,FLY_REGION)' | tr '[:upper:]' '[:lower:]')
FLY    := flyctl

.PHONY: help need-app create deploy status logs
help:
	@echo "Targets (app $(APP), organisation $(ORG), region $(REGION)):"
	@echo "  create   Create the app and allocate its addresses (once)"
	@echo "  deploy   Build the image on Fly's builder and release it"
	@echo "  status   Show machines and checks"
	@echo "  logs     Follow the log"

need-app:
	@test -n "$(APP)" && test -n "$(ORG)" && test -n "$(REGION)" || (echo "set FLY_APP_NAME, FLY_ORGANISATION and FLY_REGION in cellarport/secrets/deploy" && exit 1)
	@test -n "$$FLY_API_TOKEN" || (echo "set FLY_API_TOKEN in cellarport/secrets/deploy" && exit 1)

create: need-app
	$(FLY) apps create $(APP) --org $(ORG)
	$(FLY) ips allocate-v4 --shared --app $(APP)
	$(FLY) ips allocate-v6 --app $(APP)

deploy: need-app
	cd $(REPO) && $(FLY) deploy . --app $(APP) --config $(abspath fly.toml) \
	  --dockerfile cellarport/deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) \
	  --primary-region $(REGION) --ha=false
	@echo "Live at https://$(APP).fly.dev"

status: need-app
	$(FLY) status --app $(APP)

logs: need-app
	$(FLY) logs --app $(APP)
