# Shared by the deploy Makefiles: read platform tokens and identifiers from
# cellarport/secrets/deploy (KEY=VALUE, git-ignored), so nothing has to be
# exported by hand. `$(call deploy_var,NAME)` is NAME's value, or empty.
# Values only ever go into recipes' environments, never onto a command line.
DEPLOY_FILE ?= $(CELLARPORT)/secrets/deploy
deploy_var = $(shell test -f "$(DEPLOY_FILE)" && awk -F= '$$1=="$(1)"{print substr($$0,index($$0,"=")+1)}' "$(DEPLOY_FILE)")
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
