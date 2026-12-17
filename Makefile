.PHONY: frontend build test vet run clean

GO ?= go
BUN ?= bun
BINARY := bin/snaplake

frontend:
	cd frontend && $(BUN) install --frozen-lockfile && $(BUN) run build
	touch internal/adapter/inbound/web/static/.gitkeep

build: frontend
	CGO_ENABLED=1 $(GO) build -o $(BINARY) ./cmd/snaplake

test:
	CGO_ENABLED=1 $(GO) test -race -count=1 ./...

vet:
	CGO_ENABLED=1 $(GO) vet ./...

run:
	SNAPLAKE_ENV=dev CGO_ENABLED=1 $(GO) run ./cmd/snaplake

clean:
	rm -rf bin internal/adapter/inbound/web/static/*
	touch internal/adapter/inbound/web/static/.gitkeep
