.PHONY: build test lint

build:
	go build -o _bin/ad ./cmd/ad

test:
	go test ./...

lint:
	go vet ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
