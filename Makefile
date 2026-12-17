# Nessun CGO: il binario non dipende da librerie C e si compila per Linux
# anche da macOS.
export CGO_ENABLED = 0

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  = -s -w -X main.version=$(VERSION)
CMD      = ./cmd/scribidea

.PHONY: build test vet check linux clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/scribidea $(CMD)

test:
	go test ./...

vet:
	go vet ./...
	@test -z "$$(gofmt -l .)" || { echo "File da formattare:"; gofmt -l .; exit 1; }

check: vet test

linux:
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/scribidea-linux-amd64 $(CMD)
	GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/scribidea-linux-arm64 $(CMD)

clean:
	rm -rf bin dist
