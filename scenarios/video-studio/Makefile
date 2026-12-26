# Video Studio Scenario Makefile
#
# Thin wrapper over the Vrooli lifecycle. Never launch scenario binaries
# directly; always use `vrooli scenario ...` or these targets.

.PHONY: help start run stop restart test logs status clean build dev fmt fmt-go fmt-ui lint lint-go lint-ui check setup open

.DEFAULT_GOAL := help

SCENARIO_NAME := $(notdir $(CURDIR))

-include ../../mk/scenario.mk

help: ## Show the supported scenario entrypoints
	@printf "Vrooli scenario entrypoints for %s\n\n" "$(SCENARIO_NAME)"
	@printf "  make setup   Run scenario setup lifecycle\n"
	@printf "  make start   Start the scenario\n"
	@printf "  make stop    Stop the scenario\n"
	@printf "  make restart Restart the scenario\n"
	@printf "  make status  Show scenario runtime status\n"
	@printf "  make logs    Show scenario logs\n"
	@printf "  make test    Run scenario tests\n"
	@printf "  make open    Open the scenario in a browser\n\n"
	@printf "For library operations use the scenario CLI: video-studio help\n"

start: ## Start the scenario
	@vrooli scenario start "$(SCENARIO_NAME)"

stop: ## Stop the scenario
	@vrooli scenario stop "$(SCENARIO_NAME)"

restart: ## Restart the scenario
	@vrooli scenario restart "$(SCENARIO_NAME)"

status: ## Show scenario runtime status
	@vrooli scenario status "$(SCENARIO_NAME)"

logs: ## Show scenario logs
	@vrooli scenario logs $(SCENARIO_NAME) --tail 50

test: ## Run scenario tests
	@vrooli scenario test "$(SCENARIO_NAME)"

clean: ## Clean build artifacts
	@rm -rf ui/dist 2>/dev/null || true
	@rm -f api/$(SCENARIO_NAME)-api api/$(SCENARIO_NAME) 2>/dev/null || true

fmt: fmt-go fmt-ui ## Format all code
fmt-go:
	@cd api && gofmt -w . && cd ../cli && gofmt -w .
fmt-ui:
	@cd ui && pnpm run build >/dev/null

lint: lint-go lint-ui ## Lint all code
lint-go:
	@cd api && go vet ./...
	@cd cli && go vet ./...
lint-ui:
	@cd ui && pnpm run build >/dev/null

check: fmt lint test ## Run full quality gates

setup: ## Run scenario setup lifecycle
	@vrooli scenario setup "$(SCENARIO_NAME)"

open: ## Open the scenario in a browser
	@vrooli scenario open "$(SCENARIO_NAME)"

run: start
dev: start
