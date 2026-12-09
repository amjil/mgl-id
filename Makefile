.PHONY: run tidy migrate seed rotate-signing-key test build vendor-ui

COMMON_UI ?= ../mgl-common-ui.js
WEB_IME ?= ../mgl-web-ime
WEB_IME_FALLBACK ?= ../mgl-xamt-app/assets/vendor/mgl-web-ime

run:
	go run ./cmd/mgl-id

tidy:
	GOPROXY=$${GOPROXY:-https://goproxy.cn,direct} go mod tidy

migrate:
	go run ./cmd/mgl-id -migrate

seed:
	go run ./cmd/mgl-id -seed

# Archive current JWKS public key, write a new RSA PEM, then restart the server.
# Requires OIDC_RSA_PRIVATE_KEY_FILE (or pass -key-out=...).
rotate-signing-key:
	go run ./cmd/mgl-id -rotate-signing-key

build:
	go build -o bin/mgl-id ./cmd/mgl-id

test:
	go test ./...

# Refresh vendored front-end from sibling checkouts (../mgl-common-ui.js, ../mgl-web-ime).
vendor-ui:
	@mkdir -p static/vendor/mgl-common-ui static/vendor/mgl-web-ime static/fonts
	@test -d "$(COMMON_UI)/src" || (echo "missing $(COMMON_UI)"; exit 1)
	cp -R "$(COMMON_UI)/src/." static/vendor/mgl-common-ui/
	cp "$(COMMON_UI)/styles/mgl-common-ui.css" static/vendor/mgl-common-ui/mgl-common-ui.css
	@if [ -f "$(WEB_IME)/dist/mgl-web-ime.js" ]; then \
		cp "$(WEB_IME)/dist/mgl-web-ime.js" static/vendor/mgl-web-ime/; \
		cp "$(WEB_IME)/dist/mgl-web-ime.css" static/vendor/mgl-web-ime/ 2>/dev/null || true; \
	elif [ -f "$(WEB_IME_FALLBACK)/mgl-web-ime.js" ]; then \
		cp "$(WEB_IME_FALLBACK)/mgl-web-ime.js" static/vendor/mgl-web-ime/; \
		cp "$(WEB_IME_FALLBACK)/mgl-web-ime.css" static/vendor/mgl-web-ime/ 2>/dev/null || true; \
	else \
		echo "missing mgl-web-ime dist; build ../mgl-web-ime or vendor via xamt"; exit 1; \
	fi
	@cp -f ../priv/static/fonts/OyunQaganTig.ttf static/fonts/ 2>/dev/null || true
	@echo "vendored mgl-common-ui + mgl-web-ime into static/vendor"
