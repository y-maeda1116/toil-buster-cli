.PHONY: build build-all run test test-race test-coverage fmt lint vulncheck security-check clean help

BIN_DIR := bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -ldflags "-s -w -X github.com/y-maeda1116/toil-buster-cli/internal/version.Version=$(VERSION)"
PKGS := ./cmd/... ./internal/...
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

ifeq ($(OS),Windows_NT)
    EXE_EXT := .exe
else
    EXE_EXT :=
endif

GOLANGCI_BIN := $(shell go env GOPATH)/bin/golangci-lint
GOVULNCHECK_BIN := $(shell go env GOPATH)/bin/govulncheck

# --- Build ---

build: ## 今の OS 向けに bin/tb を作る
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath $(LDFLAGS) -o $(BIN_DIR)/tb$(EXE_EXT) ./cmd/tb

build-all: ## 配布対象の全 OS 向けに bin/<os>-<arch>/ に作る
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=""; [ "$$os" = windows ] && ext=".exe"; \
		echo "$$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath $(LDFLAGS) -o $(BIN_DIR)/$$os-$$arch/tb$$ext ./cmd/tb || exit 1; \
	done

run: ## 例: make run ARGS="errors prod-api --time 10m"
	go run ./cmd/tb $(ARGS)

# --- Test ---

test: ## テスト (PBT は 1 性質あたり 500 回)
	go test $(PKGS)

test-race:
	go test -race $(PKGS)

test-coverage:
	go test -coverprofile=coverage.out $(PKGS)
	go tool cover -html=coverage.out -o coverage.html

# --- Lint / Security ---

fmt:
	gofmt -w cmd internal

lint: ensure-golangci-lint ## golangci-lint
	$(GOLANGCI_BIN) run $(PKGS)

vulncheck: ensure-govulncheck ## govulncheck
	$(GOVULNCHECK_BIN) $(PKGS)

security-check: lint vulncheck ## golangci-lint + govulncheck

ensure-golangci-lint:
	@test -x $(GOLANGCI_BIN) || go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

ensure-govulncheck:
	@test -x $(GOVULNCHECK_BIN) || go install golang.org/x/vuln/cmd/govulncheck@v1.11.0

clean: ## ビルド結果とカバレッジを消す
	rm -rf $(BIN_DIR) dist build coverage.out coverage.html

help:
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{ printf "  %-14s %s\n", $$1, $$2 }'
