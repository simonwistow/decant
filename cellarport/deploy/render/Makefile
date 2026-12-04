# Render: builds cellarport from GitHub and deploys each push to main by
# itself, but only while Render's GitHub App can see the repository. A
# service created through the API from the public URL clones the code
# without it, and then pushes never reach Render: nothing fails, it just
# stays on the old commit. `check` catches that. Needs curl, jq and, in
# cellarport/secrets/deploy (or DEPLOY_FILE=...): RENDER_API_KEY, and
# RENDER_SERVICE_NAME unless the service is called cellarport.
#
#   make -C cellarport/deploy/render check    after pushing: did Render deploy the push by itself?
#   make -C cellarport/deploy/render status   recent deploys and what started them
#   make -C cellarport/deploy/render deploy   deploy GitHub's main by hand (when autodeploy didn't)

SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

CELLARPORT := $(abspath ../..)
REPO       := $(abspath ../../..)
include ../deploy-env.mk
export RENDER_API_KEY ?= $(call deploy_var,RENDER_API_KEY)
SERVICE ?= $(or $(call deploy_var,RENDER_SERVICE_NAME),cellarport)
BRANCH  ?= main

# api GETs (or, with -d, POSTs to) a Render API path. The key goes to curl
# on stdin as a header, never onto a command line.
API := api() { curl -fsS -H @- -H 'Accept: application/json' -H 'Content-Type: application/json' \
         "https://api.render.com/v1$$1" "$${@:2}" <<<"Authorization: Bearer $$RENDER_API_KEY"; }; \
       id=$$(api "/services?name=$(SERVICE)&limit=1" | jq -r '.[0].service.id // empty'); \
       test -n "$$id" || { echo "no Render service called $(SERVICE)"; exit 1; }; \
       pushed=$$(git -C $(REPO) ls-remote origin refs/heads/$(BRANCH) | cut -c1-40)

.PHONY: help need status check deploy
help:
	@echo "Targets (service $(SERVICE), branch $(BRANCH)):"
	@echo "  check    Fail unless Render deployed GitHub's $(BRANCH) by itself, as a push should"
	@echo "  status   Show recent deploys: status, what started them, commit"
	@echo "  deploy   Deploy GitHub's $(BRANCH) through the API (when autodeploy didn't)"

need:
	@test -n "$$RENDER_API_KEY" || (echo "set RENDER_API_KEY in the deploy file" && exit 1)

status: need
	@$(API); api "/services/$$id/deploys?limit=5" | \
	  jq -r '.[].deploy | [.createdAt[0:19], .status, .trigger, (.commit.id // "")[0:7]] | @tsv'

# A deploy of the pushed commit that Render started itself has trigger
# new_commit; one started by hand or through the API (manual, api) proves
# nothing about the next push.
check: need
	@$(API); short=$${pushed:0:7}; \
	  deploys=$$(api "/services/$$id/deploys?limit=10" | jq -c --arg c "$$pushed" '[.[].deploy | select(.commit.id == $$c)]'); \
	  if jq -e 'any(.trigger == "new_commit")' <<<"$$deploys" >/dev/null; then \
	    echo "ok: Render deployed $$short, GitHub's $(BRANCH), by itself: $$(jq -r 'map(select(.trigger == "new_commit"))[0].status' <<<"$$deploys")"; \
	  elif jq -e 'length > 0' <<<"$$deploys" >/dev/null; then \
	    echo "Render deployed $$short only by hand ($$(jq -r 'map(.trigger) | unique | join(", ")' <<<"$$deploys")), so autodeploy is unproven."; \
	    echo "Check again after the next push."; exit 1; \
	  else \
	    echo "Render has no deploy of $$short, GitHub's $(BRANCH)."; \
	    echo "If the push was more than a minute ago, Render's GitHub App probably can't see the repository:"; \
	    echo "grant it access (GitHub: Settings > Applications > Render > Configure), then push again,"; \
	    echo "or deploy this one by hand: make -C cellarport/deploy/render deploy"; exit 1; \
	  fi

deploy: need
	@$(API); api "/services/$$id/deploys" -d "{\"commitId\":\"$$pushed\"}" | \
	  jq -r '"started \(.id): \(.status), commit \(.commit.id[0:7])"'
