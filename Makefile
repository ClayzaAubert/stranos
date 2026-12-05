SHELL := /bin/bash
GO ?= go
GOLANGCI_LINT ?= $(or $(shell command -v golangci-lint 2>/dev/null),$(shell $(GO) env GOPATH)/bin/golangci-lint)
VERSION ?= 0.1.0
LDFLAGS := -s -w -X main.version=$(VERSION)
WEB_DIR := web
DIST := internal/httpapi/webui/dist

.PHONY: dev test test-e2e lint build migrate release web-build tidy clean

dev:
	@trap 'kill 0' EXIT INT TERM; \
	if command -v air >/dev/null 2>&1; then air & else $(GO) run ./cmd/stranos & fi; \
	cd $(WEB_DIR) && npm run dev

test:
	$(GO) test ./... -race -count=1
	cd $(WEB_DIR) && npm run test:unit

test-e2e:
	cd e2e && npm ci --no-audit --no-fund && npx playwright test

lint:
	$(GOLANGCI_LINT) run ./...
	cd $(WEB_DIR) && npm run lint && npm run typecheck

tidy:
	$(GO) mod tidy

web-build:
	cd $(WEB_DIR) && npm ci --no-audit --no-fund && npm run generate
	mkdir -p $(DIST)
	find $(DIST) -mindepth 1 -maxdepth 1 ! -name README -exec rm -rf {} +
	cp -r $(WEB_DIR)/.output/public/. $(DIST)/

build: web-build
	mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/stranos ./cmd/stranos
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/stranos-agent ./cmd/stranos-agent

migrate:
	$(GO) run ./cmd/stranos migrate

release: build
	mkdir -p dist
	@for arch in amd64 arm64; do \
	  mkdir -p "dist/$$arch"; \
	  for cmd in stranos stranos-agent; do \
	    CGO_ENABLED=0 GOOS=linux GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o "dist/$$arch/$$cmd" "./cmd/$$cmd" && \
	    tar -C "dist/$$arch" -czf "dist/$${cmd}_$(VERSION)_linux_$$arch.tar.gz" "$$cmd"; \
	  done; \
	  rm -rf "dist/$$arch"; \
	done
	cd dist && sha256sum *.tar.gz > checksums.txt
	@cd dist && for f in *.tar.gz; do sha256sum "$$f" | awk '{print $$1}' > "$$f.sha256"; done

clean:
	rm -rf bin $(DIST) $(WEB_DIR)/.nuxt $(WEB_DIR)/.output
