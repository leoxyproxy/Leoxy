GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
GOARM ?=
DIST ?= dist

EXT :=
ifeq ($(GOOS),windows)
EXT := .exe
endif

ARCH := $(GOARCH)
ifneq ($(GOARM),)
ARCH := $(GOARCH)v$(GOARM)
endif

OUTPUT := $(DIST)/leoxy-$(GOOS)-$(ARCH)$(EXT)

.PHONY: build test test-e2e run

build:
	go build -trimpath -o $(OUTPUT) ./app/cli

test:
	go test ./...

test-e2e:
	bash script/e2e/e2e.sh

run:
	go run ./app/cli
