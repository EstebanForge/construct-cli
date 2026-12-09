.PHONY: help build build-release sign build-signed release-sign notarize-release build-darwin-zig test test-ci test-unit \
	test-unit-ci test-integration test-coverage bench clean clean-docker clean-all \
	install install-local install-dev uninstall uninstall-local release cross-compile \
	check ci lint lint-ci lint-fix fmt vet dev dev-check run run-dev version \
	deps check-version release-preflight test-acceptance test-live test-containers test-release-gate test-mutation

# Variables
BINARY_NAME := construct
ALIAS_NAME := ct
VERSION := $(shell grep 'Version.*=' internal/constants/constants.go | sed 's/.*"\(.*\)".*/\1/')
VERSION_FILE := $(shell cat VERSION)
BUILD_DIR := bin
BINARY_PATH := $(BUILD_DIR)/$(BINARY_NAME)
DIST_DIR ?= dist

# Local darwin cross-compile (see AGENTS.md "Release Builds"). The tbd shim dirs predate this Makefile: aarch64-shims ships with the macOS SDK setup, x86_64-shims is generated from the same converter with a target swap.
SDKROOT_DARWIN ?= $(HOME)/.local/opt/macos-sdk/MacOSX.sdk
DARWIN_SHIM_ARM64 ?= $(HOME)/.local/opt/macos-sdk/aarch64-shims
DARWIN_SHIM_X86 ?= $(HOME)/.local/opt/macos-sdk/x86_64-shims

# Go parameters
GOCMD := go
GOBUILD := $(GOCMD) build
GOCLEAN := $(GOCMD) clean
GOTEST := $(GOCMD) test
GOGET := $(GOCMD) get
GOMOD := $(GOCMD) mod
GOFMT := $(GOCMD) fmt
GOVET := $(GOCMD) vet
GOLANGCI_LINT := golangci-lint
GOLANGCI_LINT_VERSION ?= 2.12.2
LINT_TIMEOUT ?= 5m

# Build flags
LDFLAGS := -ldflags "-s -w"
SIGN_IDENTITY ?= -

# Default target
.DEFAULT_GOAL := help

help: ## Show this help message
	@echo "The Construct CLI - Build System"
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-22s %s\n", $$1, $$2}'

check-version: ## Ensure VERSION file matches constants.Version
	@const_ver="$(VERSION)"; file_ver="$(VERSION_FILE)"; \
	if [ "$$const_ver" != "$$file_ver" ]; then \
		echo "Version mismatch: internal/constants/constants.go=$$const_ver VERSION=$$file_ver"; \
		exit 1; \
	fi

build: ## Build the binary
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	$(GOBUILD) $(LDFLAGS) -o $(BINARY_PATH) ./cmd/construct
	@if [ "$$(uname -s)" = "Darwin" ]; then codesign --force --sign - $(BINARY_PATH); fi
	@echo "✓ Built: $(BINARY_PATH)"

build-embedded: ## Build with the embedded msb runtime pair (fetches assets from the upstream release)
	@echo "Building $(BINARY_NAME) with the embedded msb runtime..."
	./scripts/embed-msb-runtime.sh
	@mkdir -p $(BUILD_DIR)
	$(GOBUILD) -tags msbembed $(LDFLAGS) -o $(BINARY_PATH) ./cmd/construct
	@if [ "$$(uname -s)" = "Darwin" ]; then codesign --force --sign - $(BINARY_PATH); fi
	@echo "✓ Built: $(BINARY_PATH) (embedded msb pair)"
	@mkdir -p $(HOME)/.local/bin
	cp $(BINARY_PATH) $(HOME)/.local/bin/$(BINARY_NAME)
	@if [ "$$(uname -s)" = "Darwin" ]; then codesign --force --sign - $(HOME)/.local/bin/$(BINARY_NAME); fi
	@echo "✓ Installed: $(HOME)/.local/bin/$(BINARY_NAME)"

build-release: ## Build optimized release binary for current platform
	@echo "Building release binary..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 $(GOBUILD) $(LDFLAGS) -trimpath -o $(BINARY_PATH) ./cmd/construct
	@echo "✓ Release binary built: $(BINARY_PATH)"

