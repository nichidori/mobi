BINARY  := bin/mobi
VERSION ?= 0.3.0
LDFLAGS := -X github.com/nichidori/mobi/internal/version.Version=$(VERSION)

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
