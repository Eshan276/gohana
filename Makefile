# gohana — common developer commands.
# Run `make help` for the list.

GO       ?= go
PKG      := ./...
BIN_DIR  := bin
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS  := -s -w -X main.Version=$(VERSION) -X main.Commit=$(COMMIT)

# Local Postgres for benchmarks.
PGDATA   ?= /tmp/gohana_pgdata
PGPORT   ?= 7777
PGCONN   ?= postgres://postgres@/gohana_bench?host=/tmp&port=$(PGPORT)

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help.
	@awk 'BEGIN {FS = ":.*##"; printf "Targets:\n"} /^[a-zA-Z0-9_-]+:.*##/ { printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

.PHONY: build
build: ## Build the gohana binary into ./bin.
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/gohana ./cmd/gohana

.PHONY: build-all
build-all: ## Build all binaries (gohana, wireclient, benchchart).
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/gohana      ./cmd/gohana
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/wireclient  ./cmd/wireclient
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/benchchart  ./cmd/benchchart

.PHONY: test
test: ## Run unit tests.
	$(GO) test $(PKG)

.PHONY: test-race
test-race: ## Run unit tests with the race detector.
	$(GO) test -race $(PKG)

.PHONY: vet
vet: ## go vet.
	$(GO) vet $(PKG)

.PHONY: fmt
fmt: ## Format every Go file.
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file needs gofmt.
	@out=$$(gofmt -l . 2>&1); if [ -n "$$out" ]; then echo "gofmt needs to run on:"; echo "$$out"; exit 1; fi

.PHONY: tidy
tidy: ## Run go mod tidy.
	$(GO) mod tidy

.PHONY: lint
lint: vet fmt-check ## Run all lint checks.

.PHONY: ci
ci: lint test ## Everything CI runs.

.PHONY: repl
repl: build ## Run the REPL.
	$(BIN_DIR)/gohana -mode=repl

.PHONY: serve
serve: build ## Run the TCP server on :7878.
	$(BIN_DIR)/gohana -mode=serve -addr=:7878

.PHONY: pg-start
pg-start: ## Start a local Postgres in $(PGDATA) on port $(PGPORT).
	@if [ ! -d "$(PGDATA)/base" ]; then \
		initdb -D "$(PGDATA)" -U postgres --auth=trust --no-locale -E UTF8; \
		echo "port = $(PGPORT)"          >> "$(PGDATA)/postgresql.conf"; \
		echo "unix_socket_directories = '/tmp'" >> "$(PGDATA)/postgresql.conf"; \
		echo "shared_buffers = 1GB"      >> "$(PGDATA)/postgresql.conf"; \
		echo "work_mem = 256MB"          >> "$(PGDATA)/postgresql.conf"; \
	fi
	@pg_ctl -D "$(PGDATA)" -l /tmp/gohana_pglog start
	@sleep 1
	@psql -h /tmp -p $(PGPORT) -U postgres -tc "SELECT 1 FROM pg_database WHERE datname='gohana_bench'" | grep -q 1 || \
	  psql -h /tmp -p $(PGPORT) -U postgres -c "CREATE DATABASE gohana_bench;"
	@echo "Postgres ready on /tmp:$(PGPORT) (db: gohana_bench)"

.PHONY: pg-stop
pg-stop: ## Stop the local Postgres.
	@pg_ctl -D "$(PGDATA)" stop -m fast

.PHONY: bench
bench: build pg-start ## Run the TPC-H benchmark (SF=0.1 by default).
	$(BIN_DIR)/gohana -mode=bench -sf=0.1 -pg='$(PGCONN)'

.PHONY: bench-large
bench-large: build pg-start ## Run the TPC-H benchmark at SF=0.5.
	$(BIN_DIR)/gohana -mode=bench -sf=0.5 -pg='$(PGCONN)'

.PHONY: chart
chart: build-all ## Regenerate bench/results.svg from bench/results.csv.
	$(BIN_DIR)/benchchart -in bench/results.csv -out bench/results.svg

.PHONY: docker
docker: ## Build the Docker image.
	docker build -t gohana:$(VERSION) -t gohana:latest .

.PHONY: clean
clean: ## Remove build artefacts.
	rm -rf $(BIN_DIR)
