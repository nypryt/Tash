# Tash — build, test and release helpers.
#
#   make build   current platform -> dist/tash[.exe]
#   make cross   all release targets -> dist/tash_<os>_<arch>[.exe], portable archives, installers + dist/SHA256SUMS
#   make test    go test ./...
#   make vet     go vet ./...
#   make fmt     go fmt ./...
#   make run     go run ./cmd/tash --demo
#   make validate verify dist/ release artifacts (after make cross)
#   make clean   remove dist/ and bin/

# Version is read from the single authoritative VERSION file at the root.
VERSION ?= $(shell tr -d ' \t\r\n' < VERSION)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LOCAL_OS  := $(shell go env GOOS)
LOCAL_EXE := $(if $(filter windows,$(LOCAL_OS)),.exe,)

LDFLAGS := -s -w \
	-X tash.dev/tash/internal/version.Version=$(VERSION) \
	-X tash.dev/tash/internal/version.Commit=$(COMMIT) \
	-X tash.dev/tash/internal/version.Date=$(DATE)

.PHONY: all build cross test vet fmt run validate clean help

all: build

build:
	@mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/tash$(LOCAL_EXE) ./cmd/tash
	@echo "Built dist/tash$(LOCAL_EXE) ($$(go env GOOS)/$$(go env GOARCH))"

cross:
	@VERSION="$(VERSION)" COMMIT="$(COMMIT)" DATE="$(DATE)" bash scripts/build.sh all

test:
	go test ./...

vet:
	go vet ./...

fmt:
	go fmt ./...

run:
	go run ./cmd/tash --demo

validate:
	go run ./scripts/validate-release -dist dist

clean:
	rm -rf dist bin

help:
	@echo "Targets: build cross test vet fmt run validate clean"
