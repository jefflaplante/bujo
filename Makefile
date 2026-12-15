# bujo - CLI Bullet Journal
# JSON source of truth, Markdown export for Obsidian

BINARY    := bujo
MODULE    := github.com/jefflaplante/bujo
VERSION   := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT    := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

PREFIX    := $(HOME)/.local
BINDIR    := $(PREFIX)/bin

GOFLAGS   := -trimpath
LDFLAGS   := -s -w \
	-X '$(MODULE)/cmd.Version=$(VERSION)' \
	-X '$(MODULE)/cmd.Commit=$(COMMIT)' \
	-X '$(MODULE)/cmd.BuildDate=$(BUILD_DATE)'

# Default target
.PHONY: all
all: build

# ── Build ──────────────────────────────────────────────────
.PHONY: build
build: ## Build the bujo binary
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BINARY) .

# ── Install ────────────────────────────────────────────────
.PHONY: install
install: build ## Build and install to $(BINDIR) [default: ~/.local/bin]
	install -d $(BINDIR)
	install -m 755 $(BINARY) $(BINDIR)/$(BINARY)
	@echo "Installed $(BINARY) to $(BINDIR)/$(BINARY)"

.PHONY: uninstall
uninstall: ## Remove installed binary
	rm -f $(BINDIR)/$(BINARY)
	@echo "Removed $(BINDIR)/$(BINARY)"

# ── Test ───────────────────────────────────────────────────
.PHONY: test
test: ## Run all tests
	go test ./... -v -count=1

.PHONY: test-short
test-short: ## Run tests without verbose output
	go test ./... -count=1

.PHONY: test-race
test-race: ## Run all tests with the race detector
	go test ./... -race -count=1

.PHONY: test-cover
test-cover: ## Run tests with coverage report
	go test ./... -coverprofile=coverage.out -count=1
	go tool cover -func=coverage.out
	@echo ""
	@echo "HTML report: go tool cover -html=coverage.out"

# ── Lint / Vet ─────────────────────────────────────────────
.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: fmt-check
fmt-check: ## Fail when any file is not gofmt-formatted
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

STATICCHECK_VERSION := v0.8.2

.PHONY: staticcheck
staticcheck: ## Run staticcheck (pinned version)
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

.PHONY: lint
lint: fmt-check vet staticcheck ## Run all static checks
	@echo "Lint passed"

.PHONY: ci
ci: build fmt-check vet staticcheck test-race ## Everything the CI workflow runs

# ── Clean ──────────────────────────────────────────────────
.PHONY: clean
clean: ## Remove build artifacts
	rm -f $(BINARY)
	rm -f coverage.out

# ── Dev helpers ────────────────────────────────────────────
.PHONY: run
run: build ## Build and run with args: make run ARGS="add 'Buy milk'"
	./$(BINARY) $(ARGS)

.PHONY: version
version: ## Show version that would be embedded
	@echo "Version:    $(VERSION)"
	@echo "Commit:     $(COMMIT)"
	@echo "Build date: $(BUILD_DATE)"
	@echo "Install to: $(BINDIR)"

# ── Help ───────────────────────────────────────────────────
.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'
