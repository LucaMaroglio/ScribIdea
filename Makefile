# Nessun CGO: il binario non dipende da librerie C e si compila per Linux
# anche da macOS.
export CGO_ENABLED = 0

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  = -s -w -X main.version=$(VERSION)
CMD      = ./cmd/scribidea

# Le versioni Debian iniziano con una cifra: senza tag si usa il numero di commit.
DEB_VERSION ?= $(shell git describe --tags --match 'v[0-9]*' 2>/dev/null | sed 's/^v//' | grep . || echo "0.0.0+git$$(git rev-list --count HEAD).$$(git rev-parse --short HEAD)")
NFPM = go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2

.PHONY: build test vet check linux deb clean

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

deb: linux
	sh packaging/licenses.sh > dist/third-party-licenses.txt
	ARCH=amd64 DEB_VERSION="$(DEB_VERSION)" $(NFPM) pkg --config packaging/nfpm.yaml --packager deb --target dist/
	ARCH=arm64 DEB_VERSION="$(DEB_VERSION)" $(NFPM) pkg --config packaging/nfpm.yaml --packager deb --target dist/

clean:
	rm -rf bin dist
