.PHONY: help setup dev develop build install rebaseline rebaseline-check verify-supervisory verify-supervisory-build status stop fmt lint fmt-ts format-ts lint-ts type test proto-preflight debt cross-compile check-platforms vrooli-dist vrooli-dist-all capability-conformance acquisition-schema-check fleet-contract-check lint-portability lint-library-contracts lint-artifact-paths check hygiene fmt-packages lint-packages type-packages test-packages check-packages clean

.DEFAULT_GOAL := help

# The toolchain floor (GOFLAGS -p width, GOMAXPROCS, pnpm concurrency) and the
# root wildcard guard; every scenario Makefile includes the same file.
include mk/toolchain.mk

BUILD_DIR := .vrooli/build
INSTALL_DIR := $(HOME)/.vrooli/bin
SOURCE_ROOT_POINTER := $(HOME)/.vrooli/source-root
VROOLI := go run ./cmd/vrooli
# A shell opened by an installed CLI can still point at another checkout.
# Build, fingerprint and hand off the same source tree.
BUNDLE_TARGETS := build install install-resume install-abort install-dry-run rebaseline rebaseline-dry-run rebaseline-check rebaseline-prepare
$(BUNDLE_TARGETS): override export VROOLI_SOURCE_ROOT := $(CURDIR)
$(BUNDLE_TARGETS): override export VROOLI_ROOT := $(CURDIR)
$(BUNDLE_TARGETS): override export VROOLI_LOCAL_REFRESH := 0

# Run the checkout's builder in the caller's shell environment. With managed
# Go, "go run" puts the real driver ahead of the launcher on PATH, changing
# the compiler identity and forcing a rebuild on the first ordinary command.
# Pass a supplied rehearsal fingerprint as one argument, even when empty.
# An unset VROOLI_EXPECTED_SOURCE leaves the ordinary checkout check in place.
# Retry only source drift, never an explicit source selection.
BUILD_STAGE = \
	for attempt in 1 2; do \
		$(VERIFY_SUPERVISORY_BUILD); \
		stage="$$work/build-$$attempt"; mkdir "$$stage"; \
		go build -o "$$stage/.vrooli-builder" ./cmd/vrooli; \
		VROOLI_BUILD_DIR="$$stage" "$$stage/.vrooli-builder" build; \
		rm -f -- "$$stage/.vrooli-builder"; \
		if "$$stage/vrooli" version --check-source $${VROOLI_EXPECTED_SOURCE+"$$VROOLI_EXPECTED_SOURCE"}; then break; else code=$$?; fi; \
		if [ "$$code" != 3 ] || [ "$$attempt" = 2 ] || [ "$${VROOLI_EXPECTED_SOURCE+x}" = x ]; then exit "$$code"; fi; \
		echo "Checkout and build differ. Rebuilding once from a fresh snapshot..." >&2; \
	done

# Select by manifest digest. The selected executables cannot verify themselves.
# Check the retained directory and private copy before using either tool.
REVIEWED_DIR := $(abspath $(BUILD_DIR))/reviewed
REBASELINE_TOOLS = \
	$(BUNDLE_WORK); \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}" = x ]; then \
		pin="$$VROOLI_REVIEWED_BUNDLE"; \
		if [ "$${VROOLI_EXPECTED_SOURCE+x}" = x ]; then \
			echo "Choose either VROOLI_EXPECTED_SOURCE or VROOLI_REVIEWED_BUNDLE." >&2; exit 2; \
		fi; \
		case "$$pin" in *[!0123456789abcdef]*) pin= ;; esac; \
		if [ "$${\#pin}" -ne 64 ]; then echo "VROOLI_REVIEWED_BUNDLE must be a lowercase SHA-256 digest." >&2; exit 2; fi; \
		stage="$(REVIEWED_DIR)/$$pin"; \
	fi; \
	installer="$$work/verifier"; \
	go build -o "$$installer" ./cmd/vrooli-atomic-install

# Copy directly into the final private directory. Only the checkout's
# verifier handles retained files until the destination passes its pin.
PREPARE_PRIVATE_BUNDLE = \
	"$$installer" --prepare-bundle "$$stage" "$$bundle" >&2; \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}" = x ]; then "$$installer" --verify-bundle "$$bundle" "$$pin"; fi

