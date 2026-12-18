# React Component Library Scenario Makefile
#
# This Makefile ensures scenarios are always run through the Vrooli lifecycle system.
# NEVER run scenarios directly (./api/react-component-library-api). ALWAYS use these commands.
#
# Usage:
#   make       - Show help
#   make start - Start this scenario
#   make stop  - Stop this scenario
#   make test  - Run scenario tests
#   make logs  - Show scenario logs
#   make clean - Clean build artifacts
#
# This Makefile is a thin wrapper. All user-facing output (status, banners,
# colors) is owned by the `vrooli scenario` CLI itself.

.PHONY: help start stop restart start-api-only restart-api-only stop-api-only start-authoring-preview stop-authoring-preview test logs status clean fmt fmt-go fmt-ui lint lint-go lint-ui check setup endpoints test-fleet-contract ask-latency test-ask-latency

.DEFAULT_GOAL := help

SCENARIO_NAME := $(notdir $(CURDIR))
API_ONLY_INSTANCE := authoring-api
AUTHORING_PREVIEW_INSTANCE := authoring-preview

SCENARIO_CUSTOM_TARGETS += fmt-ui
# Shared toolchain floor (mk/toolchain.mk) and build targets (mk/scenario.mk); a custom body for one of them is declared in SCENARIO_CUSTOM_TARGETS.
-include ../../mk/scenario.mk

help: ## Show the supported scenario entrypoints
	@printf "Vrooli scenario entrypoints for %s\n\n" "$(SCENARIO_NAME)"
	@printf "  make setup                      Run scenario setup lifecycle\n"
	@printf "  make start                      Start the scenario\n"
	@printf "  make restart                    Restart the scenario\n"
	@printf "  make start-api-only             Start the lifecycle-managed API-only authoring instance\n"
	@printf "  make restart-api-only           Restart that API-only instance\n"
	@printf "  make stop-api-only              Stop that API-only instance\n"
	@printf "  make start-authoring-preview    Start source-current UI/API preview (not production certification)\n"
	@printf "  make stop-authoring-preview     Stop the source-current UI/API preview\n"
	@printf "  make stop                       Stop the scenario\n"
	@printf "  make restart                    Restart the scenario\n"
	@printf "  make status                     Show scenario runtime status\n"
	@printf "  make logs                       Show scenario logs\n"
	@printf "  make test                       Run scenario tests\n"
	@printf "  make dev                        Alias for make start\n"
	@printf "\n"
	@printf "For scenario-specific commands, prefer the scenario CLI or 'vrooli scenario ...'.\n"

start: ## Start the scenario
	@vrooli scenario start "$(SCENARIO_NAME)"

restart: ## Restart the scenario
	@vrooli scenario restart "$(SCENARIO_NAME)"

start-api-only: ## Start the lifecycle-managed API-only authoring instance
	@vrooli scenario start "$(SCENARIO_NAME)" --instance "$(API_ONLY_INSTANCE)"

restart-api-only: ## Restart the lifecycle-managed API-only authoring instance
	@vrooli scenario restart "$(SCENARIO_NAME)" --instance "$(API_ONLY_INSTANCE)"

stop-api-only: ## Stop the lifecycle-managed API-only authoring instance
	@vrooli scenario stop "$(SCENARIO_NAME)" --instance "$(API_ONLY_INSTANCE)"

start-authoring-preview: ## Start lifecycle-managed Vite UI and matching API without the production package build
	@vrooli scenario start "$(SCENARIO_NAME)" --instance "$(AUTHORING_PREVIEW_INSTANCE)"

stop-authoring-preview: ## Stop the lifecycle-managed source-current authoring preview
	@vrooli scenario stop "$(SCENARIO_NAME)" --instance "$(AUTHORING_PREVIEW_INSTANCE)"

stop: ## Stop the scenario
	@vrooli scenario stop "$(SCENARIO_NAME)"

status: ## Show scenario runtime status
	@vrooli scenario status "$(SCENARIO_NAME)"

logs: ## Show scenario logs
	@vrooli scenario logs $(SCENARIO_NAME) --tail 50

test: ## Run scenario tests
	@vrooli scenario test "$(SCENARIO_NAME)"

test-fleet-contract: ## Run the non-hermetic fleet contract check alone
	@cd api && GOWORK=off go test -count=1 -p 1 -tags integration ./handlers/componenttests/ -run TestConsumerContractPhaseRunsActualFleetChecker

ask-latency: ## Measure live explicit-Ask latency and citation integrity against the configured SLO
	@python3 tools/ask_latency_gate.py

test-ask-latency: ## Test the explicit-Ask latency gate without a live API
	@cd tools && python3 -m unittest -v test_ask_latency_gate

clean: ## Clean build artifacts
	@rm -rf ui/dist 2>/dev/null || true
	@rm -f api/$(SCENARIO_NAME)-api api/$(SCENARIO_NAME) 2>/dev/null || true

fmt: fmt-go fmt-ui ## Format all code

fmt-ui: ## Format UI and published library source
	@if [ -f ui/package.json ]; then \
		cd ui && pnpm run format && pnpm run lint:fix && pnpm run strings:check; \
	fi

lint: lint-go lint-ui ## Lint all code

check: lint test ## Run read-only quality gates (use `make fmt` to rewrite files)

setup: ## Run scenario setup lifecycle
	@vrooli scenario setup "$(SCENARIO_NAME)"

endpoints: ## Regenerate .vrooli/endpoints.json from API modules and cli/manifest.json
	@cd api && go run ./cmd/gen-endpoints --output ../.vrooli/endpoints.json
