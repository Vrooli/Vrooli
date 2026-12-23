# Device Control Scenario Makefile
#
# This Makefile ensures scenarios are always run through the Vrooli lifecycle system.
# NEVER run scenarios directly (./api/device-control-api). ALWAYS use these commands.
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

.PHONY: help start run stop restart test logs status clean build dev fmt fmt-go fmt-ui lint lint-go lint-ui check setup open temporal-models endpoints companion-build companion-portability verification-package verification-clients verification-qualify verification-worker-package verification-worker-qualify retain-runtime

.DEFAULT_GOAL := help

SCENARIO_NAME := $(notdir $(CURDIR))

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
	@printf "  make test                       Run scenario tests\n"
	@printf "  make temporal-models            Check formal temporal-model artifacts\n"
	@printf "  make open                       Open the scenario in a browser\n"
	@printf "  make endpoints                  Regenerate .vrooli/endpoints.json from API modules\n"
	@printf "  make verification-browser       Provision pinned Linux browser and recording assets (BROWSER_ARCHIVES=... for offline)\n"
	@printf "  make verification-package       Build the standalone website verification client\n"
	@printf "  make verification-clients       Package standalone client targets (OUT=...)\n"
	@printf "  make verification-qualify       Rehearse packaged delivery and compare releases (OUT=...)\n"
	@printf "  make verification-worker-package Stage the private checkout worker (OUT=...)\n"
	@printf "  make verification-worker-qualify Exercise a temporary isolated checkout worker\n"
	@printf "  make verification-review        Review exact trusted artifacts against official feeds\n"
	@printf "  make retain-runtime             Stage and verify serving runtime bytes (VARIANT=...)\n"
	@printf "  make host-tools-assets         Stage declared host tools (PLATFORM=..., DEVICE_CONTROL_HOST_TOOLS_SRC=...)\n"
	@printf "  make companion-build            Build the native Device Control companion artifact\n"
	@printf "  make companion-portability      Cross-compile Linux, Windows and macOS entry points\n"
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

lint: lint-go lint-ui ## Lint all code

check: fmt lint test ## Run full quality gates

setup: ## Run scenario setup lifecycle
	@vrooli scenario setup "$(SCENARIO_NAME)"

temporal-models: ## Verify formal flow artifacts via the flow-verifier scenario CLI
	@flow-verifier verify check --root "$(CURDIR)"

open: ## Open the scenario in a browser
	@vrooli scenario open "$(SCENARIO_NAME)"

endpoints: ## Regenerate .vrooli/endpoints.json from API modules (validated against cli/manifest.json)
	@cd api && go run ./cmd/gen-endpoints --output ../.vrooli/endpoints.json

companion-portability: ## Compile companion entry points without installing or running them
	@set -eu; cd api; stage=$$(mktemp -d); trap 'rm -rf "$$stage"' EXIT; \
	for target in linux windows darwin; do \
		echo "Checking $$target/$${GOARCH:-amd64} (compile only, CGO disabled)"; \
		GOOS=$$target GOARCH=$${GOARCH:-amd64} CGO_ENABLED=0 go build -o "$$stage/companion" ./cmd/desktop-companion; \
	done

companion-build: ## Build the native Device Control companion artifact for Bridge delivery
	@set -eu; target_goos=$${GOOS:-$$(go env GOHOSTOS)}; out=device-control-companion; \
	case "$$target_goos" in \
	  darwin) target_cgo=$${CGO_ENABLED:-1}; [ "$$target_cgo" = 1 ] || { echo "Darwin capture requires CGO_ENABLED=1 and the Apple SDK" >&2; exit 2; } ;; \
	  windows) target_cgo=0; out="$$out.exe" ;; \
	  linux) target_cgo=$${CGO_ENABLED:-0} ;; \
	  *) echo "Unsupported desktop platform" >&2; exit 2 ;; \
	esac; \
	cd api && GOOS=$$target_goos GOARCH=$${GOARCH:-$$(go env GOHOSTARCH)} CGO_ENABLED=$$target_cgo go build -trimpath -ldflags='-s -w$(if $(COMPANION_VERSION), -X main.companionVersion=$(COMPANION_VERSION))' -o "$$out" ./cmd/desktop-companion