BUNDLE_WORK = \
	mkdir -p "$(BUILD_DIR)"; \
	work=$$(mktemp -d "$(abspath $(BUILD_DIR))/.$(if $(filter install%,$@),install,rebaseline).XXXXXX"); \
	trap 'rm -rf -- "$$work"' EXIT; \
	trap 'exit 1' HUP INT TERM

SETUP_ARGS ?=
DEVELOP_ARGS ?=
help: ## Show the supported repo-level entrypoints
	@awk 'BEGIN {FS = ":.*## "; print "Vrooli project entrypoints\n"} /^[a-zA-Z0-9_.-]+:.*## / {printf "  make %-28s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## Bootstrap and run project setup
	@if command -v vrooli >/dev/null 2>&1; then \
		VROOLI_SOURCE_ROOT="$(CURDIR)" vrooli setup $(SETUP_ARGS); \
	else \
		$(VROOLI) setup $(SETUP_ARGS); \
	fi

dev: develop ## Alias for make develop

develop: ## Start the development stack
	@$(VROOLI) develop $(DEVELOP_ARGS)

build: require-no-root-wildcard ## Build project-level binaries via the CLI
	@$(VROOLI) build

# A checkout refresh can replace the shared root between build and capture.
# Install only the seven images produced by this invocation, including the
# installer itself. Keep the ordinary build target available for development.
.PHONY: install-dry-run rebaseline-dry-run
install-dry-run: ## Build, vet and qualify against this installation without publishing
rebaseline-dry-run: ## Build and rehearse the operator transition without activation or resume

install: ## Qualify and install a private project bundle into ~/.vrooli/bin
install-dry-run install: require-no-root-wildcard
	@set -eu; \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}" = x ]; then echo "Use make rebaseline for a reviewed build." >&2; exit 2; fi; \
	$(BUNDLE_WORK); \
	$(BUILD_STAGE); \
	"$$stage/vrooli-atomic-install" $(if $(filter install-dry-run,$@),--check-project-bundle,--install-project-bundle) "$$stage" "$(INSTALL_DIR)" "$(SOURCE_ROOT_POINTER)" "$$VROOLI_SOURCE_ROOT"

# The recovery directory is data. Compile the coordinator independently
# even if the previous install was interrupted before it published a CLI.
.PHONY: install-resume install-abort
install-resume: ## Resume a verified interrupted installation
install-abort: ## Discard an interrupted installation only if prior images still match
install-resume install-abort: require-no-root-wildcard
	@set -eu; \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}$${VROOLI_EXPECTED_SOURCE+x}" ]; then echo "Unset build selections before recovering the recorded installation." >&2; exit 2; fi; \
	go run ./cmd/vrooli-atomic-install --$(@:install-%=%)-bundle "$(INSTALL_DIR)"

# Retain the cohort for an independent rehearsal. The digest identifies the
# bytes only. The operator decides which build has passed review.
.PHONY: rebaseline-prepare
rebaseline-prepare: require-no-root-wildcard ## Build and retain a Linux upgrade candidate without installing
	@set -eu; \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}" = x ]; then echo "Unset VROOLI_REVIEWED_BUNDLE to prepare a new build." >&2; exit 2; fi; \
	$(BUNDLE_WORK); \
	$(BUILD_STAGE); \
	"$$stage/vrooli-atomic-install" --retain-reviewed-bundle "$$stage" "$(REVIEWED_DIR)"

rebaseline-check: require-no-root-wildcard ## Preview app modes and task conflicts without installing (JSON=1 for structured output)
	@set -eu; \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}" = x ]; then \
		$(REBASELINE_TOOLS); \
		"$$installer" --verify-bundle "$$stage" "$$pin"; \
		bundle="$$work/reviewed"; \
		$(PREPARE_PRIVATE_BUNDLE); \
		"$$bundle/vrooli" runtime update preflight $(if $(filter 1,$(JSON)),--json); \
	else \
		$(VROOLI) runtime update preflight $(if $(filter 1,$(JSON)),--json); \
	fi

