.PHONY: test test-backend test-web build build-backend build-web dev hash-code tidy

export PATH := /usr/local/go/bin:$(PATH)

# Local invitation code is supplied at runtime and never stored in the repo.
SIGNUP_CODE ?=
SIGNUP_CODE_SALT ?= local-dev-salt

test: test-backend test-web

test-backend:
	cd backend && go test ./...

test-web:
	cd web && npm test && npm run typecheck

build: build-backend build-web

build-backend:
	cd backend && GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o bootstrap ./cmd/api

build-web:
	cd web && npm run build

tidy:
	cd backend && go mod tidy
	cd web && npm install

hash-code:
	@if [ -z "$(SIGNUP_CODE)" ]; then echo "Set SIGNUP_CODE to hash a new invitation code"; exit 1; fi
	@python3 -c "import hashlib,os; salt=os.environ.get('SIGNUP_CODE_SALT','$(SIGNUP_CODE_SALT)'); code=os.environ.get('SIGNUP_CODE','$(SIGNUP_CODE)'); print(hashlib.sha256((salt+':'+code).encode()).hexdigest())"

dev:
	@if [ -z "$(SIGNUP_CODE)" ]; then echo "Set SIGNUP_CODE for local sign-up"; exit 1; fi
	$(MAKE) hash-code SIGNUP_CODE=$(SIGNUP_CODE) > /tmp/signing-code-hash
	cd backend && LOCAL_MODE=true COOKIE_SECURE=false STORE=memory \
		PUBLIC_ORIGIN=http://localhost:5173 \
		SIGNUP_CODE_SALT=$(SIGNUP_CODE_SALT) \
		SIGNUP_CODE_HASH=$$(cat /tmp/signing-code-hash) \
		SESSION_SECRET=local-dev-session-secret-change-me \
		OTP_PEPPER=local-dev-otp-pepper \
		TOTP_KEY=local-dev-totp-key-32-bytes-pad \
		LISTEN_ADDR=:8080 \
		go run ./cmd/api
