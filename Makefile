# ObservePilot monorepo tasks.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG     := github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)
BIN     := bin

.PHONY: all build api agent cli test race vet lint fmt tidy proto dashboard dashboard-dev dev-api dev-agent compose-up compose-down images clean help

all: build test ## build and test everything

build: api agent cli ## build all Go binaries

api: ## build the Platform API
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/observepilot-api ./cmd/api

agent: ## build the agent
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/observe-agent ./cmd/agent

cli: ## build the CLI
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/observe ./cmd/observe

cross: ## cross-compile agent + CLI for linux/darwin/windows
	@for os in linux darwin windows; do for arch in amd64 arm64; do \
	  echo "build $$os/$$arch"; \
	  GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/$$os-$$arch/ ./cmd/agent ./cmd/observe || exit 1; \
	done; done

test: ## run unit tests
	go test ./...

race: ## run tests with the race detector
	go test -race ./...

vet: ## go vet
	go vet ./...

lint: vet ## static analysis (golangci-lint when installed)
	@command -v golangci-lint >/dev/null && golangci-lint run ./... || echo "golangci-lint not installed; ran go vet only"

fmt: ## format Go code
	gofmt -w cmd internal

tidy:
	go mod tidy

proto: ## generate gRPC stubs from api/proto (requires protoc + protoc-gen-go(-grpc))
	protoc -I api/proto --go_out=. --go_opt=module=github.com/digitalrealmforgestudios/observepilot \
	  --go-grpc_out=. --go-grpc_opt=module=github.com/digitalrealmforgestudios/observepilot \
	  api/proto/observepilot/agent/v1/control.proto

dashboard: ## build the dashboard
	cd dashboard && npm ci && npm run build

dashboard-dev: ## run the dashboard in development mode (API on :8080)
	cd dashboard && OBSERVEPILOT_API_URL=http://127.0.0.1:8080 npm run dev

dev-api: ## run the API with in-memory storage and a development token
	go run ./cmd/api --config configs/platform/platform.dev.yaml

dev-agent: ## run an agent against the dev API (pass TOKEN=ope_…)
	OBSERVEPILOT_AGENT_DATA_DIR=$(CURDIR)/.dev/agent OBSERVEPILOT_PLATFORM_URL=http://127.0.0.1:8080 \
	OBSERVEPILOT_PLATFORM_ENROLLMENT_TOKEN=$(TOKEN) OBSERVEPILOT_PLATFORM_TLS_GRPC_INSECURE=true \
	OBSERVEPILOT_LOG_FORMAT=console go run ./cmd/agent run --config ""

compose-up: ## start the full platform stack with Docker Compose
	docker compose -f deployments/docker/docker-compose.yaml up -d --build

compose-down: ## stop the stack (keeps volumes)
	docker compose -f deployments/docker/docker-compose.yaml down

images: ## build container images
	docker build -f deployments/docker/api.Dockerfile -t ghcr.io/digitalrealmforgestudios/observepilot-api:$(VERSION) --build-arg VERSION=$(VERSION) .
	docker build -f deployments/docker/agent.Dockerfile -t ghcr.io/digitalrealmforgestudios/observepilot-agent:$(VERSION) --build-arg VERSION=$(VERSION) .
	docker build -t ghcr.io/digitalrealmforgestudios/observepilot-dashboard:$(VERSION) dashboard

clean:
	rm -rf $(BIN) dist dashboard/.next

help: ## show targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'
