VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w -X github.com/iamjaekim/gh-relay/internal/buildinfo.Version=$(VERSION) -X github.com/iamjaekim/gh-relay/internal/buildinfo.Commit=$(COMMIT)

.PHONY: build test vet fmt-check check install-local release-assets

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o gh-relay .

test:
	go test ./...

vet:
	go vet ./...

fmt-check:
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)

check: fmt-check vet test

# Installs this working copy as a local gh extension (the directory must be named gh-relay).
install-local: build
	gh extension install .

release-assets:
	scripts/release-assets.sh $(TAG)