sign: build ## Ad-hoc sign binary on macOS
	@if [ "$$(uname)" = "Darwin" ]; then \
		codesign --force -s "$(SIGN_IDENTITY)" $(BINARY_PATH); \
		xattr -d com.apple.quarantine $(BINARY_PATH) 2>/dev/null || true; \
		echo "✓ Signed: $(BINARY_PATH)"; \
	else \
		echo "ℹ️  Skipping sign (non-macOS)"; \
	fi

build-darwin-zig: ## Cross-build dist/construct-darwin-{arm64,amd64} via zig + macOS SDK (local release path)
	@command -v zig >/dev/null 2>&1 || { echo "✗ zig not in PATH"; exit 1; }
	@test -d "$(SDKROOT_DARWIN)" || { echo "✗ macOS SDK missing at $(SDKROOT_DARWIN)"; exit 1; }
	@test -d "$(DARWIN_SHIM_ARM64)/frameworks" || { echo "✗ arm64 tbd shims missing at $(DARWIN_SHIM_ARM64) (see AGENTS.md Release Builds)"; exit 1; }
	@test -d "$(DARWIN_SHIM_X86)/frameworks" || { echo "✗ x86_64 tbd shims missing at $(DARWIN_SHIM_X86) (see AGENTS.md Release Builds)"; exit 1; }
	@mkdir -p "$(DIST_DIR)"
	GOOS=darwin GOARCH=arm64 ./scripts/embed-msb-runtime.sh
	CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 CC="zig cc -target aarch64-macos" CGO_CFLAGS="-isysroot $(SDKROOT_DARWIN)" CGO_LDFLAGS="-F $(DARWIN_SHIM_ARM64)/frameworks -F $(SDKROOT_DARWIN)/System/Library/Frameworks -L $(DARWIN_SHIM_ARM64)/usr-lib" go build -tags msbembed -ldflags "-s -w" -o "$(DIST_DIR)/construct-darwin-arm64" ./cmd/construct
	GOOS=darwin GOARCH=amd64 ./scripts/embed-msb-runtime.sh
	CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 CC="zig cc -target x86_64-macos" CGO_CFLAGS="-isysroot $(SDKROOT_DARWIN)" CGO_LDFLAGS="-F $(DARWIN_SHIM_X86)/frameworks -F $(SDKROOT_DARWIN)/System/Library/Frameworks -L $(DARWIN_SHIM_X86)/usr-lib" go build -tags msbembed -ldflags "-s -w" -o "$(DIST_DIR)/construct-darwin-amd64" ./cmd/construct
	@echo "✓ darwin cross-builds in $(DIST_DIR)"

build-signed: build sign ## Build, sign, and install to ~/.local/bin (local debug)
	@cp $(BINARY_PATH) ~/.local/bin/$(BINARY_NAME)
	@if [ "$$(uname)" = "Darwin" ]; then \
		codesign --force -s "$(SIGN_IDENTITY)" ~/.local/bin/$(BINARY_NAME); \
		xattr -d com.apple.quarantine ~/.local/bin/$(BINARY_NAME) 2>/dev/null || true; \
	fi
	@echo "✓ Installed: ~/.local/bin/$(BINARY_NAME)"

release-sign: ## Sign macOS release binaries in dist/ (optional; set RELEASE_SIGN=1)
	@if [ "$${RELEASE_SIGN:-0}" != "1" ]; then \
		echo "ℹ️  RELEASE_SIGN!=1; skipping release signing"; \
	elif [ "$$(uname)" = "Darwin" ]; then \
		for bin in "$(DIST_DIR)/$(BINARY_NAME)-darwin-amd64" "$(DIST_DIR)/$(BINARY_NAME)-darwin-arm64"; do \
			if [ -f "$$bin" ]; then \
				codesign -s "$(SIGN_IDENTITY)" -f "$$bin"; \
				echo "✓ Signed $$bin"; \
			else \
				echo "ℹ️  Missing $$bin (skip)"; \
			fi; \
		done; \
	else \
		DIST_DIR="$(DIST_DIR)" ./scripts/sign-release.sh; \
	fi

notarize-release: ## Notarize release artifacts (optional; set RELEASE_NOTARIZE=1)
	@if [ "$${RELEASE_NOTARIZE:-0}" != "1" ]; then \
		echo "ℹ️  RELEASE_NOTARIZE!=1; skipping notarization"; \
	elif [ -x "./scripts/notarize-release.sh" ]; then \
		DIST_DIR="$(DIST_DIR)" VERSION="$${VERSION:-$(VERSION)}" ./scripts/notarize-release.sh; \
	else \
		echo "✗ scripts/notarize-release.sh not found/executable"; \
		exit 1; \
	fi

