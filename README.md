# signing.co.za — Part 1 Signing Platform

Open-source electronic signing for South African businesses, built by **Thought (Pty) Ltd**.

This repository contains the logged-in signing platform: invitation-code registration, businesses, roles, Titles, Specimens, document templates, package signing links, client signing, audit trails, and the REST API. The live service runs in AWS `af-south-1` (Cape Town).

## Licence

MIT. See [LICENSE](LICENSE).

## Layout

```
backend/     Go 1.23+ HTTP API (Lambda provided.al2023 arm64, plus a local server)
web/         React + TypeScript + Vite SPA and embed.js
infra/       AWS SAM / CloudFormation for af-south-1
scripts/     Local helpers
```

## Local development

Requirements: Go 1.23+, Node 20+, Python 3.

```bash
make tidy
# Start the API (choose your own local invitation code; only the salted hash is stored)
SIGNUP_CODE=choose-a-local-code make dev
# In another terminal
cd web && npm run dev
```

The local API keeps data in memory, prints no secrets, and uses a development hash signer. Email and WhatsApp codes are captured by the in-memory notifier for local flows.

```bash
make test
```

## Tests

- `go test ./...` covers the sign-up gate, E.164 phone normalisation, partial registration, session rotation and reuse detection, 2FA gating, name and Title checks, the last-Admin guardrail, Specimen versions, the Title Matcher, the three Company Auto-Sign states, shorten-only expiry, Clerk visibility, the view/download audit trail, soft-delete restore, and API key auth.
- `web` runs TypeScript checks, unit tests, and a production build.

## Deploy to AWS af-south-1

1. Build the Lambda binary: `make build-backend` (produces `backend/bootstrap` for `provided.al2023` / `arm64`).
2. Build the web app: `make build-web` and upload `web/dist` to the `signing-web-*` bucket.
3. Create salted hashes and secrets in your shell; do not commit them.
4. Deploy:

```bash
sam deploy --template-file infra/template.yaml --stack-name signing-live \
  --region af-south-1 --capabilities CAPABILITY_IAM \
  --parameter-overrides \
    SignupCodeSalt=... SignupCodeHash=... SessionSecret=... OTPPepper=... TOTPKey=...
```

5. Point `signing.co.za` at CloudFront and the HTTP API.
6. Replace the HTML-to-PDF function image with the Chromium renderer before production traffic.
7. Run the office USB-token bridge with credentials that can only read `signing-hash-requests` and write `signing-hash-responses`.

SES in `af-south-1` sends from `noreply@signing.co.za`. WhatsApp OTPs use Respond.io channel `590854` and template `sys_auth_copy`.

## Security notes

- Sessions use `__Host-` cookies (`HttpOnly`, `Secure`, `SameSite=Lax`). Tokens are never stored in `localStorage`.
- Refresh tokens rotate and reuse revokes the session family.
- The shared invitation code is verified server-side against a salted hash and is IP rate-limited.
- Every view and download is written to an append-only audit trail with snapshotted member names.
