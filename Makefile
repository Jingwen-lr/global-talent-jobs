.PHONY: generate test lint build image
generate:
	sqlc generate
test:
	go test -race ./...
lint:
	golangci-lint run
build:
	CGO_ENABLED=0 go build -ldflags "-X main.version=$$(git rev-parse --short HEAD)" -o bin/gtj ./cmd/gtj
image:
	docker build -t gtj:dev .