test: ## Run tests (deps + verify + go test)
	@echo "Downloading dependencies..."
	$(GOMOD) download
	@echo "Verifying dependencies..."
	$(GOMOD) verify
	@echo "Running tests..."
	@if [ "$$($(GOCMD) env CGO_ENABLED)" = "1" ]; then \
		CONSTRUCT_NO_START_RUNTIME=1 $(GOTEST) -v -race ./...; \
	else \
		echo "CGO disabled; running tests without -race"; \
		CONSTRUCT_NO_START_RUNTIME=1 $(GOTEST) -v ./...; \
	fi
	@echo "✓ Tests passed"

test-unit: ## Run Go unit tests
	@echo "Running unit tests..."
	CONSTRUCT_NO_START_RUNTIME=1 $(GOTEST) -v -race -coverprofile=coverage.out ./internal/...
	@echo "✓ Unit tests passed"

test-acceptance: ## Run CLI acceptance scenarios (testscript, real binary)
	@echo "Running acceptance scenarios..."
	CONSTRUCT_NO_START_RUNTIME=1 $(GOTEST) -tags acceptance ./acceptance/...
	@echo "✓ Acceptance scenarios passed"

test-live: ## Run live msb VM gates (real sandbox boots; KVM + msb required)
	@echo "Running live msb gates..."
	@live_home=$$(mktemp -d /var/tmp/construct-live.XXXXXX) || exit 1; \
	trap 'rm -rf "$$live_home"' EXIT; \
	export MSB_HOME="$$live_home/msb-home"; \
	mkdir -p "$$MSB_HOME" || exit 1; \
	msb image pull ghcr.io/estebanforge/construct-box:latest >/dev/null || { echo "image pre-pull failed" >&2; exit 1; }; \
	CONSTRUCT_MSB_LIVE=1 $(GOTEST) -tags msbembed -v -run 'TestMsbLive' -timeout 60m ./internal/runtime/
	@echo "✓ Live msb gates passed"

test-containers: ## Run live OCI container gates (docker/podman + construct-box image required)
	@echo "Running live container gates..."
	@if ! command -v podman >/dev/null 2>&1 && ! command -v docker >/dev/null 2>&1; then \
		echo "no podman or docker found" >&2; exit 1; fi; \
	rt=$$(command -v podman >/dev/null 2>&1 && echo podman || echo docker); \
	if ! $$rt image inspect construct-box:latest >/dev/null 2>&1; then \
		echo "Pulling construct-box image (one-time)..."; \
		$$rt pull ghcr.io/estebanforge/construct-box:latest || { echo "image pull failed" >&2; exit 1; }; \
		$$rt tag ghcr.io/estebanforge/construct-box:latest construct-box:latest || exit 1; \
	fi; \
	CONSTRUCT_CONTAINER_LIVE=1 $(GOTEST) -v -run 'TestContainerLive' -timeout 20m ./internal/runtime/
	@echo "✓ Live container gates passed"

test-release-gate: ## Boot-gate the latest published release artifact (gh + network required)
	@echo "Running release boot gate..."
	@scripts/release-boot-gate.sh
	@echo "✓ Release boot gate passed"

test-mutation: ## Run gremlins mutation testing when installed (skipped otherwise)
	@if command -v gremlins >/dev/null 2>&1; then \
		gremlins unleash --path .; \
	else \
		echo "gremlins not installed; skipping (go install github.com/gremlins-dev/gremlins/cmd/gremlins@latest)"; \
	fi

test-ci: ## Run CI tests
	@$(MAKE) --no-print-directory test

test-unit-ci: ## Run Go unit tests (CI fast)
	@echo "Running unit tests (CI fast)..."
	$(GOTEST) -v ./internal/...
	@echo "✓ Unit tests passed"

test-integration: build ## Run integration tests
	@echo "Running integration tests..."
	@./scripts/integration.sh ./$(BINARY_PATH)
	@echo "✓ Integration tests passed"

