.PHONY: all build app plugins desktop desktop-dev generate dev test fmt vet clean resume-tools

DESKTOP_TAGS ?= production desktop

all: build

# Generate the .gth artifacts, then build the app and the bundled plugins.
build: generate app plugins

# The root binary. Run from the repository root.
app:
	go build -o get-hired .

# Build every bundled plugin into the directory the host scans.
plugins:
	mkdir -p plugins
	cd plugins/hn-whoishiring && go build -o ../get-hired-plugin-hn-whoishiring .
	cd plugins/reddit && go build -o ../get-hired-plugin-reddit .

# The native desktop binary. Requires the Wails v3 Linux dependencies
# (GTK4 and WebKitGTK 6.0). For GTK3/WebKit2GTK 4.1 use:
#   make desktop DESKTOP_TAGS="production desktop gtk3"
desktop:
	mkdir -p bin/plugins
	go build -tags "$(DESKTOP_TAGS)" -o bin/get-hired .
	cd plugins/hn-whoishiring && go build -o ../../bin/plugins/get-hired-plugin-hn-whoishiring .
	cd plugins/reddit && go build -o ../../bin/plugins/get-hired-plugin-reddit .

desktop-dev:
	mkdir -p bin/plugins
	go build -tags "desktop $(filter-out production,$(DESKTOP_TAGS))" -o bin/get-hired .
	cd plugins/hn-whoishiring && go build -o ../../bin/plugins/get-hired-plugin-hn-whoishiring .
	cd plugins/reddit && go build -o ../../bin/plugins/get-hired-plugin-reddit .

# Regenerate app_gothic.go and app_gothic.js from app.gth and components.gth.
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
	rm -rf data bin
