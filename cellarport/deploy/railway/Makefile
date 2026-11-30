# Railway. Needs the Railway CLI, logged in, and a project and service linked
# from the decant repository root (`railway link`). In the service settings,
# set "Config-as-code file" to cellarport/deploy/railway/railway.json.
# The look is the service variable CELLARPORT_THEME (spill or rack):
#   railway variables --set CELLARPORT_THEME=rack
#
#   make -C cellarport/deploy/railway deploy

SHELL := /bin/bash
.DEFAULT_GOAL := help
REPO := $(abspath ../../..)
CELLARPORT := $(abspath ../..)
include ../deploy-env.mk
export RAILWAY_TOKEN ?= $(call deploy_var,RAILWAY_TOKEN)

.PHONY: help deploy logs
help:
	@echo "Targets: deploy (upload the repository and build on Railway), logs"

deploy:
	cd $(REPO) && railway up --detach

logs:
	cd $(REPO) && railway logs
