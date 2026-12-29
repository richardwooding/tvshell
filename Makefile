.PHONY: all web go test test-go test-web e2e lint dev pi snapshot clean

BIN := bin/tvshelld

all: web go

web:
	cd web && pnpm install --frozen-lockfile && pnpm build

go:
	go build -trimpath -o $(BIN) ./cmd/tvshelld

# Static arm64 binary for a Raspberry Pi 4/5.
pi: web
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/tvshelld-linux-arm64 ./cmd/tvshelld

test: test-go test-web

test-go:
	go test -race ./...

test-web:
	cd web && pnpm -r test

# End-to-end: real tvshelld + Chromium. PW_CHANNEL=chrome uses an installed
# Chrome instead of Playwright's bundled Chromium.
e2e: web
	cd web/e2e && pnpm exec playwright test

lint:
	golangci-lint run
	cd web && pnpm -r typecheck

# Run on a laptop: opens a Chrome window with the shell, admin at /admin/.
dev: all
	$(BIN) --dev

snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -rf bin dist .tvshell-dev
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
