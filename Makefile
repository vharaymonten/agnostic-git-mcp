BINARY     := agnostic-git-mcp
PKG        := ./cmd/agnostic-git-mcp
MODULE     := github.com/vharaymonten/agnostic-git-mcp
BIN_DIR    := bin
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS    := -s -w -X $(MODULE)/internal/constant.Version=$(VERSION) -X $(MODULE)/internal/constant.Commit=$(COMMIT)
GOBIN_DIR  := $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin)

CONFIG     ?= config.yaml
TRANSPORT  ?= stdio
MCP_NAME   ?= agnostic-git
SCOPE      ?= local
TEST_PKGS  := $(shell go list ./... | grep -v /internal/mock)

.DEFAULT_GOAL := help

.PHONY: help
help: # list available make targets
	@printf "\033[32musage: make [target]\033[0m\n\n"
	@grep -E '^[a-zA-Z_-]+:.*?# .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?# "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: # build the binary into bin/
	@mkdir -p $(BIN_DIR)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) $(PKG)
	@echo "built $(BIN_DIR)/$(BINARY) $(VERSION)"

.PHONY: run
run: build # build, then run the server (TRANSPORT=stdio|http, CONFIG=config.yaml if it exists)
	@if [ "$(TRANSPORT)" = "stdio" ]; then echo "stdio server: speaks JSON-RPC on stdin/stdout, Ctrl-C to stop. Use TRANSPORT=http for a URL." >&2; fi
	@./$(BIN_DIR)/$(BINARY) serve --transport $(TRANSPORT) $(if $(wildcard $(CONFIG)),--config $(CONFIG),)

.PHONY: install
install: # install the binary into GOBIN (or GOPATH/bin)
	go install -trimpath -ldflags "$(LDFLAGS)" $(PKG)
	@echo "installed $(GOBIN_DIR)/$(BINARY) $(VERSION)"
	@echo "next: make claude-add   (registers it with Claude Code as '$(MCP_NAME)')"

.PHONY: uninstall
uninstall: # remove the installed binary
	rm -f $(GOBIN_DIR)/$(BINARY)

.PHONY: claude-add
claude-add: install # register the installed binary with Claude Code (SCOPE=local|user)
	claude mcp add --scope $(SCOPE) --transport stdio $(MCP_NAME) -- $(GOBIN_DIR)/$(BINARY) serve
	@echo "Bitbucket credentials come from the environment Claude Code starts in:"
	@echo "  export BITBUCKET_EMAIL=... BITBUCKET_API_TOKEN=... BITBUCKET_WORKSPACE=..."
	@echo "check with: claude mcp get $(MCP_NAME)   or /mcp inside a session"

.PHONY: claude-remove
claude-remove: # unregister the server from Claude Code
	claude mcp remove --scope $(SCOPE) $(MCP_NAME)

.PHONY: test
test: # run unit tests with the race detector
	go test -race -count=1 $(TEST_PKGS)

.PHONY: cover
cover: # run tests with coverage and print the total
	@mkdir -p coverage
	go test -count=1 -coverprofile=coverage/coverage.out $(TEST_PKGS)
	go tool cover -func=coverage/coverage.out | tail -1

.PHONY: lint
lint: # run go vet and golangci-lint
	go vet ./...
	golangci-lint run ./...

.PHONY: fmt
fmt: # format code
	gofmt -w cmd internal pkg

.PHONY: mock
mock: # regenerate mocks in internal/mock
	go generate ./internal/provider/ ./internal/service/

.PHONY: tidy
tidy: # tidy go.mod and go.sum
	go mod tidy

.PHONY: tools
tools: # install golangci-lint and lefthook, and set up the pre-commit hook
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install github.com/evilmartians/lefthook@latest
	lefthook install

.PHONY: clean
clean: # remove build and coverage output
	rm -rf $(BIN_DIR) coverage
