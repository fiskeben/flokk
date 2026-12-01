BINARY  := flokk
PKG     := ./cmd/flokk
DIST    := dist
PREFIX  ?= /usr/local
BINDIR  ?= $(PREFIX)/bin
DESTDIR ?=
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X flokk/internal/cli.version=$(VERSION)
IRC_BINARY  := ircmesh
IRC_PKG     := ./cmd/ircmesh
IRC_LDFLAGS := -s -w -X main.version=$(VERSION)
GORELEASER ?= go run github.com/goreleaser/goreleaser/v2@v2.20.3
DOCKER     ?= docker
TAG        ?= latest

# Linux and Windows build without cgo; macOS needs cgo (BLE stack and
# serial-port detection), so darwin targets build natively on a Mac.
CROSS := linux/amd64 linux/arm64 windows/amd64

.PHONY: all test race vet check build install build-all release-check snapshot docker docker-meshtastik docker-ircmesh clean

all: check build

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

check: vet race

build:
	go build -ldflags '$(LDFLAGS)' -o $(BINARY) $(PKG)
	go build -ldflags '$(IRC_LDFLAGS)' -o $(IRC_BINARY) $(IRC_PKG)

install: build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 $(BINARY) $(IRC_BINARY) "$(DESTDIR)$(BINDIR)"

build-all: $(CROSS) darwin/native

$(CROSS):
	CGO_ENABLED=0 GOOS=$(word 1,$(subst /, ,$@)) GOARCH=$(word 2,$(subst /, ,$@)) \
		go build -ldflags '$(LDFLAGS)' \
		-o $(DIST)/$(BINARY)-$(subst /,-,$@)$(if $(findstring windows,$@),.exe) $(PKG)
	CGO_ENABLED=0 GOOS=$(word 1,$(subst /, ,$@)) GOARCH=$(word 2,$(subst /, ,$@)) \
		go build -ldflags '$(IRC_LDFLAGS)' \
		-o $(DIST)/$(IRC_BINARY)-$(subst /,-,$@)$(if $(findstring windows,$@),.exe) $(IRC_PKG)

darwin/native:
	@if [ "$$(go env GOOS)" = darwin ]; then \
		go build -ldflags '$(LDFLAGS)' -o $(DIST)/$(BINARY)-darwin-$$(go env GOARCH) $(PKG) && \
		go build -ldflags '$(IRC_LDFLAGS)' -o $(DIST)/$(IRC_BINARY)-darwin-$$(go env GOARCH) $(IRC_PKG); \
	else \
		echo "skipping darwin: build it on a Mac (needs cgo)"; \
	fi

# Validate .goreleaser.yaml.
release-check:
	$(GORELEASER) check

# Full local dry run of a release into dist/: every archive plus the Homebrew
# cask (dist/homebrew/Casks/flokk.rb). Publishes nothing.
snapshot:
	HOMEBREW_TAP_GITHUB_TOKEN=unused $(GORELEASER) release --snapshot --clean

# Container images. The default stage in the Dockerfile is ircmesh, the
# long-running server; meshtastik is the one-shot CLI.
docker: docker-ircmesh docker-meshtastik

docker-ircmesh:
	$(DOCKER) build --target ircmesh -t $(IRC_BINARY):$(TAG) .

docker-meshtastik:
	$(DOCKER) build --target meshtastik -t $(BINARY):$(TAG) .

clean:
	rm -rf $(BINARY) $(IRC_BINARY) $(DIST)
