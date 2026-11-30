# Google Cloud Run. Needs gcloud, logged in, and in cellarport/secrets/deploy
# GCP_PROJECT and GCP_REGION. Once: create an Artifact Registry repository
# named cellarport in that region (make setup).
#
#   make -C cellarport/deploy/cloudrun setup    once
#   make -C cellarport/deploy/cloudrun deploy

SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help
REPO := $(abspath ../../..)
CELLARPORT := $(abspath ../..)
include ../deploy-env.mk
PROJECT ?= $(call deploy_var,GCP_PROJECT)
REGION  ?= $(call deploy_var,GCP_REGION)
THEME   ?= spill

.PHONY: help need setup deploy
help:
	@echo "Targets (project $(PROJECT), region $(REGION)): setup (once), deploy"

need:
	@test -n "$(PROJECT)" && test -n "$(REGION)" || (echo "set GCP_PROJECT and GCP_REGION in cellarport/secrets/deploy" && exit 1)

setup: need
	gcloud artifacts repositories create cellarport --project $(PROJECT) --location $(REGION) --repository-format docker

deploy: need
	cd $(REPO) && gcloud builds submit --project $(PROJECT) --config cellarport/deploy/cloudrun/cloudbuild.yaml \
	  --substitutions _REGION=$(REGION),_VERSION=$(VERSION),_THEME=$(THEME) .