rebaseline: ## Review and rebaseline root state/runtime-home contract changes on Linux
rebaseline-dry-run rebaseline: require-no-root-wildcard
	@set -eu; \
	case "$$(uname -s)" in Linux) ;; *) echo "make rebaseline requires a Linux host" >&2; exit 2;; esac; \
	echo "Checking for an interrupted root transition..."; \
	$(REBASELINE_TOOLS); \
	resume_status=$$("$$installer" --rebaseline-status); \
	case "$$resume_status" in \
		pending) \
			if [ "$@" = rebaseline-dry-run ]; then echo "Interrupted transition pending. Operator recovery is required before a fresh rehearsal." >&2; exit 1; fi; \
			echo "Resuming the interrupted root transition..."; go run ./cmd/vrooli runtime update resume; exit 0 ;; \
		none) ;; \
		*) echo "unexpected rebaseline status: $$resume_status" >&2; exit 1;; \
	esac; \
	if [ "$${VROOLI_REVIEWED_BUNDLE+x}" = x ]; then \
		echo "Checking the reviewed project bundle..."; \
		"$$installer" --verify-bundle "$$stage" "$$pin"; \
	else \
		echo "Building the project bundle needed for rebaseline..."; \
		$(BUILD_STAGE); \
		installer="$$stage/vrooli-atomic-install"; \
	fi; \
	echo "Preparing the immutable rebaseline bundle..."; \
	snapshot_root=$$("$$installer" --snapshot-root); \
	bundle=$$(mktemp -d "$$snapshot_root/rebaseline-bundle.XXXXXX"); \
	trap 'rm -rf -- "$$bundle" "$$work"' EXIT; \
	rmdir "$$bundle"; \
	$(PREPARE_PRIVATE_BUNDLE); \
	"$$bundle/vrooli" runtime update rebaseline "$$bundle/vrooli" $(if $(filter rebaseline-dry-run,$@),--dry-run)

# Read the list only when running a gate. Make's $(shell ...) discards
# read errors and would silently qualify just the root packages.
READ_SUPERVISORY_MODULES = \
	modules=$$(awk ' \
		{ sub(/\r$$/, "") } \
		!NF || $$1 ~ /^\#/ { next } \
		NF != 1 || $$1 !~ /^[a-zA-Z0-9_][a-zA-Z0-9_.-]*(\/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*$$/ || seen[$$1]++ { \
			bad = 1; print FILENAME ":" FNR ": invalid or duplicate module: " $$0; exit 1 \
		} \
		{ list = list $$1 " " } END { if (!bad && list) print list }' tools/supervisory-modules.txt) || { printf '%s\n' "$$modules" >&2; exit 1; }; \
	[ -n "$$modules" ] || { echo "Empty supervisory module list" >&2; exit 1; }; \
	for m in $$modules; do \
		[ -f "$$m/go.mod" ] || { echo "Missing supervisory module $$m/go.mod" >&2; exit 1; }; \
	done

SUPERVISORY_ROOT_PKGS := ./cmd/vrooli ./cmd/vrooli-atomic-install ./cmd/vrooli-watchdog ./internal/runtimesupervisor/... ./internal/safeguards/... ./internal/cli/rootcli/...
SUPERVISORY_TARGETS := darwin/amd64 darwin/arm64 windows/amd64 linux/arm64

# Keep failures from independent modules together. A fresh snapshot after
# source drift must pass the same gate. Retained recovery never calls this.
VERIFY_SUPERVISORY_BUILD = ( \
	$(READ_SUPERVISORY_MODULES); \
	export GOWORK=off; failed=; \
	for m in . $$modules; do \
		if [ "$$m" = . ]; then set -- $(SUPERVISORY_ROOT_PKGS); else set -- ./...; fi; \
		echo "verify-supervisory: $$m"; \
		if ! (cd "./$$m" && go build -o $(PLATFORM_TEST_OUTPUT) "$$@" && go vet "$$@"); then \
			failed="$$failed $$m"; \
		fi; \
	done; \
	if [ -n "$$failed" ]; then echo "Build or vet failed in:$$failed" >&2; exit 1; fi \
)

verify-supervisory-build: ## Build and vet every module on the boot-recovery path
	@set -eu; $(VERIFY_SUPERVISORY_BUILD)

