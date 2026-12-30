BINARY := cc-session-search
GOLANGCI_LINT_VERSION := v2.16.0
GOLANGCI_LINT := bin/golangci-lint

.DEFAULT_GOAL := help

## help: Show available targets
.PHONY: help
help:
	@sed -n 's/^## //p' $(MAKEFILE_LIST)

## build: Build the binary into bin/
.PHONY: build
build:
	go build -o bin/$(BINARY) ./cmd/$(BINARY)

## install: Install the binary into GOBIN
.PHONY: install
install:
	go install ./cmd/$(BINARY)

## test: Run tests with the race detector
.PHONY: test
test:
	go test -race -shuffle=on ./...

## lint: Run static analysis
.PHONY: lint
lint: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run ./...

## fmt: Format the code
.PHONY: fmt
fmt: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) fmt ./...

## tools: Install development tools into bin/
.PHONY: tools
tools: $(GOLANGCI_LINT)

$(GOLANGCI_LINT):
	GOBIN=$(CURDIR)/bin go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
