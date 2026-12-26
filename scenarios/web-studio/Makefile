# Web Studio Scenario Makefile
#
# Thin wrapper over the Vrooli lifecycle. Use `vrooli scenario ...` or these targets.

.PHONY: help start run stop restart test logs status clean build dev fmt fmt-go fmt-ui lint lint-go lint-ui check setup open seed

.DEFAULT_GOAL := help

SCENARIO_NAME := $(notdir $(CURDIR))

SCENARIO_CUSTOM_TARGETS := build
include ../../mk/scenario.mk

help: ## Show this help message
	@printf "Web Studio scenario entrypoints\n\n"
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-12s %s\n", $$1, $$2}'
	@printf "\nCLI: web-studio help\n"

start: ## Start this scenario
	@vrooli scenario start $(SCENARIO_NAME)

stop: ## Stop this scenario
	@vrooli scenario stop $(SCENARIO_NAME)

restart: ## Restart this scenario
	@vrooli scenario restart $(SCENARIO_NAME)

test: ## Run scenario tests
	@vrooli scenario test $(SCENARIO_NAME)

logs: ## Show scenario logs
	@vrooli scenario logs $(SCENARIO_NAME) --tail 50

status: ## Show scenario status
	@vrooli scenario status $(SCENARIO_NAME)

clean: ## Clean build artifacts
	@rm -rf ui/dist 2>/dev/null || true
	@rm -f api/$(SCENARIO_NAME)-api api/$(SCENARIO_NAME) 2>/dev/null || true

build: ## Build API and UI artifacts
	@cd api && GOWORK=off go build -o web-studio-api .
	@cd ui && pnpm run build

fmt: fmt-go fmt-ui ## Format all code
	@:

lint: lint-go lint-ui ## Lint all code

check: fmt lint test ## Run full quality gates

setup: ## Run scenario setup lifecycle (seeds real work folders)
	@vrooli scenario setup "$(SCENARIO_NAME)"

open: ## Open the scenario in a browser
	@vrooli scenario open "$(SCENARIO_NAME)"

seed: ## Seed available real design assets (idempotent)
	@web-studio seed

run: start
dev: start

.PHONY: verify-folio
verify-folio: ## Verify the evidence specification, catalog, assessments and Lab lifecycle
	@lean +leanprover/lean4:v4.37.0 proofs/Evidence.lean
	@cd ui && pnpm run build && pnpm test
	@cd api && GOWORK=off go test ./internal/studio -run 'Lab|Evidence|WorkSupport|Quality' -count=1
	@cd cli && GOWORK=off go test ./... -count=1
