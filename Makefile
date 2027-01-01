SHELL := /bin/bash

GO ?= go
CGO_ENABLED ?= 0
GOEXPERIMENT ?= simd
export CGO_ENABLED GOEXPERIMENT

.PHONY: help fmt vet build build-simd test test-simd lint check

help:
	@echo "make fmt     # gofmt"
	@echo "make vet     # go vet ./..."
	@echo "make build   # go build ./..."
	@echo "make build-simd # GOEXPERIMENT=simd go build ./..."
	@echo "make test    # go test ./..."
	@echo "make lint    # golangci-lint run -c .golangci.yml ./..."
	@echo "make check   # fmt + build + test"

fmt:
	gofmt -w cmd internal

vet:
	$(GO) vet ./...

build:
	$(GO) build ./...

build-simd:
	GOEXPERIMENT=simd $(GO) build ./...

test:
	$(GO) test ./...

test-simd:
	GOEXPERIMENT=simd $(GO) test ./internal/lab/fraud

lint:
	golangci-lint run -c .golangci.yml ./...

check: fmt build test
