VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo v0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD   ?= dev
LDFLAGS := -s -w \
	-X github.com/trapcat-net/trapcat/internal/version.Version=$(VERSION) \
	-X github.com/trapcat-net/trapcat/internal/version.Commit=$(COMMIT) \
	-X github.com/trapcat-net/trapcat/internal/version.Build=$(BUILD)

.PHONY: build test fmt vet lint run clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/trapcat ./cmd/trapcat

test:
	go test -race ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...

run: build
	./bin/trapcat run --config configs/trapcat.example.yaml

clean:
	rm -rf bin
