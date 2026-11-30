# exe.dev: one VM running cellarport as a systemd service.
# Needs an exe.dev account with your ssh key registered. The VM name is
# VM=<name>, or the first label of EXE_DOMAIN in cellarport/secrets/deploy.
#
#   make -C cellarport/deploy/exedev VM=cellarport create   once
#   make -C cellarport/deploy/exedev VM=cellarport deploy

SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

CELLARPORT := $(abspath ../..)
include ../deploy-env.mk
VM      ?= $(firstword $(subst ., ,$(call deploy_var,EXE_DOMAIN)))
HOST    := $(VM).exe.xyz
ARCH    ?= amd64
PORT    := 8000
DIR     := cellarport
THEME   ?= spill
SSHOPTS := -o BatchMode=yes -o StrictHostKeyChecking=accept-new
SSH     := ssh $(SSHOPTS) $(HOST)

.PHONY: help need-vm create deploy status logs
help:
	@echo "Targets (need VM=<name>; the host is <name>.exe.xyz):"
	@echo "  create   Create the VM and make port $(PORT) public"
	@echo "  deploy   Build for linux/$(ARCH), copy it, restart the service, check /readyz (THEME=spill|rack)"
	@echo "  status, logs"

need-vm:
	@test -n "$(VM)" || (echo "give the VM name: make VM=<name> <target>" && exit 1)

create: need-vm
	ssh exe.dev new --name=$(VM)
	ssh exe.dev share port $(VM) $(PORT)
	ssh exe.dev share set-public $(VM)

deploy: need-vm
	mkdir -p $(CELLARPORT)/bin/exedev
	cd $(CELLARPORT) && CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath \
	  -ldflags="-s -w -X main.version=$(VERSION)" -o bin/exedev/server ./cmd/server
	$(SSH) 'mkdir -p $(DIR)'
	scp -q $(SSHOPTS) $(CELLARPORT)/bin/exedev/server $(HOST):$(DIR)/server.new
	scp -q $(SSHOPTS) cellarport.service $(HOST):$(DIR)/cellarport.service.new
	$(SSH) 'cd $(DIR) && mv server.new server && chmod 755 server; \
	  sed "s|@USER@|$$USER|g; s|@DIR@|$$HOME/$(DIR)|g; s|@THEME@|$(THEME)|g" cellarport.service.new > cellarport.service && rm cellarport.service.new; \
	  sudo install -m 644 cellarport.service /etc/systemd/system/cellarport.service; \
	  sudo systemctl daemon-reload && sudo systemctl enable cellarport >/dev/null 2>&1; sudo systemctl restart cellarport; \
	  for i in 1 2 3 4 5 6 7 8 9 10; do \
	    if curl -fsS http://127.0.0.1:$(PORT)/readyz >/dev/null 2>&1; then echo "Healthy: https://$(HOST)"; exit 0; fi; sleep 1; \
	  done; echo "cellarport did not become ready:" >&2; sudo journalctl -u cellarport -n 30 --no-pager >&2; exit 1'
	rm -rf $(CELLARPORT)/bin/exedev

status: need-vm
	$(SSH) 'systemctl status cellarport --no-pager'

logs: need-vm
	$(SSH) 'sudo journalctl -u cellarport -f'
