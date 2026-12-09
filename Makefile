.PHONY: help build clean run test lint deps tidy
.DEFAULT_GOAL := help

BINARY := scio

help:
	@echo "Usage: make <target> [ROOT=<dir>]"
	@echo ""
	@echo "Targets:"
	@echo "  build        Build the binary (output: ./bin/$(BINARY))"
	@echo "  clean        Remove the build output in ./bin"
	@echo "  run          Run the server (pass ROOT=<dir> for knowledge store path)"
	@echo "  test         Run all tests"
	@echo "  lint         Run golangci-lint"
	@echo "  deps         Update dependencies"
	@echo "  tidy         Tidy go.mod"
	@echo ""
	@echo "CI runs on GitHub Actions (.github/workflows/ci.yml)."

build:
	go build -o bin/$(BINARY) ./cmd/app

clean:
	rm -rf bin

run:
	go run ./cmd/app $(ROOT)

test:
	go test -race ./...

lint:
	golangci-lint run

deps:
	go get -u ./...

tidy:
	go mod tidy
