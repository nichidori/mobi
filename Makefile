BINARY  := bin/mobi
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X github.com/nichidori/mobi/internal/version.Version=$(VERSION) \
           -X github.com/nichidori/mobi/internal/version.Commit=$(COMMIT) \
           -X github.com/nichidori/mobi/internal/version.Date=$(DATE)

.PHONY: build run test fmt vet clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .

run:
	go run -ldflags "$(LDFLAGS)" .

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

clean:
	rm -rf bin
