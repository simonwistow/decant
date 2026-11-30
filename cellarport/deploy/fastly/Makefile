# Fastly Compute. Needs the Fastly CLI and a token (FASTLY_API_TOKEN in
# cellarport/secrets/deploy, or `fastly profile create`).
#
#   make -C cellarport/deploy/fastly serve    run locally with Viceroy on :7676
#   make -C cellarport/deploy/fastly deploy   build and deploy
#
# Fastly Compute has no environment variables, so the look is chosen when
# building: THEME=rack make -C cellarport/deploy/fastly deploy (default spill).
#
# The first deploy creates the service and asks for a domain (accept the
# suggested *.edgecompute.app one); put the service ID it prints into
# fastly.toml's service_id and commit it.

SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

CELLARPORT := $(abspath ../..)
include ../deploy-env.mk
export FASTLY_API_TOKEN ?= $(call deploy_var,FASTLY_API_TOKEN)
export VERSION
FASTLY := fastly

.PHONY: help serve build deploy tail
help:
	@echo "Targets: serve (local Viceroy on :7676), build, deploy, tail"

serve:
	$(FASTLY) compute serve

build:
	$(FASTLY) compute build

deploy:
	$(FASTLY) compute publish

tail:
	$(FASTLY) log-tail
