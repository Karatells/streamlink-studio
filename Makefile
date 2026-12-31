VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null)
PKG     := github.com/Karatells/streamlink-studio
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) -X $(PKG)/internal/version.Commit=$(COMMIT)
APP     := streamlink-studio
DIST    := dist

.PHONY: build run test vet release clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(APP) ./cmd/$(APP)

run: build
	STUDIO_DATA=./data ./$(APP)

test:
	go test ./...

vet:
	gofmt -l . ; go vet ./...

# linux/amd64 + linux/arm64 archives and checksums, as expected by install.sh
release: clean
	mkdir -p $(DIST)
	for arch in amd64 arm64; do \
	  CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP) ./cmd/$(APP) && \
	  tar -C $(DIST) -czf $(DIST)/$(APP)_linux_$$arch.tar.gz $(APP) && rm $(DIST)/$(APP); \
	done
	cd $(DIST) && sha256sum *.tar.gz > checksums.txt

clean:
	rm -rf $(DIST) $(APP)

# catches undefined identifiers in the UI scripts (needs eslint; not part of the build)
check-js:
	@printf '%s\n' "export default [{files:['**/*.js'],languageOptions:{ecmaVersion:2023,sourceType:'module',globals:Object.fromEntries('window document location localStorage sessionStorage navigator fetch setTimeout clearTimeout setInterval clearInterval console matchMedia confirm getSelection URL FormData Event Promise Intl Blob history URLSearchParams'.split(' ').map(k=>[k,'readonly']))},rules:{'no-undef':'error'}}];" > /tmp/studio-eslint.config.mjs
	eslint -c /tmp/studio-eslint.config.mjs web/app.js web/theme.js web/ui/*.js web/login.js web/tg.js web/telegram.js web/languages.config.js