# The gate includes whole journey packages that each run multiple nested
# integration checks. Go's ten-minute default can interrupt a healthy suite
# before the cleanup hooks run. Keep the outer budget finite.
SUPERVISORY_TEST_PKGS := ./cmd/vrooli ./cmd/vrooli-atomic-install ./internal/cliinstall ./internal/cli/runtimehandlers ./internal/rebaselineprogress ./internal/cli/rootcli/...

verify-supervisory: verify-supervisory-build ## Full boot-recovery gate: tests, cross-compilation, bootstrap script tests, invoker registry
	@set -eu; \
	$(READ_SUPERVISORY_MODULES); \
	export GOWORK=off; failed=; \
	for m in . $$modules; do \
		echo "verify-supervisory: test $$m"; \
		if [ "$$m" = . ]; then set -- $(SUPERVISORY_TEST_PKGS); else set -- ./...; fi; \
		(cd "./$$m" && go test -timeout=45m "$$@") || failed="$$failed $$m:test"; \
		if [ "$$m" = . ]; then set -- $(SUPERVISORY_ROOT_PKGS); fi; \
		for t in $(SUPERVISORY_TARGETS); do \
			(cd "./$$m" && GOOS=$${t%/*} GOARCH=$${t#*/} go build -o $(PLATFORM_TEST_OUTPUT) "$$@") || failed="$$failed $$m:$$t"; \
		done; \
	done; \
	for script in install/bridge_node_test.sh scenarios/vrooli-bridge/bootstrap/bootstrap_test.sh; do \
		bash "$$script" >/dev/null || failed="$$failed $$script"; \
	done; \
	if [ -n "$$failed" ]; then echo "Supervisory checks failed:$$failed" >&2; exit 1; fi

status: ## Show project status
	@$(VROOLI) status

stop: ## Stop project services
	@$(VROOLI) stop

fmt: ## Format project-level Go code
	@if command -v gofumpt >/dev/null; then \
		gofumpt -w ./cmd ./internal; \
	elif command -v gofmt >/dev/null; then \
		gofmt -w ./cmd ./internal; \
	else \
		echo "Neither gofumpt nor gofmt is available"; \
		exit 1; \
	fi

lint: ## Lint project-level Go code
	@if command -v golangci-lint >/dev/null; then \
		golangci-lint run ./cmd/... ./internal/...; \
	else \
		echo "golangci-lint not installed; falling back to go vet"; \
		go vet ./cmd/... ./internal/...; \
	fi

type: require-no-root-wildcard ## Compile-check project-level Go packages without running tests
	@go test -run '^$$' ./cmd/... ./internal/...
	@go test -run '^$$' -tags testing ./cmd/vrooli-api

ONBOARDING_TS_FILES := src/App.tsx src/App.test.tsx src/types.ts src/lib/api.ts src/lib/api.surface.test.ts src/hooks/useWizardState.ts src/hooks/useWizardState.test.tsx src/components/wizard/WizardShell.tsx src/components/wizard/WizardShell.test.tsx src/components/wizard/stepRegistry.tsx src/components/wizard/stepRegistry.test.ts

fmt-ts: ## Format the TypeScript files touched by the onboarding contract work
	@pnpm --dir scenarios/vrooli-onboarding/ui exec prettier --write $(ONBOARDING_TS_FILES)

format-ts: fmt-ts ## Alias for format-ts

lint-ts: ## Check formatting for the onboarding UI files touched by this work
	@pnpm --dir scenarios/vrooli-onboarding/ui exec prettier --check $(ONBOARDING_TS_FILES)

PLATFORM_TARGETS := windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64
PLATFORM_TEST_OUTPUT := $(if $(filter Windows_NT,$(OS)),NUL,/dev/null)

.PHONY: verify-lifecycle-platforms verify-cli-platforms
verify-lifecycle-platforms: PLATFORM_TESTS := ./internal/lifecycle/... ./internal/process github.com/vrooli/platform-go
verify-cli-platforms: PLATFORM_TESTS := ./cmd/vrooli-atomic-install ./internal/cliinstall ./internal/clifreshness ./internal/buildinfo github.com/vrooli/cli-core/cliutil/... github.com/vrooli/cli-core/cmd/cli-installer

