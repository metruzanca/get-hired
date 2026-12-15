.PHONY: all build app plugins generate dev test check hooks fmt vet clean resume-tools

all: build

# Generate the view artifacts, then build the app and the bundled plugins.
build: generate app plugins

# The root binary. Run from the repository root.
app:
	go build -o get-hired .

# Build every bundled plugin into the directory the host scans.
plugins:
	mkdir -p plugins
	cd plugins/hn-whoishiring && go build -o ../get-hired-plugin-hn-whoishiring .
	cd plugins/reddit && go build -o ../get-hired-plugin-reddit .

# Regenerate app_gothic.go and app_gothic.js from app.go and components.go.
generate:
	go generate ./...

# Install the pinned JSON Resume renderer used for application PDFs.
resume-tools:
	@test -f tools/resume/node_modules/resume-cli/package.json || \
		PUPPETEER_SKIP_DOWNLOAD=1 npm ci --prefix tools/resume --no-audit --no-fund

# Build everything and start the server.
dev: build resume-tools
	./get-hired

# Run the root module and every nested module.
test:
	go test ./...
	cd pluginapi && go test ./...
	cd plugins/hn-whoishiring && go test ./...
	cd plugins/reddit && go test ./...

# Run every local check before pushing. CI runs the same target.
check:
	./scripts/check-generated-views.sh
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed; run make fmt" >&2; gofmt -l .; exit 1)
	$(MAKE) app plugins
	$(MAKE) vet
	$(MAKE) test

# Install the tracked pre-push hook for this checkout.
hooks:
	git config core.hooksPath .githooks

fmt:
	gofmt -w .
	cd pluginapi && gofmt -w .
	cd plugins/hn-whoishiring && gofmt -w .
	cd plugins/reddit && gofmt -w .

vet:
	go vet ./...
	cd pluginapi && go vet ./...
	cd plugins/hn-whoishiring && go vet ./...
	cd plugins/reddit && go vet ./...

clean:
	rm -f get-hired plugins/get-hired-plugin-hn-whoishiring plugins/get-hired-plugin-reddit
	rm -rf data
