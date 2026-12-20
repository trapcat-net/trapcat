VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo v0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w \
	-X github.com/trapcat-net/trapcat/internal/version.Version=$(VERSION) \
	-X github.com/trapcat-net/trapcat/internal/version.Commit=$(COMMIT)

.PHONY: build test fmt vet run clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/trapcat ./cmd/trapcat

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

run: build
	./bin/trapcat run --config configs/trapcat.example.yaml

clean:
	rm -rf bin
