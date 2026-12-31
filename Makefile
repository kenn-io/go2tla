# Workflow actions run at the commits in .github/workflows/actions.lock,
# including actions that other actions call. The version of the lock tool
# comes from constraints.ghActionsLock in renovate.json, where the sibling
# repositories keep it.
GH_ACTIONS_LOCK_VERSION ?= $(shell sed -nE "s/^[[:space:]]*\"?ghActionsLock\"?:[[:space:]]*[\"']([^\"']*)[\"'].*/\1/p" renovate.json)

.PHONY: gh-actions-lock-install actions-lock actions-lock-check clockmix intmix pathmix

gh-actions-lock-install:
	@test -n "$(GH_ACTIONS_LOCK_VERSION)" || { echo "constraints.ghActionsLock is missing from renovate.json" >&2; exit 1; }
	@if [ "$$(gh actions-lock --version 2>/dev/null)" != "actions-lock version $(GH_ACTIONS_LOCK_VERSION)" ]; then \
		gh extension remove actions-lock >/dev/null 2>&1 || true; \
		gh extension install github/gh-actions-lock --pin $(GH_ACTIONS_LOCK_VERSION); \
	fi

# Lock every workflow action after adding or bumping a `uses:` line
actions-lock: gh-actions-lock-install
	gh actions-lock --no-interactive

# Network check that the lockfile is complete and every locked commit is still valid
actions-lock-check: gh-actions-lock-install
	gh actions-lock --verify

# Write the programs of the clockmix test again, after a change to its generator:
# once to see what they give in Go, and once with that in their rules
CLOCKMIX := ./internal/scenarios/clockmix
clockmix:
	go run $(CLOCKMIX)/gen -kept -probe -o $(CLOCKMIX)/programs_test.go
	go test -count=1 $(CLOCKMIX) -run TestNoCheck -args -probe -results=$(CURDIR)/clockmix.json
	go run $(CLOCKMIX)/gen -kept -observed clockmix.json -o $(CLOCKMIX)/programs_test.go
	rm -f clockmix.json

# Write the programs of the intmix test again, after a change to its generator
intmix:
	go run ./internal/scenarios/intmix/gen -kept -o internal/scenarios/intmix/programs_test.go

# Write the programs of the pathmix test again, after a change to its generator
pathmix:
	go run ./internal/scenarios/pathmix/gen -n 60 -o internal/scenarios/pathmix