test-coverage: ## Run tests with coverage report
	@echo "Generating coverage report..."
	$(GOTEST) -race -coverprofile=coverage.out -covermode=atomic ./internal/...
	$(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo "✓ Coverage report generated: coverage.html"

bench: ## Run benchmarks
	@echo "Running benchmarks..."
	$(GOTEST) -bench=. -benchmem ./internal/...

clean: ## Clean build artifacts
	@echo "Cleaning..."
	$(GOCLEAN)
	rm -f $(BINARY_NAME)
	rm -f $(BINARY_PATH)
	rm -rf $(BUILD_DIR) $(DIST_DIR)
	rm -f coverage.out coverage.html
	@echo "✓ Cleaned"

clean-docker: ## Clean all Docker resources (containers, images, volumes, networks)
	@echo "Cleaning Docker resources..."
	@./scripts/reset-environment.sh
	@echo "✓ Docker resources cleaned"

clean-all: clean clean-docker ## Clean everything (build artifacts + Docker + config)
	@echo "Cleaning everything (including config)..."
	@./scripts/reset-environment.sh --all
	@echo "✓ Full cleanup complete"

install: build ## Install binary and ct alias to /usr/local/bin
	@echo "Installing $(BINARY_NAME) to /usr/local/bin..."
	@sudo cp $(BINARY_PATH) /usr/local/bin/$(BINARY_NAME)
	@sudo ln -sf /usr/local/bin/$(BINARY_NAME) /usr/local/bin/$(ALIAS_NAME)
	@echo "✓ Installed: /usr/local/bin/$(BINARY_NAME)"
	@echo "✓ Alias: /usr/local/bin/$(ALIAS_NAME)"
	@echo ""
	@echo "Verify with: construct version && ct version"

uninstall: ## Uninstall binary from /usr/local/bin
	@echo "Uninstalling $(BINARY_NAME)..."
	@sudo rm -f /usr/local/bin/$(BINARY_NAME)
	@sudo rm -f /usr/local/bin/$(ALIAS_NAME)
	@echo "✓ Uninstalled"

install-local: ## Install to ~/.local/bin with backup and verification (no sudo)
	@./scripts/install-local.sh

install-dev: ## Quick dev install to ~/.local/bin (no backup, no confirmations)
	@./scripts/dev-install.sh

uninstall-local: ## Uninstall from ~/.local/bin with backup options
	@./scripts/uninstall-local.sh

deps: ## Download dependencies
	@echo "Downloading dependencies..."
	$(GOMOD) download
	$(GOMOD) tidy
	@echo "✓ Dependencies updated"

fmt: ## Format Go code
	@echo "Formatting code..."
	$(GOFMT) ./...
	@if command -v goimports >/dev/null 2>&1; then \
		goimports -w .; \
	else \
		echo "goimports not found; skipping import formatting"; \
		echo "Install with: go install golang.org/x/tools/cmd/goimports@latest"; \
	fi
	@echo "✓ Code formatted"

vet: ## Run go vet
	@echo "Running go vet..."
	$(GOVET) ./...
	@echo "✓ Vet passed"

lint: ## Run linters
	@echo "Running golangci-lint..."
	@command -v $(GOLANGCI_LINT) >/dev/null 2>&1 || (echo "$(GOLANGCI_LINT) not installed. Install with: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest" && exit 1)
	@actual_version="$$($(GOLANGCI_LINT) version | awk '{print $$4}' | sed 's/^v//')"; \
	echo "Using golangci-lint $$actual_version (CI pins $(GOLANGCI_LINT_VERSION))"
	$(GOLANGCI_LINT) run --timeout=$(LINT_TIMEOUT)
	@echo "✓ Linting complete"

lint-ci: ## Run linter in CI parity mode (clears cache first)
	@echo "Running CI-parity linter..."
	$(GOLANGCI_LINT) cache clean
	@$(MAKE) --no-print-directory lint

lint-fix: ## Run linter with auto-fix
	@echo "Running linter with auto-fix..."
	@command -v $(GOLANGCI_LINT) >/dev/null 2>&1 || (echo "$(GOLANGCI_LINT) not installed. Install with: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest" && exit 1)
	@actual_version="$$($(GOLANGCI_LINT) version | awk '{print $$4}' | sed 's/^v//')"; \
	echo "Using golangci-lint $$actual_version (CI pins $(GOLANGCI_LINT_VERSION))"
	$(GOLANGCI_LINT) run --timeout=$(LINT_TIMEOUT) --fix

check: ## Run full checks (fmt, vet, lint, test, build)
	@echo "==> make fmt"
	@$(MAKE) --no-print-directory fmt
	@echo "==> make vet"
	@$(MAKE) --no-print-directory vet
	@echo "==> make lint"
	@$(MAKE) --no-print-directory lint
	@echo "==> make test"
	@$(MAKE) --no-print-directory test
	@echo "==> make build"
	@$(MAKE) --no-print-directory build
	@echo "✓ Full checks complete"

cross-compile: ## Build for all platforms
	@echo "Cross-compiling for all platforms..."
	@mkdir -p $(DIST_DIR)

	@echo "Building for macOS (Apple Silicon)..."
	GOOS=darwin GOARCH=arm64 $(GOBUILD) $(LDFLAGS) -o $(DIST_DIR)/$(BINARY_NAME)-darwin-arm64 ./cmd/construct

	@echo "Building for macOS (Intel)..."
	GOOS=darwin GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o $(DIST_DIR)/$(BINARY_NAME)-darwin-amd64 ./cmd/construct

	@echo "Building for Linux (amd64)..."
	GOOS=linux GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o $(DIST_DIR)/$(BINARY_NAME)-linux-amd64 ./cmd/construct

	@echo "Building for Linux (arm64)..."
	GOOS=linux GOARCH=arm64 $(GOBUILD) $(LDFLAGS) -o $(DIST_DIR)/$(BINARY_NAME)-linux-arm64 ./cmd/construct

	@echo "✓ Cross-compilation complete"
	@ls -lh $(DIST_DIR)/

release: check-version clean test cross-compile ## Create release build
	@echo "Creating release archives..."
	@mkdir -p $(DIST_DIR)

	@cd $(DIST_DIR) && \
		tar -czf $(BINARY_NAME)-darwin-arm64-$(VERSION).tar.gz $(BINARY_NAME)-darwin-arm64 && \
		tar -czf $(BINARY_NAME)-darwin-amd64-$(VERSION).tar.gz $(BINARY_NAME)-darwin-amd64 && \
		tar -czf $(BINARY_NAME)-linux-amd64-$(VERSION).tar.gz $(BINARY_NAME)-linux-amd64 && \
		tar -czf $(BINARY_NAME)-linux-arm64-$(VERSION).tar.gz $(BINARY_NAME)-linux-arm64

	@cd $(DIST_DIR) && \
		shasum -a 256 *.tar.gz > checksums.txt

	@echo "✓ Release $(VERSION) ready in $(DIST_DIR)/"
	@echo ""
	@echo "Release files:"
	@ls -lh $(DIST_DIR)/*.tar.gz
	@echo ""
	@cat $(DIST_DIR)/checksums.txt

version: ## Show version
	@echo "$(BINARY_NAME) version $(VERSION)"

run: build ## Build and run
	./$(BINARY_PATH)

dev: ## Development mode - build and init
	@$(MAKE) build
	@./$(BINARY_PATH) sys image init
	@echo "✓ Development environment ready"

dev-check: fmt vet test-unit ## Quick development check (fmt, vet, test-unit)
	@echo "✓ Development checks passed"

run-dev: ## Run with hot reload (requires air)
	@which air > /dev/null || (echo "Air not installed. Install: go install github.com/cosmtrek/air@latest" && exit 1)
	@echo "Starting hot reload..."
	air

release-preflight: ## Run release checks against a local tag (usage: make release-preflight TAG=1.2.3)
	@[ -n "$(TAG)" ] || (echo "TAG is required (example: make release-preflight TAG=1.2.3)" && exit 1)
	@git rev-parse --verify --quiet "refs/tags/$(TAG)" >/dev/null || (echo "Tag not found: $(TAG)" && exit 1)
	@git diff --quiet && git diff --cached --quiet || (echo "Working tree must be clean for release-preflight" && exit 1)
	@tmp_dir="$$(mktemp -d)"; \
	echo "Using temporary worktree: $$tmp_dir"; \
	trap 'git worktree remove --force "$$tmp_dir" >/dev/null 2>&1 || true' EXIT; \
	git worktree add --detach "$$tmp_dir" "refs/tags/$(TAG)" >/dev/null; \
	cd "$$tmp_dir"; \
	$(MAKE) --no-print-directory test-ci; \
	$(MAKE) --no-print-directory lint-ci

ci: check ## Run CI checks (full pipeline)
	@echo "✓ CI checks passed"
