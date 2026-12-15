VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 1.0.0)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)

.PHONY: build install test lint fmt demo snapshot clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/sumi ./cmd/sumi

install:
	go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/sumi

test:
	go test ./...

lint:
	go vet ./...
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

fmt:
	gofmt -w .

demo: build
	./bin/sumi --demo

snapshot:
	goreleaser release --snapshot --clean

clean:
	go clean
	rm -rf ./bin ./dist
