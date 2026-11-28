.PHONY: build clean test proto install deps tidy gen-docs render-docs check-docs

# Build variables
BINARY_NAME=it2
VERSION=$(shell git describe --tags --always --dirty)
LDFLAGS=-ldflags "-X main.version=$(VERSION)"
PKG=./cmd/it2

# Default target
all: deps proto build

# Build the application
build: install

# Install the application
install:
	go install $(LDFLAGS) $(PKG)

clean:
	rm -rf dist

# Generate protobuf code using Buf
proto:
	go generate ./...

# Run tests
test:
	go test -v ./...

# Run linter
lint:
	go vet ./...
	golangci-lint run

# Format code
fmt:
	go fmt ./...

# Install tool dependencies
deps:
	go mod tidy
	go install github.com/bufbuild/buf/cmd/buf@latest
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Update dependencies
tidy:
	go mod tidy

# Create distribution binaries
dist: clean
	mkdir -p dist
	GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY_NAME)_darwin_amd64 $(PKG)
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o dist/$(BINARY_NAME)_darwin_arm64 $(PKG)
	GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY_NAME)_linux_amd64 $(PKG)
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY_NAME)_windows_amd64.exe $(PKG)

# Generate documentation
gen-docs:
	rm ./docs/it2*.md || true
	go run cmd/gen-docs/main.go --website --hierarchy --doc-path ./docs

# Render the documentation site.
render-docs: gen-docs
	rm ./docs/*.html || true
	cd docs && md2html -templates templates/ -allow-unsafe -vet -html=. -index=README.md -html-ext=html

# Check generated pages and local links. The hierarchy is a pure function of the
# command tree. Compare before rendering so stale input is never repaired by
# the check, and valid uncommitted updates do not depend on Git HEAD.
check-docs:
	go run ./cmd/gen-docs --check-hierarchy --doc-path ./docs
	$(MAKE) render-docs
	go run ./cmd/docs-check
