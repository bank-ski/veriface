SHELL := /bin/bash

GO ?= go
CGO_ENABLED ?= 0
export CGO_ENABLED

.PHONY: help fmt vet build test lint check

help:
	@echo "make fmt     # gofmt"
	@echo "make vet     # go vet ./..."
	@echo "make build   # go build ./..."
	@echo "make test    # go test ./..."
	@echo "make lint    # golangci-lint run -c .golangci.yml ./..."
	@echo "make check   # fmt + build + test"

fmt:
	gofmt -w cmd internal

vet:
	$(GO) vet ./...

build:
	$(GO) build ./...

test:
	$(GO) test ./...

lint:
	golangci-lint run -c .golangci.yml ./...

check: fmt build test
