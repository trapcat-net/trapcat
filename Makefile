COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD   ?= dev
LDFLAGS := -s -w \
	-X github.com/trapcat-net/trapcat/internal/version.Commit=$(COMMIT) \
	-X github.com/trapcat-net/trapcat/internal/version.Build=$(BUILD)

.PHONY: build test fmt vet lint run clean pawn java

build:
	go build -ldflags "$(LDFLAGS)" -o bin/ ./cmd/...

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

# Compiles the script for game servers. Needs the Pawn compiler 3.10.
PAWNCC ?= pawncc
pawn:
	$(PAWNCC) plugins/pawn/filterscript/trapcat.pwn -iplugins/pawn -iplugins/pawn/filterscript/test-include \
		'-;+' '-(+' -d0 -oplugins/pawn/filterscript/trapcat.amx

# Compiles the plugin for game servers. Needs JDK 17.
java:
	sh plugins/java/build.sh

clean:
	rm -rf bin