run: start

dev: start

.PHONY: verification-browser verification-review
verification-review verification-browser verification-package verification-clients verification-qualify verification-worker-package verification-worker-qualify: override export GOTOOLCHAIN := $(strip $(file <verification/assets/go.version))
verification-browser: ## Provision the pinned browser, Node and separate Playwright video encoder
	@if [ ! -e tools/verification-browser/node_modules/playwright-core/package.json ] && [ -z "$(BROWSER_ARCHIVES)" ]; then \
	  scenario-dependency-analyzer deps install "npm/playwright-core@$$(jq -er '.dependencies["playwright-core"]' tools/verification-browser/package.json)" \
	    --scenario device-control --surface tools/verification-browser --exact --apply; \
	fi
	@cd ../.. && go run ./scenarios/device-control/verification/assets/stage --provision --recording --archives "$(if $(BROWSER_ARCHIVES),$(abspath $(BROWSER_ARCHIVES)))"

verification-review: ## Check current official browser, Node and Go releases and run vulnerability scans
	@bash verification/review.sh "$(OUT)" "$(CLIENT_DIR)" "$(WORKER_DIR)"

verification-package: ## Build the static service client for scenario-to-plugin
	@cd ../.. && CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o scenarios/device-control/verification/bin/device-control-verification ./scenarios/device-control/verification/mcp

verification-clients: ## Stage per-platform plugins in a fresh private output directory
	@bash verification/clients.sh "$(OUT)" "$(CLIENT_TARGET)" "$(REHEARSAL)"

verification-qualify: verification-package ## Qualify a packaged client and worker outside the checkout
	@bash verification/qualify.sh "$(OUT)" "$(VARIANT)" "$(RELEASE_ID)"

verification-worker-package: ## Stage the dedicated Linux verification worker
	@bash verification/worker-package.sh "$(OUT)"

verification-worker-qualify: ## Exercise a dedicated worker with disposable credentials and no public traffic
	@bash verification/worker-qualify.sh "$(CLIENT_DIR)" "$(OUT)"

retain-runtime: ## Capture and verify one explicit serving variant without selecting a release
	@node bundle/retain-runtime.mjs "$(VARIANT)" "$(RUNTIME_SOURCE)"

.PHONY: desktop-assets desktop-verify host-tools-assets host-tools-verify host-tools-freeze host-tools-release
desktop-assets: ## Build the private desktop driver using provisioned browser files
	@node bundle/stage-desktop-driver.mjs
host-tools-assets: ## Stage the declared host tools for PLATFORM (default host) from DEVICE_CONTROL_HOST_TOOLS_SRC
	@node bundle/stage-host-tools.mjs stage $(if $(PLATFORM),--platform=$(PLATFORM),)
host-tools-release: ## Stage host tools for a release, refusing any byte the reviewed pin has not seen
	@node bundle/stage-host-tools.mjs stage --require-pin $(if $(PLATFORM),--platform=$(PLATFORM),)
host-tools-freeze: ## Pin a reviewed staging (DEVICE_CONTROL_HOST_TOOLS_SRC, PLATFORM) into bundle/host-tools.lock.json
	@node bundle/stage-host-tools.mjs freeze $(if $(PLATFORM),--platform=$(PLATFORM),)
host-tools-verify: ## Recheck a staged host-tools tree (OUT=..., PLATFORM=...) against its release manifest
	@node bundle/stage-host-tools.mjs verify $(if $(PLATFORM),--platform=$(PLATFORM),) $(OUT)
desktop-verify: ## Recheck both packaged trees without consulting the local browser cache
	@cd ../.. && go run ./scenarios/device-control/verification/assets/stage --desktop --verify-only --out scenarios/device-control/resources/managed-browser
