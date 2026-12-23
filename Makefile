VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
PKG     := github.com/thomas666-beast/jarnhus/internal/cli
LDFLAGS := -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT)

.PHONY: build freebsd test

build:
	go build -ldflags "$(LDFLAGS)" -o bin/jarnhus ./cmd/jarnhus

freebsd:
	GOOS=freebsd GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/freebsd/jarnhus ./cmd/jarnhus

test:
	go test ./...
