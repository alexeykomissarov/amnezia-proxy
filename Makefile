PREFIX ?= $(shell brew --prefix 2>/dev/null || echo /usr/local)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build install test
build:
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o amnezia-proxy ./cmd/amnezia-proxy

install: build
	mkdir -p "$(PREFIX)/bin"
	install -m 755 amnezia-proxy "$(PREFIX)/bin/amnezia-proxy"

test:
	go vet ./...
	go test -race ./...