verify-lifecycle-platforms: ## Link lifecycle and process tests across supported hosts
verify-cli-platforms: ## Link CLI installation and refresh tests across supported hosts
verify-lifecycle-platforms verify-cli-platforms:
	@set -eu; \
	for target in $(PLATFORM_TARGETS); do \
		echo "$@ - link tests for $$target"; \
		GOOS=$${target%/*} GOARCH=$${target#*/} CGO_ENABLED=0 GOWORK=off \
			$(GO) test -c -vet=off -o $(PLATFORM_TEST_OUTPUT) $(PLATFORM_TESTS); \
	done

cross-compile: ## Vet lifecycle, package governance and shared CLI and API packages across supported hosts
	@set -eu; \
	for target in $(PLATFORM_TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		echo "go vet $${os}/$${arch}"; \
		GOOS=$${os} GOARCH=$${arch} GOWORK=off go vet ./internal/lifecycle/... ./internal/packagegov/...; \
		(cd packages/cli-core && GOOS=$${os} GOARCH=$${arch} GOWORK=off go vet ./...); \
		(cd packages/api-core && GOOS=$${os} GOARCH=$${arch} GOWORK=off go vet ./staleness/... ./preflight/...); \
		done

check-platforms: capability-conformance verify-lifecycle-platforms verify-cli-platforms ## Run capability conformance and link lifecycle and CLI tests across supported hosts

generate-tuning-docs: ## Regenerate the operator-visible tuning lever reference.
	@go run ./cmd/vrooli-tuning-docs --root .

verify-tuning-docs: ## Fail when the generated tuning lever reference has drifted.
	@go run ./cmd/vrooli-tuning-docs --root . --check

vrooli-dist: ## Build a prebuilt vrooli CLI + .fp sidecar (GOOS=<os> GOARCH=<arch> [OUT=<path>] [VERSION=<tag>])
	@test -n "$(GOOS)" || { echo "GOOS is required" >&2; exit 2; }
	@test -n "$(GOARCH)" || { echo "GOARCH is required" >&2; exit 2; }
	@go run ./cmd/vrooli-dist --goos "$(GOOS)" --goarch "$(GOARCH)" --output "$(if $(OUT),$(OUT),dist/vrooli_$(GOOS)_$(GOARCH)$(if $(filter windows,$(GOOS)),.exe,))" --version "$(VERSION)"

vrooli-dist-all: ## Build the complete supported prebuilt CLI matrix into dist/
	@go run ./cmd/vrooli-dist --all --out-dir dist --version "$(VERSION)"

proto-preflight: ## Verify repository-owned generated outputs before direct Go tests
	@$(MAKE) --no-print-directory -C packages/proto verify-committed-gen

test: proto-preflight ## Run project-level Go tests
	@go test ./internal/...
	@go test ./cmd/vrooli-buildmeta
	@go test ./cmd/vrooli
	@go test -tags testing ./cmd/vrooli-api
	@cd cmd/vrooli-policy-runner && go test ./...

capability-conformance: ## Cross-compile every declared platform claim
	@$(VROOLI) capability conformance

acquisition-schema-check: ## Verify the generated acquisition contract is current
	@cd packages/binaryfetch && go test ./... -run '^TestAcquisitionSchemaDrift$$' -count=1

fleet-contract-check: ## Verify resource claims against the declared acquisition contract
	@go test ./internal/resources -run '^TestFleetContractRepository$$' -count=1

lint-portability: ## Run platform portability AST rules and enforce dated findings
	@set -eu; \
	command -v ast-grep >/dev/null 2>&1 || { echo 'ast-grep is required; install the governed tool described by internal/tools/ast-grep/tool.json' >&2; exit 1; }; \
	work_dir=$$(mktemp -d); \
	ast-grep scan --config sgconfig.yml --rule .ast-grep/rules/no-unguarded-shell-out.yml --globs '!**/*_test.go' --json > "$$work_dir/shell.json"; \
	ast-grep scan --config sgconfig.yml --rule .ast-grep/rules/no-unguarded-kernel-fs.yml --globs '!**/*_test.go' --globs '!**/*_linux.go' --globs '!**/*_darwin.go' --globs '!**/*_windows.go' --globs '!**/*_unix.go' --globs '!**/*_other.go' --json > "$$work_dir/kernel.json"; \
	ast-grep scan --config sgconfig.yml --rule .ast-grep/rules/no-private-retention-walk.yml --globs '!**/*_test.go'; \
	ast-grep scan --config sgconfig.yml --rule .ast-grep/rules/no-raw-toolchain-spawn.yml --globs '!**/*_test.go' --json > "$$work_dir/toolchain.json"; \
	if [ "$$(jq 'length' "$$work_dir/toolchain.json")" != 0 ]; then jq -r '.[] | "raw toolchain spawn outside the floor: \(.file):\(.range.start.line)"' "$$work_dir/toolchain.json" >&2; exit 1; fi; \
	jq -e 'all(.entries[]; .rule != "no-raw-toolchain-spawn")' .vrooli/portability-lint-allowlist.json >/dev/null || { echo 'no-raw-toolchain-spawn admits no allowlist entries; migrate the site onto envkit.Toolchain or shell.Command' >&2; exit 1; }; \
	jq -e 'all(.entries[]; (.reason | length > 0) and (.review_by | test("^[0-9]{4}-[0-9]{2}-[0-9]{2}$$")))' .vrooli/portability-lint-allowlist.json >/dev/null; \
	for rule_file in shell kernel; do \
		rule=$$(if [ "$$rule_file" = shell ]; then echo no-unguarded-shell-out; else echo no-unguarded-kernel-fs; fi); \
		jq -c '.[]' "$$work_dir/$$rule_file.json" | while read -r finding; do \
			path=$$(printf '%s' "$$finding" | jq -r '.file'); line=$$(printf '%s' "$$finding" | jq -r '.range.start.line'); \
			jq -e --arg rule "$$rule" --arg path "$$path" --arg line "$$line" 'any(.entries[]; .rule == $$rule and .path == $$path and .line == ($$line | tonumber))' .vrooli/portability-lint-allowlist.json >/dev/null || { echo "unallowlisted portability finding: $$rule $$path:$$line" >&2; exit 1; }; \
		done; \
	done

lint-library-contracts: ## Enforce shared-library source contracts (no bundler-injected environment)
	@set -eu; \
	command -v ast-grep >/dev/null 2>&1 || { echo 'ast-grep is required; install the governed tool described by internal/tools/ast-grep/tool.json' >&2; exit 1; }; \
	ast-grep scan --config sgconfig.yml --rule .ast-grep/rules/no-bundler-env-in-shared-library.yml

lint-artifact-paths: ## Reject hardcoded generated-artifact locations (see docs/reference/storage-retention.md)
	@set -eu; \
	command -v ast-grep >/dev/null 2>&1 || { echo 'ast-grep is required; install the governed tool described by internal/tools/ast-grep/tool.json' >&2; exit 1; }; \
	ast-grep scan --config sgconfig.yml --rule .ast-grep/rules/no-artifact-path-literal.yml --globs '!**/*_test.go'

check: lint type test check-packages acquisition-schema-check fleet-contract-check lint-portability lint-library-contracts lint-artifact-paths ## Run lint, type, and test quality gates (core + packages)

hygiene: ## Run repository hygiene checks
	@if command -v vrooli >/dev/null 2>&1; then \
		VROOLI_SOURCE_ROOT="$(CURDIR)" vrooli hygiene; \
	else \
		$(VROOLI) hygiene; \
	fi
	@go run ./internal/deployability/cmd/platform-support --check

fmt-packages: ## Format Go code in packages/*
	@vrooli package list --json | jq -r '.packages[] | select(.manifest.package.language == "go") | .root_path' | xargs -r -n1 gofumpt -w

lint-packages: ## Lint Go code in packages/*
	@vrooli package list --json | jq -r '.packages[] | select(.manifest.package.language == "go") | .root_path' | xargs -r -n1 sh -c 'cd "$$0" && golangci-lint run ./...'

type-packages: ## Compile-check Go packages in packages/*
	@vrooli package list --json | jq -r '.packages[] | select(.manifest.package.language == "go") | .root_path' | xargs -r -n1 sh -c 'cd "$$0" && go test -run "^$$" ./...'

test-packages: ## Run Go tests in packages/*
	@vrooli package list --json | jq -r '.packages[].name' | xargs -r -n1 vrooli package test

check-packages: ## Run quality gates across packages/*
	@$(MAKE) fmt-packages lint-packages type-packages test-packages

clean: ## Clean build artifacts via the CLI
	@$(VROOLI) clean
