# kubeMosaic Unified Server Makefile

IMG ?= kubemosaic-server:latest
REGISTRY ?= docker.io/icurfer

.PHONY: all build run test clean docker-build docker-push deploy

all: build

# ─────────────────────────────────────────────────────────────────
# Build
# ─────────────────────────────────────────────────────────────────
build:
	go build -o bin/kubemosaic-server ./cmd/server

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
		-ldflags="-w -s" \
		-o bin/kubemosaic-server-linux \
		./cmd/server

# ─────────────────────────────────────────────────────────────────
# Run locally
# ─────────────────────────────────────────────────────────────────
run:
	go run ./cmd/server

run-local:
	TLS_CERT_FILE=./test/certs/server.crt \
	TLS_KEY_FILE=./test/certs/server.key \
	go run ./cmd/server

# ─────────────────────────────────────────────────────────────────
# Test & Lint
# ─────────────────────────────────────────────────────────────────
test:
	go test -v ./...

lint:
	golangci-lint run

fmt:
	go fmt ./...

vet:
	go vet ./...

# ─────────────────────────────────────────────────────────────────
# Docker
# ─────────────────────────────────────────────────────────────────
docker-build:
	docker build -t $(IMG) .

docker-push: docker-build
	docker tag $(IMG) $(REGISTRY)/$(IMG)
	docker push $(REGISTRY)/$(IMG)

docker-build-push: docker-build docker-push

# ─────────────────────────────────────────────────────────────────
# Kubernetes Deploy
# ─────────────────────────────────────────────────────────────────
deploy:
	kubectl apply -f deploy/

undeploy:
	kubectl delete -f deploy/ --ignore-not-found

# ─────────────────────────────────────────────────────────────────
# Certificates (for development)
# ─────────────────────────────────────────────────────────────────
gen-certs:
	@mkdir -p test/certs
	@cd test/certs && ./create_secret.sh

# ─────────────────────────────────────────────────────────────────
# Clean
# ─────────────────────────────────────────────────────────────────
clean:
	rm -rf bin/
	go clean

# ─────────────────────────────────────────────────────────────────
# Go mod
# ─────────────────────────────────────────────────────────────────
tidy:
	go mod tidy

download:
	go mod download

# ─────────────────────────────────────────────────────────────────
# Help
# ─────────────────────────────────────────────────────────────────
help:
	@echo "Usage:"
	@echo "  make build          - Build binary"
	@echo "  make run            - Run locally"
	@echo "  make test           - Run tests"
	@echo "  make docker-build   - Build Docker image"
	@echo "  make docker-push    - Push Docker image"
	@echo "  make deploy         - Deploy to Kubernetes"
	@echo "  make undeploy       - Remove from Kubernetes"
	@echo "  make clean          - Clean build artifacts"
