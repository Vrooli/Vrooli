# Git Control Tower Scenario Makefile
#
# This Makefile ensures scenarios are always run through the Vrooli lifecycle system.
# NEVER run scenarios directly (./api/git-control-tower-api). ALWAYS use these commands.
#
# Usage:
#   make       - Show help
#   make start - Start this scenario
#   make stop  - Stop this scenario
#   make test  - Full Test Genie plan (blocked until delegated phases are admitted)
#   make test-unit - Run only the configured unit phase
#   make logs  - Show scenario logs
#   make clean - Clean build artifacts
#
# This Makefile is a thin wrapper. All user-facing output (status, banners,
# colors) is owned by the `vrooli scenario` CLI itself.

.PHONY: help start run stop restart test test-unit safety-admission temporal-models logs status clean build dev fmt fmt-go fmt-ui lint lint-go lint-ui check setup open

.DEFAULT_GOAL := help

SCENARIO_NAME := $(notdir $(CURDIR))

# Go's default VCS stamping inspects the surrounding Git worktree, including
# modified-state detection. GCT validation must not touch a real repository.
override GOFLAGS += -buildvcs=false
export GOFLAGS

# Shared toolchain floor (mk/toolchain.mk) and build targets (mk/scenario.mk); a custom body for one of them is declared in SCENARIO_CUSTOM_TARGETS.
-include ../../mk/scenario.mk

help: ## Show the supported scenario entrypoints
	@printf "Vrooli scenario entrypoints for %s\n\n" "$(SCENARIO_NAME)"
	@printf "  make setup                      Run scenario setup lifecycle\n"
	@printf "  make start                      Start the scenario\n"
	@printf "  make stop                       Stop the scenario\n"
	@printf "  make restart                    Restart the scenario\n"
	@printf "  make status                     Show scenario runtime status\n"
	@printf "  make logs                       Show scenario logs\n"
	@printf "  make test                       Full Test Genie plan (currently blocked)\n"
	@printf "  make test-unit                  Run only the configured unit phase\n"
	@printf "  make temporal-models            Check formal lifecycle models and production replays\n"
	@printf "  make open                       Open the scenario in a browser\n"
	@printf "  make run                        Alias for make start\n"
	@printf "  make dev                        Alias for make start\n"
	@printf "\n"
	@printf "For scenario-specific commands, prefer the scenario CLI or 'vrooli scenario ...'.\n"

start: ## Start the scenario
	@vrooli scenario start "$(SCENARIO_NAME)"

stop: ## Stop the scenario
	@vrooli scenario stop "$(SCENARIO_NAME)"

restart: ## Restart the scenario
	@vrooli scenario restart "$(SCENARIO_NAME)"

test: ## Full scenario suite is intentionally blocked until all delegated phases are admitted
	@printf "Full Test Genie suite is not yet admitted. Use make test-unit for the gated unit phase.\n"
	@exit 2

test-unit: ## Run only the unit phase; Test Genie enforces the configured admission gate before package tests
	@test-genie execute "$(SCENARIO_NAME)" --phases unit --wait

safety-admission: ## Reject undeclared process and Git routes from GCT test sources
	@cd api && GOCACHE=/tmp/gct-go-build-cache GOTMPDIR=/tmp go test . -run '^TestSafetyAdmissionGate$$' -count=1

temporal-models: safety-admission ## Verify Level 5 lifecycle contracts, Quint models, artifacts and production replays
	@set -eu; for contract in $$(rg --files api ui | rg '/flow/flow\.json$$' | sort); do flow=$$(sed -n 's/^[[:space:]]*"flowId":[[:space:]]*"\([^"]*\)".*/\1/p' "$$contract"); test -n "$$flow"; flow-verifier verify check --root . --flow "$$flow"; done
	@cd api && GOCACHE=/tmp/gct-go-build-cache GOTMPDIR=/tmp go test ./internal/reviewjobs/... ./internal/commitattempt/flow ./internal/proposals/... ./internal/source-mirror/flow ./internal/pushsafety/...
	@cd api && GOCACHE=/tmp/gct-go-build-cache GOTMPDIR=/tmp go test ./internal/baseline ./internal/baseline/collectiondiff/flow ./internal/baseline/lifecycleflow/flow ./internal/baseline/snapshotintent/flow ./internal/baseline/diffintent/flow ./internal/baseline/collectionmember/flow -run '^(TestCollectionDiffLifecyclePureOwnerReplay|TestCollectionDiffAggregatePureOwnerReplay|TestCollectionDiffChildLifecycleFormalReplay|TestBaselineIdentityLifecycleFormalReplay|TestBaselineIdentityLifecyclePureOwnerReplay|TestBaselineIdentityLifecycleRejectsInvalidRunAndOverflow|TestCreateCompensatesWhenReadyLifecyclePersistenceFails|TestSnapshotIntentLifecycleFormalReplay|TestDiffIntentLifecycleFormalReplay|TestCollectionMemberCaptureFormalReplay|TestSnapshotIntentLifecycleProductionReplay|TestDiffIntentLifecycleProductionReplay|TestCollectionMemberCaptureLifecycleProductionReplay|TestIntentAndCollectionMemberOwnersRejectReopen|TestSnapshotIntentStorageRejectsTerminalReopen|TestDiffIntentStorageRejectsConflictingTerminalReplay|TestCollectionMemberStorageRejectsTerminalRewrite)$$'
	@cd api && GOCACHE=/tmp/gct-go-build-cache GOTMPDIR=/tmp go test . -run '^(TestCommitAttempt|TestSourceMirrorStore|TestSourceMirrorOperationGraph|TestSourceMirrorOperationFormalReplay|TestSourceMirrorStoreReturnsUntouchedInterruptedApplyToPrepared)'
	@pnpm --dir ui exec vitest run src/features/commit-message/draft-session/flow/flow.test.ts

logs: ## Show scenario logs
	@vrooli scenario logs "$(SCENARIO_NAME)" --tail 50

status: ## Show scenario runtime status
	@vrooli scenario status "$(SCENARIO_NAME)"

clean: ## Clean build artifacts
	@rm -rf ui/dist 2>/dev/null || true
	@rm -f api/$(SCENARIO_NAME)-api api/$(SCENARIO_NAME) 2>/dev/null || true

fmt: fmt-go fmt-ui ## Format all code

lint: lint-go lint-ui ## Lint all code

check: fmt lint test ## Run full quality gates

setup: ## Run scenario setup lifecycle
	@vrooli scenario setup "$(SCENARIO_NAME)"

open: ## Open the scenario in a browser
	@vrooli scenario open "$(SCENARIO_NAME)"

# Development shortcuts
run: start
dev: start
