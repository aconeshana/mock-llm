BINARY := bin/mock-llm
ADDR   ?= 127.0.0.1:18080

.PHONY: build run test race vet fmt gen gen-debug check clean web-install web-typecheck web-test web-build web-check

build: web-build
	go build -o $(BINARY) ./cmd/mock-llm

run:
	go run ./cmd/mock-llm -addr $(ADDR)

gen:
	go run ./cmd/gen-debug

gen-debug: gen

test:
	go test -v ./...

race:
	go test -race ./...

vet:
	go vet ./...

web-install:
	cd web && pnpm install

web-typecheck:
	cd web && pnpm run typecheck

web-test:
	cd web && pnpm test

web-build:
	cd web && pnpm build

web-check: web-typecheck web-test web-build

check: web-check vet race build

fmt:
	gofmt -w ./cmd ./internal .

clean:
	rm -rf bin mock-llm web/dist
