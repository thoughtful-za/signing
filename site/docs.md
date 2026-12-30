# Signing.co.za API documentation

> **Our API is perfect for your AI.** You just need to [sign up](https://signing.co.za/signup), then give the rest to your AI. Why not ask how you can get this done? Check the **Get the answers now** button in the bottom right corner.

The Signing.co.za REST API lets your own systems do what people do on Signing.co.za, the signing platform for South African businesses. You can manage businesses, roles and Titles, and Specimens (saved signatures). You can create document templates and signing packages, send out short links, and follow client signing. You can also read the audit trail, which only ever has entries added to it, manage API keys, register webhooks, and add the signing widget to your own site.

- HTML docs: https://signing.co.za/docs
- Markdown (this file): https://signing.co.za/docs.md
- OpenAPI 3.1 spec: https://signing.co.za/openapi.json
- AI / agent entry point: https://signing.co.za/llms.txt
- UI toolkit: https://signing.co.za/toolkit/ui
- Whitepaper: https://signing.co.za/whitepaper
- Pricing: https://signing.co.za/pricing (signing is R0; payment collection is planned, with a 2.9% (VAT included) fee on our online card payment method)
- Source: https://github.com/thoughtful-za/signing (thoughtful-za/signing @ c3e4b32); routes from backend/internal/httpapi/server.go

## Base URLs

| Base URL | Use |
|---|---|
| https://s.thought.bz | Dedicated external REST API host for integrations (servers, scripts, other systems such as he3). Paths start with /v1, plus /health. |
| https://signing.co.za/api | The same backend, served from signing.co.za itself for the Signing.co.za web app, so its __Host- session cookies stay first-party. Paths start with /api/v1, plus /api/health. |

Example: `GET https://s.thought.bz/v1/businesses` is the same route as `GET https://signing.co.za/api/v1/businesses`. Paths below are written without the `/api` prefix.

> **Sealing status:** Today, when everyone has signed, Signing.co.za makes a new PDF on its server. The finished PDF contains the full signed agreement, the client's filled-in details, their initials and signatures, any business countersignature, and a signing record on the last page listing the SHA-256 fingerprint of the document as sent and the SAST audit trail. No certificate is applied, and the PDF is not encrypted or locked, so the file itself does not show a later change. The SHA-256 fingerprint of this PDF is written in the audit trail, which you can read with GET /v1/businesses/{id}/packages/{pid}/audit. A certificate seal that shows any later change is planned.

## Contents

- [Quickstart](#quickstart) · [Authentication](#authentication) · [Errors](#errors) · [Webhooks](#webhooks-guide) · [embed.js](#embedjs) · [Schemas](#schemas)
- [Health](#health)
- [Auth & Sessions](#auth)
- [Businesses & Members](#businesses)
- [Templates](#templates)
- [Packages & Signers](#packages)
- [Public Signing & Short Links](#signing)
- [Audit Trail](#audit)
- [API Keys](#apikeys)
- [Webhooks](#webhooks)
- [Sealing](#seal)

## Endpoint index

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/health` | Public | Service health check |
| GET | `/v1/auth/csrf` | Public | Get a CSRF token |
| POST | `/v1/auth/signup/gate` | Public | Check the invitation code |
| POST | `/v1/auth/signup` | Public | Start registration |
| POST | `/v1/auth/otp/email` | Session (browser) | Send (or resend) the email verification code |
| POST | `/v1/auth/otp/email/verify` | Session (browser) | Verify the email code |
| POST | `/v1/auth/otp/whatsapp` | Session (browser) | Send (or resend) the WhatsApp verification code |
| POST | `/v1/auth/otp/whatsapp/verify` | Session (browser) | Verify the WhatsApp code |
| POST | `/v1/auth/login` | Public | Sign in with email and password |
| POST | `/v1/auth/magic` | Public | Request an email sign-in link |
| POST | `/v1/auth/magic/consume` | Public | Exchange a sign-in link token for a session |
| POST | `/v1/auth/2fa/login` | Session (browser) | Complete sign-in with the authenticator code |
| POST | `/v1/auth/refresh` | Session (browser) | Rotate the session |
| POST | `/v1/auth/logout` | Session (browser) | Sign out this session |
| POST | `/v1/auth/logout-all` | Session (browser) | Sign out every session of this user |
| GET | `/v1/auth/me` | Session (browser) | Current user |
| GET | `/v1/auth/sessions` | Session (browser) | List active sessions |
| DELETE | `/v1/auth/sessions/{id}` | Session (browser) | Revoke one session |
| POST | `/v1/auth/2fa/setup` | Session (browser) | Start authenticator (TOTP) setup |
| POST | `/v1/auth/2fa/confirm` | Session (browser) | Confirm authenticator setup |
| POST | `/v1/auth/2fa/disable` | Session (browser) | Turn off 2FA |
| POST | `/v1/auth/password` | Session (browser) | Set or change the password |
| PATCH | `/v1/auth/profile` | Session (browser) | Update your full name |
| GET | `/v1/businesses` | API key or session | List your businesses |
| POST | `/v1/businesses` | Session (browser) | Create a business |
| GET | `/v1/businesses/{id}` | API key or session | Get a business |
| PATCH | `/v1/businesses/{id}` | API key or session | Update business settings |
| GET | `/v1/businesses/{id}/members` | API key or session | List members |
| POST | `/v1/businesses/{id}/invites` | API key or session | Invite a member |
| POST | `/v1/invites/{token}/accept` | Session (browser) | Accept an invitation |
| POST | `/v1/businesses/{id}/members/{uid}/pause` | API key or session | Pause a member |
| POST | `/v1/businesses/{id}/members/{uid}/remove` | API key or session | Remove a member |
| PATCH | `/v1/businesses/{id}/members/{uid}` | API key or session | Change a member's role or Title |
| POST | `/v1/businesses/{id}/members/{uid}/specimen/enable` | API key or session | Enable a member's Specimen |
| POST | `/v1/businesses/{id}/members/{uid}/specimen/disable` | API key or session | Disable a member's Specimen |
| POST | `/v1/businesses/{id}/specimen` | API key or session | Capture your Specimen |
| GET | `/v1/businesses/{id}/specimen/history` | API key or session | Your Specimen version history |
| POST | `/v1/businesses/{id}/specimen/swap` | API key or session | Make an earlier Specimen version active |
| GET | `/v1/businesses/{id}/specimen/copy-sources` | Session (browser) | List your other businesses to copy a Specimen from |
| POST | `/v1/businesses/{id}/specimen/copy` | Session (browser) | Copy your Specimen from another of your businesses |
| GET | `/v1/businesses/{id}/title-matcher` | API key or session | Open the Title Matcher |
| POST | `/v1/businesses/{id}/title-matcher/resolve` | API key or session | Resolve a Title mismatch |
| GET | `/v1/businesses/{id}/alerts` | API key or session | List Title alerts |
| GET | `/v1/businesses/{id}/templates` | API key or session | List templates |
| POST | `/v1/businesses/{id}/templates` | API key or session | Create a template |
| POST | `/v1/businesses/{id}/templates/helper` | API key or session | Ask the template Helper about an open template |
| POST | `/v1/businesses/{id}/templates/import` | API key or session | Convert an uploaded file to template HTML |
| POST | `/v1/businesses/{id}/pictures` | API key or session | Upload a template picture |
| GET | `/v1/businesses/{id}/pictures/{pid}` | API key or session | Read a stored template picture |
| POST | `/v1/businesses/{id}/logo` | API key or session | Upload or replace the business logo |
| DELETE | `/v1/businesses/{id}/logo` | API key or session | Remove the business logo |
| GET | `/v1/businesses/{id}/logo` | API key or session | Read the business logo |
| POST | `/v1/businesses/{id}/limit-feedback` | API key or session | Save an answer after a usage limit |
| POST | `/v1/limit-feedback` | Session (browser) | Save an answer after the businesses-per-person limit |
| POST | `/v1/businesses/{id}/templates/import/uploads` | API key or session | Start a chunked template file upload |
| PUT | `/v1/businesses/{id}/templates/import/uploads/{uploadId}/chunks/{index}` | API key or session | Upload one chunk of a template file |
| POST | `/v1/businesses/{id}/templates/import/uploads/{uploadId}/complete` | API key or session | Finish a chunked upload and convert the file |
| DELETE | `/v1/businesses/{id}/templates/import/uploads/{uploadId}` | API key or session | Cancel a chunked template file upload |
| GET | `/v1/businesses/{id}/templates/{tid}` | API key or session | Get a template |
| PUT | `/v1/businesses/{id}/templates/{tid}` | API key or session | Replace a template |
| POST | `/v1/businesses/{id}/templates/{tid}/archive` | API key or session | Archive a template |
| POST | `/v1/businesses/{id}/templates/{tid}/publish` | API key or session | Publish a template |
| POST | `/v1/businesses/{id}/templates/{tid}/unpublish` | API key or session | Unpublish a template |
| GET | `/v1/businesses/{id}/templates/{tid}/preview` | API key or session | Preview a template as PDF |
| GET | `/v1/businesses/{id}/templates/{tid}/preview-link` | API key or session | Read a template's preview link |
| POST | `/v1/businesses/{id}/templates/{tid}/preview-link` | API key or session | Create a template's preview link |
| POST | `/v1/businesses/{id}/templates/{tid}/preview-link/off` | API key or session | Turn off a template's preview link |
| DELETE | `/v1/businesses/{id}/templates/{tid}/preview-link` | API key or session | Turn off a template's preview link |
| GET | `/v1/businesses/{id}/packages` | API key or session | List packages |
| POST | `/v1/businesses/{id}/packages` | API key or session | Create a draft package |
| PATCH | `/v1/businesses/{id}/packages/{pid}/fields` | API key or session | Fill and lock blocks on a draft package |
| GET | `/v1/businesses/{id}/packages/{pid}` | API key or session | Get a package |
| POST | `/v1/businesses/{id}/packages/{pid}/send` | API key or session | Send a package (creates the short link) |
| GET | `/v1/businesses/{id}/packages/{pid}/duplicate` | API key or session | See what duplicating a package would involve |
| POST | `/v1/businesses/{id}/packages/{pid}/duplicate` | API key or session | Duplicate a package for a different client (creates a draft) |
| GET | `/v1/businesses/{id}/packages/{pid}/duplicate-check` | API key or session | Show the check step of a duplicate |
| POST | `/v1/businesses/{id}/packages/{pid}/duplicate-check` | API key or session | Check and confirm a duplicate before it can be sent |
| POST | `/v1/businesses/{id}/packages/{pid}/countersign` | API key or session | Countersign for the business |
| POST | `/v1/businesses/{id}/packages/{pid}/decline` | API key or session | Decline a package |
| GET | `/v1/businesses/{id}/packages/{pid}/pdf` | API key or session | Download the PDF |
| POST | `/v1/businesses/{id}/packages/{pid}/delete` | API key or session | Move an unsigned package to trash (soft delete) |
| GET | `/v1/signed-documents` | Session (browser) | List documents the signed-in person has signed |
| GET | `/v1/signed-documents/{biz}/{pid}` | Session (browser) | Get one signed document from that history |
| GET | `/v1/signed-documents/{biz}/{pid}/pdf` | Session (browser) | Download the finished signed PDF from that history |
| GET | `/v1/signed-documents/{biz}/{pid}/documents` | Session (browser) | List agreements in a signed document history item |
| GET | `/v1/signed-documents/{biz}/{pid}/documents/{n}/pdf` | Session (browser) | Download one agreement PDF from signed document history |
| POST | `/v1/businesses/{id}/packages/{pid}/restore` | API key or session | Restore a package from trash |
| GET | `/v1/businesses/{id}/trash` | API key or session | List trashed packages |
| GET | `/v1/sign/{code}` | Public | Open a signing link |
| POST | `/v1/sign/{code}/consent` | Public | Record consent to sign electronically |
| POST | `/v1/sign/{code}/fields` | Public | Fill a field |
| POST | `/v1/sign/{code}/marks` | Public | Apply initials or a signature to one box |
| POST | `/v1/sign/{code}/marks/all` | Public | Apply the first initials/signature to all remaining boxes |
| POST | `/v1/sign/{code}/complete` | Public | Finish signing |
| GET | `/v1/sign/{code}/preview` | Public | Link preview text |
| GET | `/v1/template-previews/{token}` | Public | Read a shared template preview |
| GET | `/v1/businesses/{id}/packages/{pid}/audit` | API key or session | Read a package's audit trail |
| GET | `/v1/businesses/{id}/apikeys` | Session (browser) | List API keys |
| POST | `/v1/businesses/{id}/apikeys` | Session (browser) | Create an API key |
| POST | `/v1/businesses/{id}/apikeys/{kid}/revoke` | Session (browser) | Deactivate an API key |
| POST | `/v1/businesses/{id}/apikeys/{kid}/reactivate` | Session (browser) | Turn a deactivated API key back on |
| DELETE | `/v1/businesses/{id}/apikeys/{kid}` | Session (browser) | Delete an API key for good |
| PATCH | `/v1/businesses/{id}/apikeys/{kid}` | Session (browser) | Rename an API key |
| GET | `/v1/businesses/{id}/webhooks` | API key or session | List webhook endpoints |
| POST | `/v1/businesses/{id}/webhooks` | API key or session | Register a webhook endpoint |
| POST | `/v1/seal/hash` | Public | Sign a SHA-256 digest |

## Quickstart

1. **Create an API key.** An Admin creates a key in the Signing.co.za web app, or calls POST /v1/businesses/{id}/apikeys from a signed-in Admin session. Store the returned secret (sk_…) securely; it is shown only once.
2. **Find or create a template.** GET /v1/businesses/{id}/templates lists templates; POST /v1/businesses/{id}/templates creates one (Manager or Admin).
3. **Create a signing package.** POST /v1/businesses/{id}/packages with the template IDs and any pre-filled, locked fields. The response includes the draft package and the Business Auto-Sign result. While the package is still a draft, PATCH /v1/businesses/{id}/packages/{pid}/fields can fill and lock blocks. Send `fields` as a map of block id to `{ "value": "...", "locked": true }`. Only people who can manage the package may do this. It is refused after the package is sent. A client cannot set or clear a lock. Locking an empty required block is refused. If a client block is not marked Safe for Auto-Sign, automatic signing still happens when staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically. The call recomputes Auto-Sign and returns the package and autoSign result. API packages created with locked fields keep the existing behaviour.
4. **Send it and get the short link.** POST /v1/businesses/{id}/packages/{pid}/send returns the link, e.g. https://signing.co.za/s/Qm7xK2pL9vTa. Share it with the signer, or open it inside your site with embed.js.
5. **Track completion.** Webhook delivery is not active yet (see Webhooks), so poll GET /v1/businesses/{id}/packages/{pid} until status is signed (or pending_review when a business countersignature is needed).
6. **Download the signed PDF and audit log.** GET /v1/businesses/{id}/packages/{pid}/pdf returns the sealed PDF, and GET /v1/businesses/{id}/packages/{pid}/audit returns the hash-chained audit trail.

```bash
# 1. (Key already created by an Admin; export it)
export SIGNING_API_KEY='sk_...'
BIZ=BUSINESS_ID

# 2. List templates and pick an id
curl "https://s.thought.bz/v1/businesses/$BIZ/templates" \
  -H "Authorization: Bearer $SIGNING_API_KEY"

# 3. Create a draft package
curl -X POST "https://s.thought.bz/v1/businesses/$BIZ/packages" \
  -H "Authorization: Bearer $SIGNING_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"Employment Contract: Sipho Dlamini","templateIds":["TEMPLATE_ID"],"clientName":"Sipho Dlamini","fields":{"emp_name":{"value":"Sipho Dlamini","locked":true}}}'

# 4. Send it -> {"package": {...}, "link": "https://signing.co.za/s/Qm7xK2pL9vTa"}
curl -X POST "https://s.thought.bz/v1/businesses/$BIZ/packages/PACKAGE_ID/send" \
  -H "Authorization: Bearer $SIGNING_API_KEY"

# 5. Poll until status is "signed"
curl "https://s.thought.bz/v1/businesses/$BIZ/packages/PACKAGE_ID" \
  -H "Authorization: Bearer $SIGNING_API_KEY"

# 6. Download the sealed PDF and read the audit trail
curl "https://s.thought.bz/v1/businesses/$BIZ/packages/PACKAGE_ID/pdf" \
  -H "Authorization: Bearer $SIGNING_API_KEY" -o signed.pdf
curl "https://s.thought.bz/v1/businesses/$BIZ/packages/PACKAGE_ID/audit" \
  -H "Authorization: Bearer $SIGNING_API_KEY"

```

## Authentication

### API keys (recommended for integrations)

Send the key in the `Authorization` header:

```http
Authorization: Bearer sk_YOUR_API_KEY
```

- Keys are created by a business Admin (`POST /v1/businesses/{id}/apikeys`). The secret starts with `sk_` and is shown once.
- A key is scoped to one business. Using it on another business returns 403 `this API key is scoped to another business`.
- `GET /v1/businesses` with an API key returns only that key's own business.
- API keys cannot use personal account or session routes, such as `/v1/auth/me`, sessions, logout, 2FA setup, profile, the email and WhatsApp code routes, creating a business, accepting an invite, or managing API keys. Those return 403 with code `session_required`.
- A key acts as the Admin who created it, with the **role** and **Title** stored on the key (default role: Clerk). Role and Title rules (template visibility, who may send, etc.) apply to the key exactly as to a member.
- `scopes` is stored on the key but is not enforced in the current release.
- There is no `X-API-Key` header; only `Authorization: Bearer`.
- Requests carrying an `Authorization` header skip the CSRF check.

### Browser sessions (web app)

The Signing.co.za web app signs in with `__Host-` cookies (`__Host-signing-access`, `__Host-signing-refresh`, `__Host-signing-csrf`; HttpOnly except CSRF, Secure, SameSite=Lax). Access lasts 15 minutes and is renewed with `POST /v1/auth/refresh`. Session tokens are not returned in JSON and are never stored in localStorage.

Every request that changes data (POST, PUT, PATCH, DELETE) and does not carry an Authorization header must send `X-CSRF-Token` equal to the CSRF cookie, except public signing routes under `/v1/sign/`. Get a token from `GET /v1/auth/csrf`. Cross-origin browser calls are only allowed from https://signing.co.za (CORS), so integrations should call https://s.thought.bz from a server with an API key. s.thought.bz is a different site from Signing.co.za, so browsers do not send the SameSite=Lax session cookies there; use API keys for server-to-server calls.

### Public routes

`GET /health`, the sign-up/sign-in routes, the public signing routes `/v1/sign/{code}...` (the short code is the secret; an optional PIN adds protection) and `POST /v1/seal/hash` need no credentials.

## Errors

Errors are JSON: `{"error": "message"}`.

| Status | Meaning |
|---|---|
| `200` | Success. |
| `400` | Invalid request or a business rule failed; the error field explains why. |
| `401` | Not signed in, or the API key is invalid or revoked ("sign in to continue"). |
| `403` | CSRF check failed, verification/2FA pending, role not allowed, or the API key is scoped to another business. |
| `404` | Resource not found (or not visible). |
| `429` | Rate limit exceeded. This includes public signing and seal endpoints (per IP per minute), API key traffic (200 calls a minute per business, with Retry-After), and verification codes or sign-in links (5 an hour). |
| `500` | Unexpected server error. |

Request bodies are JSON and limited to 1 MiB.

Short links always use the form `https://signing.co.za/s/<code>` with a 12-character base62 code. A signing link lasts 1 to 90 days. A template can follow the business setting, or have its own number of days up to 90. A package can set its own number of days. The package setting wins, then the template setting, then the business setting.

<a id="health"></a>

## Health

### GET /health

**Service health check** · Auth: Public

Returns {"status":"ok"} when the API is reachable. Use https://s.thought.bz/health or https://signing.co.za/api/health.

Example request:

```bash
curl -X GET 'https://s.thought.bz/health'
```

Example response:

```json
{
  "status": "ok"
}
```

| Status | Meaning |
|---|---|
| `200` | API is up |

<a id="auth"></a>

## Auth & Sessions

### GET /v1/auth/csrf

**Get a CSRF token** · Auth: Public

Sets the __Host-signing-csrf cookie and returns the same token. Browser session clients send it back as the X-CSRF-Token header on POST, PUT, PATCH and DELETE requests.

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/auth/csrf'
```

Example response:

```json
{
  "csrf": "3c9e1b…"
}
```

| Status | Meaning |
|---|---|
| `200` | Token issued |

> Not needed for API-key requests.

### POST /v1/auth/signup/gate

**Check the invitation code** · Auth: Public

Registration is invitation-only. Verifies the shared invitation code server-side against a salted hash. Rate-limited per IP.

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `code` | string | The shared invitation code. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/signup/gate' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"code": "your-invitation-code"}'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Code accepted |
| `403` | Wrong code, or too many attempts from this IP |

### POST /v1/auth/signup

**Start registration** · Auth: Public

Creates the account, sends a 6-digit email code and a 6-digit WhatsApp code, and starts a session (cookies).

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `fullName` | string | At least two words, letters and spaces/hyphens/apostrophes/periods, max 80 characters. |
| `email` | string | Email address. |
| `countryCode` | string | Dialling code, e.g. "+27" (defaults to +27). |
| `localNumber` | string | Local number; a leading 0 is stripped. Stored as E.164. |
| `password` | string | Optional; if set, at least 10 characters. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/signup' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  },
  "pending2fa": false,
  "needsVerification": false,
  "csrf": "3c9e1b…"
}
```

| Status | Meaning |
|---|---|
| `200` | Account created, session started |
| `400` | Validation failed |

> Both email and WhatsApp must be verified before the dashboard and business routes open.

### POST /v1/auth/otp/email

**Send (or resend) the email verification code** · Auth: Session (browser)

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/otp/email' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Code sent |
| `400` | Could not send |
| `401` | Not signed in |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |
| `429` | Too many verification codes or sign-in links this hour (code `auth_send_limit`). The error says when you can try again. |

### POST /v1/auth/otp/email/verify

**Verify the email code** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `code` | string | 6-digit code. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/otp/email/verify' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Email verified |
| `400` | Wrong or expired code (codes last 5 minutes, max 5 tries) |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/otp/whatsapp

**Send (or resend) the WhatsApp verification code** · Auth: Session (browser)

Optionally updates the phone number first.

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `countryCode` | string | Optional dialling code. |
| `localNumber` | string | Optional new local number. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/otp/whatsapp' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Code sent |
| `400` | Invalid phone number |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |
| `429` | Too many verification codes or sign-in links this hour (code `auth_send_limit`). The error says when you can try again. |

### POST /v1/auth/otp/whatsapp/verify

**Verify the WhatsApp code** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `code` | string | 6-digit code. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/otp/whatsapp/verify' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Phone verified |
| `400` | Wrong or expired code |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/login

**Sign in with email and password** · Auth: Public

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `email` | string |  |
| `password` | string |  |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/login' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"email": "thandi@example.co.za", "password": "your-password"}'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  },
  "pending2fa": false,
  "needsVerification": false,
  "csrf": "3c9e1b…"
}
```

| Status | Meaning |
|---|---|
| `200` | Signed in; if the account has 2FA, pending2fa is true until /v1/auth/2fa/login succeeds |
| `401` | Wrong email or password |

### POST /v1/auth/magic

**Request an email sign-in link** · Auth: Public

Always answers ok when the request is accepted. If the email belongs to an account, a one-time link that expires in 5 minutes is emailed. The response does not say whether an account exists. At most 5 codes or links an hour.

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `email` | string |  |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/magic' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Request accepted |
| `429` | Too many verification codes or sign-in links this hour (code `auth_send_limit`). The same answer is used whether or not the email has an account. |

### POST /v1/auth/magic/consume

**Exchange a sign-in link token for a session** · Auth: Public

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `token` | string | Token from the emailed link. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/magic/consume' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  },
  "pending2fa": false,
  "needsVerification": false,
  "csrf": "3c9e1b…"
}
```

| Status | Meaning |
|---|---|
| `200` | Session started |
| `400` | Token used or expired |

### POST /v1/auth/2fa/login

**Complete sign-in with the authenticator code** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `code` | string | 6-digit TOTP code. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/2fa/login' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  }
}
```

| Status | Meaning |
|---|---|
| `200` | 2FA completed |
| `400` | Wrong code |
| `401` | Not signed in |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/refresh

**Rotate the session** · Auth: Session (browser)

Uses the __Host-signing-refresh cookie. Refresh tokens rotate; reusing an old refresh token revokes the whole session family.

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/refresh' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "csrf": "3c9e1b…"
}
```

| Status | Meaning |
|---|---|
| `200` | New cookies and CSRF token |
| `401` | Refresh token invalid or reused |

### POST /v1/auth/logout

**Sign out this session** · Auth: Session (browser)

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/logout' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Signed out; cookies cleared |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/logout-all

**Sign out every session of this user** · Auth: Session (browser)

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/logout-all' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | All sessions revoked |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### GET /v1/auth/me

**Current user** · Auth: Session (browser)

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/auth/me' \
  -b cookies.txt -c cookies.txt
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  },
  "pending2fa": false,
  "needsVerification": false,
  "memberships": [
    {
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "userId": "7f3a…",
      "name": "Thandi Mokoena",
      "title": "Administrator",
      "role": "Admin",
      "status": "active",
      "specimenEnabled": true,
      "joinedAt": "2026-12-20T10:00:00Z",
      "updatedAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Current user and memberships |
| `401` | Not signed in |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### GET /v1/auth/sessions

**List active sessions** · Auth: Session (browser)

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/auth/sessions' \
  -b cookies.txt -c cookies.txt
```

Example response:

```json
{
  "sessions": [
    {
      "id": "s1…",
      "userId": "7f3a…",
      "familyId": "f1…",
      "deviceLabel": "Chrome on macOS",
      "ip": "196.x.x.x",
      "userAgent": "Mozilla/5.0 …",
      "pending2fa": false,
      "revoked": false,
      "accessExpires": "2026-12-20T10:25:00Z",
      "lastActive": "2026-12-20T10:10:00Z",
      "createdAt": "2026-12-20T09:00:00Z",
      "deviceName": "Chrome on macOS",
      "deviceKind": "computer",
      "deviceKindLabel": "Computer browser",
      "current": true
    }
  ],
  "currentSessionId": "s1…",
  "groups": [
    {
      "key": "s1…",
      "deviceName": "Chrome on macOS",
      "deviceKind": "computer",
      "deviceKindLabel": "Computer browser",
      "current": true,
      "lastActive": "2026-12-20T10:10:00Z",
      "signInCount": 1,
      "matchedBy": "single",
      "signIns": [
        {
          "id": "s1…",
          "createdAt": "2026-12-20T09:00:00Z",
          "lastActive": "2026-12-20T10:10:00Z",
          "current": true
        }
      ]
    }
  ]
}
```

Each session also has deviceName (for example Chrome on Windows, or Browser on Windows when an older stored user agent was cut off before the browser name), deviceKind (computer, mobile, tablet, app or unknown), deviceKindLabel and current. groups lists the devices shown on Active sessions, most recently active first. Sign-ins from the same browser are grouped by the browser's device id; older sign-ins without one are grouped when the system, device kind and IP match and the browser names do not conflict. matchedBy is device, browser or single. The browser sends its device id in the signing_device cookie, and a completed sign-in ends that browser's earlier sessions.

| Status | Meaning |
|---|---|
| `200` | Sessions |
| `401` | Not signed in |
| `403` | Verification or 2FA still pending, or an API key was used (code `session_required`) |

### DELETE /v1/auth/sessions/{id}

**Revoke one session** · Auth: Session (browser)

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Session ID. |

Example request:

```bash
curl -X DELETE 'https://s.thought.bz/v1/auth/sessions/BUSINESS_ID' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Revoked |
| `404` | Session not found or belongs to another user |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/2fa/setup

**Start authenticator (TOTP) setup** · Auth: Session (browser)

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/2fa/setup' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "secret": "JBSWY3DPEHPK3PXP",
  "otpauth": "otpauth://totp/signing.co.za:thandi@example.co.za?secret=…"
}
```

| Status | Meaning |
|---|---|
| `200` | Secret and otpauth URL for the authenticator app |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/2fa/confirm

**Confirm authenticator setup** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `code` | string | 6-digit TOTP code. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/2fa/confirm' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "recoveryCodes": [
    "…",
    "…"
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | 2FA enabled; recovery codes returned once |
| `400` | Wrong code |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/2fa/disable

**Turn off 2FA** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `code` | string | 6-digit TOTP code. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/2fa/disable' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | 2FA disabled |
| `400` | Wrong code |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/auth/password

**Set or change the password** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `password` | string | At least 10 characters. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/auth/password' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Password saved |
| `400` | Too short |

### GET /v1/signed-documents

**List documents the signed-in person has signed** · Auth: Session (browser)

Returns every document this person signed with a verified email or phone on the account, across all businesses, including documents signed before the account was created. Matching never uses an unverified identity. A package with several clients shows only what this signer was part of. Signed copies stay available even if an older Trash flag is still stored. API keys cannot use this route.

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/signed-documents' \
  -b cookies.txt -c cookies.txt
```

| Status | Meaning |
|---|---|
| `200` | List of signed documents |
| `401` | Not signed in |
| `403` | Email and WhatsApp are not both verified, or an API key was used |

### GET /v1/signed-documents/{biz}/{pid}

**Get one signed document from that history** · Auth: Session (browser)

Returns 404 if this person did not sign the package.

### GET /v1/signed-documents/{biz}/{pid}/pdf

**Download the finished signed PDF from that history** · Auth: Session (browser)

Returns the finished signed PDF when it is ready. While the business has not signed yet, this returns the waiting copy.

### GET /v1/signed-documents/{biz}/{pid}/documents

**List agreements in a signed document history item** · Auth: Session (browser)

### GET /v1/signed-documents/{biz}/{pid}/documents/{n}/pdf

**Download one agreement PDF from signed document history** · Auth: Session (browser)

`n` is 1-based. Only agreements this signer was part of are returned.

### PATCH /v1/auth/profile

**Update your full name** · Auth: Session (browser)

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `fullName` | string | Validated like registration. |

Example request:

```bash
curl -X PATCH 'https://s.thought.bz/v1/auth/profile' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "user": {
    "id": "7f3a…",
    "fullName": "Thandi Mokoena",
    "email": "thandi@example.co.za",
    "phone": "+27821234567",
    "emailVerified": true,
    "phoneVerified": true,
    "totpEnabled": true
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Saved |
| `400` | Validation failed |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

<a id="businesses"></a>

## Businesses & Members

### GET /v1/businesses

**List your businesses** · Auth: API key or session

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "businesses": [
    {
      "id": "b1c2d3e4f5a6b7c8d9e0",
      "name": "Example Trading (Pty) Ltd",
      "regNumber": "2019/123456/07",
      "vatNumber": "",
      "address": "12 Main Road, Cape Town",
      "contactEmail": "office@example.co.za",
      "contactPhone": "+27211234567",
      "website": "https://example.co.za",
      "logoKey": "",
      "brandColor": "#017D47",
      "defaultExpiryDays": 30,
      "timezone": "Africa/Johannesburg",
      "reminderDays": 0,
      "redirectUrl": "",
      "retentionMonths": 12,
      "require2faAll": false,
      "createdBy": "7f3a…",
      "createdAt": "2026-12-20T10:00:00Z",
      "updatedAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Businesses the user belongs to. With an API key, only that key's own business |
| `401` | Not signed in / invalid API key |

### POST /v1/businesses

**Create a business** · Auth: Session (browser)

The creator becomes the first Admin. Requires a fully verified account with 2FA enabled. One person can belong to at most 10 businesses. If that limit is reached, the error names the limit (code `business_limit`).

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `Name` | string | Required. Business name. |
| `RegNumber` | string | Company registration number. |
| `VATNumber` | string | VAT number. |
| `Address` | string |  |
| `ContactEmail` | string |  |
| `ContactPhone` | string |  |
| `Website` | string |  |
| `BrandColor` | string | Hex colour; defaults to #017D47. |
| `Title` | string | Your Title in this business; defaults to "Administrator". |
| `DefaultExpiryDays` | integer | Signing-link expiry, 1–90 days; defaults to 30. |
| `RetentionMonths` | integer | Defaults to 12. |

This input struct has no JSON tags, so the canonical keys are the capitalised Go field names. Decoding is case-insensitive, so name, regNumber, defaultExpiryDays etc. are also accepted.

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"name": "Example Trading (Pty) Ltd", "regNumber": "2019/123456/07", "title": "Administrator", "defaultExpiryDays": 30}'
```

Example response:

```json
{
  "business": {
    "id": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Example Trading (Pty) Ltd",
    "regNumber": "2019/123456/07",
    "vatNumber": "",
    "address": "12 Main Road, Cape Town",
    "contactEmail": "office@example.co.za",
    "contactPhone": "+27211234567",
    "website": "https://example.co.za",
    "logoKey": "",
    "brandColor": "#017D47",
    "defaultExpiryDays": 30,
    "timezone": "Africa/Johannesburg",
    "reminderDays": 0,
    "redirectUrl": "",
    "retentionMonths": 12,
    "require2faAll": false,
    "createdBy": "7f3a…",
    "createdAt": "2026-12-20T10:00:00Z",
    "updatedAt": "2026-12-20T10:00:00Z"
  },
  "member": {
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "userId": "7f3a…",
    "name": "Thandi Mokoena",
    "title": "Administrator",
    "role": "Admin",
    "status": "active",
    "specimenEnabled": true,
    "joinedAt": "2026-12-20T10:00:00Z",
    "updatedAt": "2026-12-20T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Created |
| `400` | Validation failed, verification/2FA missing, or the businesses-per-person limit is reached (code `business_limit`) |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### GET /v1/businesses/{id}

**Get a business** · Auth: API key or session

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "business": {
    "id": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Example Trading (Pty) Ltd",
    "regNumber": "2019/123456/07",
    "vatNumber": "",
    "address": "12 Main Road, Cape Town",
    "contactEmail": "office@example.co.za",
    "contactPhone": "+27211234567",
    "website": "https://example.co.za",
    "logoKey": "",
    "brandColor": "#017D47",
    "defaultExpiryDays": 30,
    "timezone": "Africa/Johannesburg",
    "reminderDays": 0,
    "redirectUrl": "",
    "retentionMonths": 12,
    "require2faAll": false,
    "createdBy": "7f3a…",
    "createdAt": "2026-12-20T10:00:00Z",
    "updatedAt": "2026-12-20T10:00:00Z"
  },
  "member": {
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "userId": "7f3a…",
    "name": "Thandi Mokoena",
    "title": "Administrator",
    "role": "Admin",
    "status": "active",
    "specimenEnabled": true,
    "joinedAt": "2026-12-20T10:00:00Z",
    "updatedAt": "2026-12-20T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Business and your membership |
| `403` | Not a member, membership inactive, 2FA required, or key scoped to another business |

### PATCH /v1/businesses/{id}

**Update business settings** · Auth: API key or session

Admin only. Send the full settings object: empty text fields (regNumber, vatNumber, address, contactEmail, contactPhone, website, redirectUrl) overwrite the stored values.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `name` | string | Changed only when non-empty. |
| `regNumber` | string |  |
| `vatNumber` | string |  |
| `address` | string |  |
| `contactEmail` | string |  |
| `contactPhone` | string |  |
| `website` | string |  |
| `brandColor` | string | Changed only when non-empty. |
| `defaultExpiryDays` | integer | 1–90; changed only when non-zero. |
| `retentionMonths` | integer | Changed only when non-zero. |
| `require2faAll` | boolean |  |
| `redirectUrl` | string |  |
| `reminderDays` | integer |  |

Example request:

```bash
curl -X PATCH 'https://s.thought.bz/v1/businesses/BUSINESS_ID' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "business": {
    "id": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Example Trading (Pty) Ltd",
    "regNumber": "2019/123456/07",
    "vatNumber": "",
    "address": "12 Main Road, Cape Town",
    "contactEmail": "office@example.co.za",
    "contactPhone": "+27211234567",
    "website": "https://example.co.za",
    "logoKey": "",
    "brandColor": "#017D47",
    "defaultExpiryDays": 30,
    "timezone": "Africa/Johannesburg",
    "reminderDays": 0,
    "redirectUrl": "",
    "retentionMonths": 12,
    "require2faAll": false,
    "createdBy": "7f3a…",
    "createdAt": "2026-12-20T10:00:00Z",
    "updatedAt": "2026-12-20T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Saved |
| `400` | Not an Admin or expiry out of range |

### GET /v1/businesses/{id}/members

**List members** · Auth: API key or session

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/members' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "members": [
    {
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "userId": "7f3a…",
      "name": "Thandi Mokoena",
      "title": "Administrator",
      "role": "Admin",
      "status": "active",
      "specimenEnabled": true,
      "twoFactorEnabled": true,
      "joinedAt": "2026-12-20T10:00:00Z",
      "updatedAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Members |

### POST /v1/businesses/{id}/invites

**Invite a member** · Auth: API key or session

Admin only. Emails an invitation link https://signing.co.za/invite/<token> that expires after 14 days. A business can have at most 100 members, counting pending invitations. If that limit is reached, the error names the limit (code `member_limit`).

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `email` | string | Required, valid email. |
| `name` | string | Optional full name. |
| `title` | string | Optional Title, 2–60 characters. |
| `role` | string | Admin, Manager, Filer or Clerk. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/invites' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"email": "lerato@example.co.za", "name": "Lerato Nkosi", "title": "HR Manager", "role": "Manager"}'
```

Example response:

```json
{
  "invite": {
    "id": "1a2b3c4d5e6f7081",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "email": "lerato@example.co.za",
    "name": "Lerato Nkosi",
    "title": "HR Manager",
    "role": "Manager",
    "invitedBy": "7f3a…",
    "accepted": false,
    "expiresAt": "2027-01-03T10:00:00Z",
    "createdAt": "2026-12-20T10:00:00Z"
  },
  "token": "9f8e…"
}
```

| Status | Meaning |
|---|---|
| `200` | Invitation created and emailed |
| `400` | Not an Admin, validation failed, or the member limit is reached (code `member_limit`) |

### POST /v1/invites/{token}/accept

**Accept an invitation** · Auth: Session (browser)

The signed-in user's email must match the invited email, and the WhatsApp number must be verified. Roles that need 2FA require it to be enabled first.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `token` | string | Invitation token from the invite link. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `title` | string | Ignored. The job title set by the Admin on the invitation is always kept. If the invitation has no title, the person joins without a job title and an Admin sets it later. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/invites/INVITE_TOKEN/accept' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "member": {
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "userId": "7f3a…",
    "name": "Thandi Mokoena",
    "title": "Administrator",
    "role": "Admin",
    "status": "active",
    "specimenEnabled": true,
    "joinedAt": "2026-12-20T10:00:00Z",
    "updatedAt": "2026-12-20T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Joined |
| `400` | Invalid/expired invite, wrong email, or verification missing |
| `401` | Not signed in |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/businesses/{id}/members/{uid}/pause

**Pause a member** · Auth: API key or session

Admin only. You cannot pause yourself. The last active Admin cannot be paused.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uid` | string | User ID of the target member. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/members/USER_ID/pause' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Paused |
| `400` | Not allowed or last-Admin guardrail |
| `404` | Member not found |

### POST /v1/businesses/{id}/members/{uid}/remove

**Remove a member** · Auth: API key or session

Admin only. The last active Admin cannot be removed.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uid` | string | User ID of the target member. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/members/USER_ID/remove' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Removed |
| `400` | Not allowed or last-Admin guardrail |
| `404` | Member not found |

### PATCH /v1/businesses/{id}/members/{uid}

**Change a member's role or Title** · Auth: API key or session

Role changes are Admin only. A role change through an API key needs both the role stored on the key and the current role of the person who owns the key to be Admin. Changing a job title is also Admin only: only an Admin, in the web app or through an API key owned by an Admin, can change any member's Title, including their own. A non-Admin who tries gets `403` with "only an Admin can change a job title".

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uid` | string | User ID of the target member. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `role` | string | Optional: Admin, Manager, Filer or Clerk. |
| `title` | string | Optional Title, 2 to 60 characters: letters, spaces and `- / & . , ( )`. |

Example request:

```bash
curl -X PATCH 'https://s.thought.bz/v1/businesses/BUSINESS_ID/members/USER_ID' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Saved |
| `400` | Not allowed, invalid role/Title, last-Admin guardrail, member lacks required 2FA, or the member was removed and the request changes a role |
| `403` | Not an Admin and the request changes a role or a Title, including a role change through an API key whose role or owner is not Admin |
| `404` | Member not found |

### POST /v1/businesses/{id}/members/{uid}/specimen/enable

**Enable a member's Specimen** · Auth: API key or session

Admin only. The member must have 2FA enabled and a valid Title.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uid` | string | User ID of the target member. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/members/USER_ID/specimen/enable' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Enabled |
| `400` | Not an Admin, member lacks 2FA or Title |
| `404` | Member not found |

### POST /v1/businesses/{id}/members/{uid}/specimen/disable

**Disable a member's Specimen** · Auth: API key or session

Admin only.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uid` | string | User ID of the target member. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/members/USER_ID/specimen/disable' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Disabled |
| `400` | Not an Admin |
| `404` | Member not found |

### POST /v1/businesses/{id}/specimen

**Capture your Specimen** · Auth: API key or session

Saves a new version of your own signature and initials Specimen. Any active member can save, whether or not their Specimen is enabled and whether or not they have 2FA. A saved Specimen is not used on documents until an Admin enables it. A business Specimen must be drawn or uploaded, and typed styles are rejected.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `method` | string | "draw" or "upload". |
| `signaturePng` | string | Signature image (PNG data). |
| `initialsPng` | string | Initials image (PNG data). |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/specimen' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "specimen": {
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "userId": "7f3a…",
    "enabled": true,
    "activeVersion": 2,
    "signatureKey": "specimens/b1c2…/7f3a…/sig-20261220100000",
    "initialsKey": "specimens/b1c2…/7f3a…/ini-20261220100000",
    "updatedAt": "2026-12-20T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | New version saved |
| `400` | Typed method, or a missing, blank or invalid image |

### GET /v1/businesses/{id}/specimen/history

**Your Specimen version history** · Auth: API key or session

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/specimen/history' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "versions": [
    {
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "userId": "7f3a…",
      "version": 2,
      "signatureKey": "specimens/…",
      "initialsKey": "specimens/…",
      "actorId": "7f3a…",
      "actorName": "Thandi Mokoena",
      "action": "capture",
      "createdAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Versions. Each row can include `restoredVersion` when the action is `swap`. Older rows from before this fix can share a version number. |

### POST /v1/businesses/{id}/specimen/swap

**Make an earlier Specimen version active** · Auth: API key or session

Makes an earlier version of your own Specimen the one in use again. Any active member can do this, whether or not their Specimen is enabled and whether or not they have 2FA. It is not used on documents until an Admin enables the Specimen.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `version` | integer | Version number to activate. |
| `createdAt` | string | Optional. The `createdAt` of the history row to activate. Needed only when older history has more than one row with the same version number and those rows hold different images. |

Swapping back does not reuse the old number. It adds a new version, numbered one more than the highest number ever used, with action `swap` and `restoredVersion` set to the version that was restored. If the number matches more than one older row with different images and `createdAt` is not sent, the request is refused with `400` so the wrong image is not activated.

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/specimen/swap' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "specimen": {
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "userId": "7f3a…",
    "enabled": true,
    "activeVersion": 2,
    "signatureKey": "specimens/b1c2…/7f3a…/sig-20261220100000",
    "initialsKey": "specimens/b1c2…/7f3a…/ini-20261220100000",
    "updatedAt": "2026-12-20T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Active version changed |
| `400` | Not allowed or unknown version |

### GET /v1/businesses/{id}/specimen/copy-sources

**List your other businesses to copy a Specimen from** · Auth: Session (browser)

Lists your other businesses that have a saved signature or initials you can copy into this business. Browser sessions only. Only businesses where you are an active member, and which you can open under the usual 2FA rule, are listed. Older initials that are only a copy of the signature are not offered. The list is newest first.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Query parameters:

| Name | Type | Description |
|---|---|---|
| `part` | string | `signature` or `initials`. |

Example request:

```bash
curl -X GET 'https://signing.co.za/api/v1/businesses/BUSINESS_ID/specimen/copy-sources?part=signature' \
  -b cookies.txt -c cookies.txt
```

Example response:

```json
{
  "part": "signature",
  "sources": [
    {
      "businessId": "c3d4e5f6a7b8c9d0e1f2",
      "businessName": "Second Business",
      "png": "data:image/png;base64,iVBORw0KGgo...",
      "savedAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | List of businesses to copy from, empty when there is none |
| `400` | `part` is not `signature` or `initials` |
| `401` | Not signed in |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |

### POST /v1/businesses/{id}/specimen/copy

**Copy your Specimen from another of your businesses** · Auth: Session (browser)

Copies your own saved signature or initials from one of your other businesses into this business. It is saved like a normal save of that part: it adds a new version and keeps the other image as it is. It never enables the Specimen. The image is stored again inside this business, and the version history does not name the business it came from. Browser sessions only.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `part` | string | `signature` or `initials`. |
| `sourceBusinessId` | string | One of your other businesses, from the copy-sources list. |

Example request:

```bash
curl -X POST 'https://signing.co.za/api/v1/businesses/BUSINESS_ID/specimen/copy' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"part":"signature","sourceBusinessId":"SOURCE_BUSINESS_ID"}'
```

Example response:

```json
{
  "specimen": {
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "userId": "7f3a…",
    "enabled": true,
    "activeVersion": 3,
    "signatureKey": "specimens/b1c2…/7f3a…/sig-20261225120000",
    "initialsKey": "specimens/b1c2…/7f3a…/ini-20261220100000",
    "updatedAt": "2026-12-25T12:00:00Z"
  },
  "part": "signature"
}
```

| Status | Meaning |
|---|---|
| `200` | Copied and saved as a new version |
| `400` | Invalid request, or `part` is not `signature` or `initials` |
| `401` | Not signed in |
| `403` | API key used; this route needs a signed-in browser session (code `session_required`) |
| `404` | That business has no saved signature or initials you can copy, or you can no longer open it (code `copy_source_unavailable`) |
| `409` | The Specimen changed at the same moment; try again (code `specimen_conflict`) |

### GET /v1/businesses/{id}/title-matcher

**Open the Title Matcher** · Auth: API key or session

Admin only.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/title-matcher' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "people": [
    {
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "userId": "7f3a…",
      "name": "Thandi Mokoena",
      "title": "Administrator",
      "role": "Admin",
      "status": "active",
      "specimenEnabled": true,
      "joinedAt": "2026-12-20T10:00:00Z",
      "updatedAt": "2026-12-20T10:00:00Z"
    }
  ],
  "templates": [
    {
      "id": "a1b2c3d4e5f60718",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "name": "Employment Contract",
      "kind": "html",
      "headerHtml": "",
      "bodyHtml": "<h1>Employment Contract</h1><p>…</p>",
      "footerHtml": "",
      "pdfKey": "",
      "fields": [
        {
          "id": "emp_name",
          "type": "fullname",
          "label": "Full name",
          "party": "client",
          "maxLength": 80,
          "safeForAutoSign": true,
          "autoFillSigningDate": false,
          "page": 1,
          "x": 60,
          "y": 300,
          "w": 220,
          "h": 24,
          "required": true
        },
        {
          "id": "emp_sig",
          "type": "signature",
          "label": "Employee signature",
          "party": "client",
          "maxLength": 0,
          "safeForAutoSign": false,
          "autoFillSigningDate": false,
          "page": 3,
          "x": 60,
          "y": 640,
          "w": 200,
          "h": 60,
          "required": true
        }
      ],
      "viewableByTitles": [
        "HR Manager"
      ],
      "signingTitles": [
        "Director"
      ],
      "companySignerType": "",
      "companySignerId": "",
      "autoSign": true,
      "requireInitialsEveryPage": true,
      "initialsCorner": "bottom-right",
      "excludeFinalSignaturePage": false,
      "expiryDays": 14,
      "archived": false,
      "createdBy": "7f3a…",
      "createdAt": "2026-12-20T10:05:00Z",
      "updatedAt": "2026-12-20T10:05:00Z"
    }
  ],
  "alerts": []
}
```

| Status | Meaning |
|---|---|
| `200` | People, templates and Title alerts |
| `403` | Not an Admin |

### POST /v1/businesses/{id}/title-matcher/resolve

**Resolve a Title mismatch** · Auth: API key or session

Admin only.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `userId` | string | Optional member whose Title changes. |
| `personTitle` | string | New Title for that member. |
| `templateId` | string | Optional template to update. |
| `templateTitle` | string | Replacement Title on the template. |
| `kind` | string | "viewer" updates viewableByTitles; anything else updates signingTitles. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/title-matcher/resolve' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Resolved |
| `400` | Not an Admin or invalid Title |

### GET /v1/businesses/{id}/alerts

**List Title alerts** · Auth: API key or session

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/alerts' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "alerts": [
    {
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "title": "HR Manger",
      "kind": "viewer",
      "templateId": "a1b2c3d4e5f60718",
      "createdAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

Each alert is one open problem on one template. `kind` is `signing` for a signing title or `viewer` for a viewable title. These fields were added later and older fields keep their meaning:

| Field | Type | Description |
|---|---|---|
| `reason` | string | `specimen_off`: an active member holds the signing Title, but none of them has an enabled Specimen. `no_holder`: no active team member holds the Title. |
| `templateName` | string | Name of the template. |
| `holders` | object[] | For `specimen_off`: the active members who hold the Title, each with `userId`, `name` and `specimenEnabled`. |

Admins are emailed once when a new signing problem appears (same business, template, Title and kind). Later team or template changes do not send the same email again while the problem stays open. If a problem is fixed and comes back, Admins get one new email, and at most one email per problem in 24 hours. Clients can still sign while a problem is open; only the business signature waits.

| Status | Meaning |
|---|---|
| `200` | Alerts |

<a id="templates"></a>

## Templates

### GET /v1/businesses/{id}/templates

**List templates** · Auth: API key or session

Admins and Managers see every template; other roles see templates their Title may use. If the full list would be too large to return, the HTML fields are left out and each template has htmlOmitted true. Use Get a template to load its HTML.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "templates": [
    {
      "id": "a1b2c3d4e5f60718",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "name": "Employment Contract",
      "kind": "html",
      "headerHtml": "",
      "bodyHtml": "<h1>Employment Contract</h1><p>…</p>",
      "footerHtml": "",
      "pdfKey": "",
      "fields": [
        {
          "id": "emp_name",
          "type": "fullname",
          "label": "Full name",
          "party": "client",
          "maxLength": 80,
          "safeForAutoSign": true,
          "autoFillSigningDate": false,
          "page": 1,
          "x": 60,
          "y": 300,
          "w": 220,
          "h": 24,
          "required": true
        },
        {
          "id": "emp_sig",
          "type": "signature",
          "label": "Employee signature",
          "party": "client",
          "maxLength": 0,
          "safeForAutoSign": false,
          "autoFillSigningDate": false,
          "page": 3,
          "x": 60,
          "y": 640,
          "w": 200,
          "h": 60,
          "required": true
        }
      ],
      "viewableByTitles": [
        "HR Manager"
      ],
      "signingTitles": [
        "Director"
      ],
      "companySignerType": "",
      "companySignerId": "",
      "autoSign": true,
      "requireInitialsEveryPage": true,
      "initialsCorner": "bottom-right",
      "excludeFinalSignaturePage": false,
      "expiryDays": 14,
      "archived": false,
      "createdBy": "7f3a…",
      "createdAt": "2026-12-20T10:05:00Z",
      "updatedAt": "2026-12-20T10:05:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Templates |

### POST /v1/businesses/{id}/templates

**Create a template** · Auth: API key or session

Manager or Admin only. Send a Template object (see Schemas). A create that leaves out `saveAsDraft` is published, so existing callers can use the template in a package straight away. Send `"saveAsDraft": true` to keep a draft. A draft cannot be used for a new package until it is published. Templates saved before publishing existed stay published. A published template cannot be changed until it is unpublished. Field types: multiline, short, fullname, location, date, idpassport, phone, email, number, dropdown, radio, checkbox, initials, signature, signername, signertitle. A Business Full Name block, and the signername and signertitle types, are filled automatically from the member who signs for the Business. They stay in the text flow. Only signature and initials can float. A business can keep at most 100 active templates. Archived templates do not count. If that limit is reached, the error names the limit (code `template_limit`).

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `name` | string | Required. |
| `kind` | string | Defaults to "html". |
| `headerHtml / bodyHtml / footerHtml` | string | Template HTML. A template can be at most 50 A4 pages and can contain at most 20 pictures. Pictures are stored separately and referred to with `data-pic`. Remote picture addresses are not kept. An older saved template over the page limit can still be opened and edited, but it cannot be used in a new package until it is shortened. |
| `fields` | Field[] | Field definitions with id, type, label, party (client or company), maxLength, options, safeForAutoSign, page, x, y, w, h, required. A signature or initials block may also include `placed` (true when it floats in front of the text), `placeDx` and `placeDy` (millimetre offsets from the inline anchor). A newly inserted signature or initials block is placed at the cursor. Blocks saved earlier without placement stay inline until they are moved. An existing signature or initials block cannot be changed into another type, and a text block cannot be changed into a signature or initials block. Compatible text types may still be switched. Only signature and initials blocks may use placed, placeDx and placeDy. |
| `viewableByTitles` | string[] | Titles that may view/use the template. |
| `signingTitles` | string[] | Titles that countersign for the business. |
| `autoSign` | boolean | Business Auto-Sign with the signing Title's Specimen. |
| `companySignerId` | string | Optional. The one member who signs for the business. When Auto-Sign is on and this is set, only that person can auto-sign. If they can no longer sign, the package waits for review. If this is empty, Auto-Sign still uses signingTitles, as before. |
| `requireInitialsEveryPage` | boolean |  |
| `initialsCorner` | string | Defaults to "bottom-right". |
| `expiryDays` | integer | 0 means this template follows the business setting. Otherwise 1 to 90 days, set for this template only. It can be shorter or longer than the business setting. |
| `saveAsDraft` | boolean | Optional on create. When true, the new template is a draft and cannot be used for a new package until it is published. When left out, create publishes the template so existing callers keep working. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"name": "Employment Contract", "bodyHtml": "<h1>Employment Contract</h1>", "fields": [{"id": "emp_name", "type": "fullname", "label": "Full name", "party": "client", "required": true}, {"id": "emp_sig", "type": "signature", "label": "Employee signature", "party": "client", "required": true}], "signingTitles": ["Director"], "autoSign": true, "expiryDays": 14}'

A Phone block can include `"phoneFormat": "international"` to show +27 82 111 2222, or `"phoneFormat": "local"` to show 082 111 2222. The chosen format is applied to that block when the package is made, sent, or the value is filled in. If phoneFormat is left out, the value stays as entered, which is how existing templates behave. Client phone numbers are always stored in international +27 form, so a saved client copied into a package brings +27 unless the block chooses local. Search and duplicate matching find a client from either format. Numbers that are not South African are shown in international format. Client details in a package are the package's own copy, so later changes to a client record do not change an existing package, signing page or PDF.

```

Example response:

```json
{
  "template": {
    "id": "a1b2c3d4e5f60718",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract",
    "kind": "html",
    "headerHtml": "",
    "bodyHtml": "<h1>Employment Contract</h1><p>…</p>",
    "footerHtml": "",
    "pdfKey": "",
    "fields": [
      {
        "id": "emp_name",
        "type": "fullname",
        "label": "Full name",
        "party": "client",
        "maxLength": 80,
        "safeForAutoSign": true,
        "autoFillSigningDate": false,
        "page": 1,
        "x": 60,
        "y": 300,
        "w": 220,
        "h": 24,
        "required": true
      },
      {
        "id": "emp_sig",
        "type": "signature",
        "label": "Employee signature",
        "party": "client",
        "maxLength": 0,
        "safeForAutoSign": false,
        "autoFillSigningDate": false,
        "page": 3,
        "x": 60,
        "y": 640,
        "w": 200,
        "h": 60,
        "required": true
      }
    ],
    "viewableByTitles": [
      "HR Manager"
    ],
    "signingTitles": [
      "Director"
    ],
    "companySignerType": "",
    "companySignerId": "",
    "autoSign": true,
    "requireInitialsEveryPage": true,
    "initialsCorner": "bottom-right",
    "excludeFinalSignaturePage": false,
    "expiryDays": 14,
    "archived": false,
    "createdBy": "7f3a…",
    "createdAt": "2026-12-20T10:05:00Z",
    "updatedAt": "2026-12-20T10:05:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Saved |
| `400` | Not allowed, missing name, unknown field type, expiry rule broken, page or picture limit, or the active template limit (code `template_limit`) |

### POST /v1/businesses/{id}/templates/helper

**Ask the template Helper** · Auth: API key or session

Manager or Admin only. Sends the open template HTML and a chat message to the Helper. The Helper can reply, point to a clause, and propose an edit. This call does not save the template. The editor applies a proposed edit only after the person agrees. Uses the existing daily AI budget. Document HTML is treated as untrusted input and is not written to logs.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `message` | string | Required. Up to 1000 characters. |
| `history` | array | Optional earlier turns, each with `role` (`user` or `assistant`) and `content`. |
| `headerHtml` | string | Current header HTML. |
| `bodyHtml` | string | Current document HTML. |
| `footerHtml` | string | Current footer HTML. |
| `fields` | array | Optional block list, each with `id`, `label`, `type` and `party`. |
| `fileName` | string | Optional attached file name. |
| `fileBase64` | string | Optional attached file bytes, base64, up to 4 MB. The file is converted and treated as untrusted data. It is not stored. |
| `uploadId` | string | Optional ID from a chunked upload started with `keep` true. Used for files over 4 MB, up to 20 MB. The upload must belong to the same business and user. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/helper' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"message":"Where is the payment clause?","bodyHtml":"<h1>Lease</h1><p>Pay within 7 days.</p>"}'
```

Example response:

```json
{
  "status": "ok",
  "reply": "The payment clause is near the top. I can change 7 days to 14 days if you want.",
  "focus": { "part": "bodyHtml", "quote": "Pay within 7 days" },
  "proposal": {
    "part": "bodyHtml",
    "find": "<p>Pay within 7 days.</p>",
    "replace": "<p>Pay within 14 days.</p>",
    "summary": "Change the payment period to 14 days."
  },
  "docStamp": "0:42:0:123456"
}
```

| Status | Meaning |
|---|---|
| `200` | Reply, and maybe a focus hint or proposal. `status` can also be `daily_limit` or `not_configured`. |
| `400` | Empty or too long message, the template is too large, or the business has used its 100 AI requests for today (code `ai_limit`). |
| `403` | Not a Manager or Admin. |

### POST /v1/businesses/{id}/templates/import

**Convert an uploaded file to template HTML** · Auth: API key or session

Manager or Admin only. Accepts multipart `file` or JSON `{ "fileName", "fileBase64" }` up to 4 MB in this single request. Supports `.docx`, `.pdf` (text PDFs), `.txt`, `.rtf`, `.odt` and `.html`. Files over 4 MB, up to 20 MB, use the chunked upload endpoints below. Files over 20 MB are rejected with a message that names the 20 MB limit. A template can be at most 50 A4 pages, counted the way the PDF is laid out, not counting a signing record. Pictures from Word, ODT and HTML files are imported up to 20 pictures; extra pictures are left out and named in `warnings`. PDF pictures are left out with a warning. Remote picture addresses are not imported. Legacy `.doc` and image-only scanned PDFs are rejected with a clear message. The original file is not stored. The result is HTML for the editor to review. This call does not save a template. If the extracted content is too long for a template, the call fails with a clear message.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/import' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -F 'file=@lease.docx'
```

Example response:

```json
{
  "html": "<h1>Lease</h1><p>Pay rent monthly.</p>",
  "name": "lease",
  "format": "docx",
  "warnings": []
}
```

| Status | Meaning |
|---|---|
| `200` | Converted HTML, suggested template name, format and any warnings. |
| `400` | Unsupported type, legacy `.doc`, scanned PDF with no selectable text, over 4 MB on this single request, over 20 MB, over 50 A4 pages, or extracted content too long for a template. |
| `403` | Not a Manager or Admin. |

### POST /v1/businesses/{id}/templates/import/uploads

**Start a chunked template file upload** · Auth: API key or session

Manager or Admin only. Starts a temporary upload for a file up to 20 MB. Send `{ "fileName", "size" }` where `size` is the file length in bytes. The response includes `uploadId`, `chunkBytes` (2 MB) and `chunkCount`. The upload can be used only by the same business and user that started it. At most 3 uploads may be open for that user. Abandoned uploads expire after 30 minutes and are cleaned up on later import requests. This call does not convert or save a template.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/import/uploads' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"fileName":"lease.docx","size":12582912}'
```

Example response:

```json
{
  "uploadId": "9f3c…",
  "chunkBytes": 2097152,
  "chunkCount": 6,
  "expiresAt": "2026-12-27T16:18:00Z"
}
```

| Status | Meaning |
|---|---|
| `200` | Upload started. |
| `400` | Missing name, empty file, or over 20 MB. |
| `403` | Not a Manager or Admin. |
| `429` | Too many uploads, or too many still in progress. |

### PUT /v1/businesses/{id}/templates/import/uploads/{uploadId}/chunks/{index}

**Upload one chunk of a template file** · Auth: API key or session

Manager or Admin only. `{index}` is 0-based. Send the raw chunk bytes as `application/octet-stream`, or JSON `{ "dataBase64" }`. Each chunk except the last must be `chunkBytes` long. The last chunk is the remainder. A chunk can be replaced until the upload is completed.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uploadId` | string | Upload ID from the start call. |
| `index` | integer | 0-based chunk number. |

| Status | Meaning |
|---|---|
| `200` | Chunk stored. |
| `400` | Wrong size, invalid index, or the upload is already complete. |
| `403` | Not a Manager or Admin. |
| `404` | Upload not found, expired, or not owned by this business and user. |

### POST /v1/businesses/{id}/templates/import/uploads/{uploadId}/complete

**Finish a chunked upload and convert the file** · Auth: API key or session

Manager or Admin only. Assembles the chunks, converts the file with the same checks as the single import request, and returns the same HTML result. Temporary chunk data is deleted after conversion. By default the upload record is also deleted. Send `{ "keep": true }` to keep the converted result for a later Helper call that sends `uploadId`. The original file is not stored after this call.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `uploadId` | string | Upload ID from the start call. |

| Status | Meaning |
|---|---|
| `200` | Converted HTML, suggested template name, format and any warnings. |
| `400` | Missing chunks, unsupported type, over 50 A4 pages, unsafe file, or extracted content too long for a template. |
| `403` | Not a Manager or Admin. |
| `404` | Upload not found, expired, or not owned by this business and user. |

### DELETE /v1/businesses/{id}/templates/import/uploads/{uploadId}

**Cancel a chunked template file upload** · Auth: API key or session

Manager or Admin only. Deletes the temporary upload record and any stored chunks for an upload started by this business and user.

| Status | Meaning |
|---|---|
| `200` | Upload removed. |
| `403` | Not a Manager or Admin. |
| `404` | Upload not found or not owned by this business and user. |


### GET /v1/businesses/{id}/templates/{tid}

**Get a template** · Auth: API key or session

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "template": {
    "id": "a1b2c3d4e5f60718",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract",
    "kind": "html",
    "headerHtml": "",
    "bodyHtml": "<h1>Employment Contract</h1><p>…</p>",
    "footerHtml": "",
    "pdfKey": "",
    "fields": [
      {
        "id": "emp_name",
        "type": "fullname",
        "label": "Full name",
        "party": "client",
        "maxLength": 80,
        "safeForAutoSign": true,
        "autoFillSigningDate": false,
        "page": 1,
        "x": 60,
        "y": 300,
        "w": 220,
        "h": 24,
        "required": true
      },
      {
        "id": "emp_sig",
        "type": "signature",
        "label": "Employee signature",
        "party": "client",
        "maxLength": 0,
        "safeForAutoSign": false,
        "autoFillSigningDate": false,
        "page": 3,
        "x": 60,
        "y": 640,
        "w": 200,
        "h": 60,
        "required": true
      }
    ],
    "viewableByTitles": [
      "HR Manager"
    ],
    "signingTitles": [
      "Director"
    ],
    "companySignerType": "",
    "companySignerId": "",
    "autoSign": true,
    "requireInitialsEveryPage": true,
    "initialsCorner": "bottom-right",
    "excludeFinalSignaturePage": false,
    "expiryDays": 14,
    "archived": false,
    "createdBy": "7f3a…",
    "createdAt": "2026-12-20T10:05:00Z",
    "updatedAt": "2026-12-20T10:05:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Template |
| `404` | Template not found |

### PUT /v1/businesses/{id}/templates/{tid}

**Replace a template** · Auth: API key or session

Manager or Admin only. Same body as create; the stored createdAt and createdBy are kept. Send the full template, because the body replaces the stored one. A published template is refused until it is unpublished. Restoring an archived published template is allowed: send the template with `archived` false, and the stored wording and settings stay as they are. After a successful replace of a draft, the template stays a draft.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X PUT 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "template": {
    "id": "a1b2c3d4e5f60718",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract",
    "kind": "html",
    "headerHtml": "",
    "bodyHtml": "<h1>Employment Contract</h1><p>…</p>",
    "footerHtml": "",
    "pdfKey": "",
    "fields": [
      {
        "id": "emp_name",
        "type": "fullname",
        "label": "Full name",
        "party": "client",
        "maxLength": 80,
        "safeForAutoSign": true,
        "autoFillSigningDate": false,
        "page": 1,
        "x": 60,
        "y": 300,
        "w": 220,
        "h": 24,
        "required": true
      },
      {
        "id": "emp_sig",
        "type": "signature",
        "label": "Employee signature",
        "party": "client",
        "maxLength": 0,
        "safeForAutoSign": false,
        "autoFillSigningDate": false,
        "page": 3,
        "x": 60,
        "y": 640,
        "w": 200,
        "h": 60,
        "required": true
      }
    ],
    "viewableByTitles": [
      "HR Manager"
    ],
    "signingTitles": [
      "Director"
    ],
    "companySignerType": "",
    "companySignerId": "",
    "autoSign": true,
    "requireInitialsEveryPage": true,
    "initialsCorner": "bottom-right",
    "excludeFinalSignaturePage": false,
    "expiryDays": 14,
    "archived": false,
    "createdBy": "7f3a…",
    "createdAt": "2026-12-20T10:05:00Z",
    "updatedAt": "2026-12-20T10:05:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Saved |
| `400` | Not allowed or validation failed |

### POST /v1/businesses/{id}/templates/{tid}/archive

**Archive a template** · Auth: API key or session

Manager or Admin only. Archived templates cannot be used for new packages.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/archive' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Archived |
| `400` | Not allowed or not found |

### POST /v1/businesses/{id}/templates/{tid}/publish

**Publish a template** · Auth: API key or session

Manager or Admin only. Runs the publish checks and, if they pass, makes the current saved content the version used for new packages. Publish needs a Business signature block, even when Business Auto-Sign is on. If a check fails, the template is not published and the response lists the problems in plain language. An API key can publish with the same Manager or Admin permission as a template save.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/publish' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

| Status | Meaning |
|---|---|
| `200` | Published |
| `400` | Not ready to publish, not allowed, or not found |

### POST /v1/businesses/{id}/templates/{tid}/unpublish

**Unpublish a template** · Auth: API key or session

Manager or Admin only. Turns a published template back into a draft so it can be edited. It cannot be used for a new package until it is published again. Packages already sent keep their own snapshot and are not changed. An API key can unpublish with the same Manager or Admin permission as a template save.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/unpublish' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

| Status | Meaning |
|---|---|
| `200` | Unpublished |
| `400` | Not allowed or not found |

### GET /v1/businesses/{id}/templates/{tid}/preview

**Preview a template as PDF** · Auth: API key or session

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/preview' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -o document.pdf
```

Response: Binary application/pdf.

| Status | Meaning |
|---|---|
| `200` | PDF bytes |
| `404` | Template not found |
| `500` | Render failed |

### GET /v1/businesses/{id}/templates/{tid}/preview-link

**Read a template's preview link** · Auth: API key or session

A preview link lets anyone open a read-only preview of the template at https://signing.co.za/p/<token>, without signing in. The link always shows the latest saved version of the template. Returns whether the link is on and, if it is, the link itself. Preview links use only lowercase letters a to z and digits 0 to 9. A link made in the older format no longer opens, so it is shown as off until the next POST makes a new one. This read never creates or changes a link. Anyone who can use the template can create, read or turn off its preview link: an Admin or Manager, a Filer, or a Clerk whose job title is listed in the template's viewable-by titles. An Admin or Manager can also turn off the link of an archived template. An API key can do this only inside its own business, acting with the role and Title stored on the key.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/preview-link' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "previewLink": {
    "templateId": "3f9a1c2b7d4e5f60",
    "enabled": true,
    "archived": false,
    "token": "k7m2q9x4b8n3t6pw",
    "url": "https://signing.co.za/p/k7m2q9x4b8n3t6pw",
    "createdAt": "2026-12-25T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Preview link state |
| `403` | Not allowed to use this template, or an API key scoped to another business |
| `404` | Template not found |

### POST /v1/businesses/{id}/templates/{tid}/preview-link

**Create a template's preview link** · Auth: API key or session

A preview link lets anyone open a read-only preview of the template at https://signing.co.za/p/<token>, without signing in. The link always shows the latest saved version of the template. Creates the link. If the link is already on, the same link is returned. Preview links use only lowercase letters a to z and digits 0 to 9. A link made in the older format no longer opens; if a template still has one and its preview is on, this replaces it with a new link and deletes the old one. After the link was turned off, this makes a new link, and the old one stays off. Archived templates cannot get a new link. Anyone who can use the template can create, read or turn off its preview link: an Admin or Manager, a Filer, or a Clerk whose job title is listed in the template's viewable-by titles. An Admin or Manager can also turn off the link of an archived template. An API key can do this only inside its own business, acting with the role and Title stored on the key.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/preview-link' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "previewLink": {
    "templateId": "3f9a1c2b7d4e5f60",
    "enabled": true,
    "archived": false,
    "token": "k7m2q9x4b8n3t6pw",
    "url": "https://signing.co.za/p/k7m2q9x4b8n3t6pw",
    "createdAt": "2026-12-25T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Preview link |
| `400` | The template is archived |
| `403` | Not allowed to use this template, or an API key scoped to another business |
| `404` | Template not found |

### POST /v1/businesses/{id}/templates/{tid}/preview-link/off

**Turn off a template's preview link** · Auth: API key or session

Turns off the preview link. Anyone who opens it afterwards sees that the preview is no longer available. If you create a link again later, it is a new link, and the old one stays off. Safe to call when the link is already off. Anyone who can use the template can create, read or turn off its preview link: an Admin or Manager, a Filer, or a Clerk whose job title is listed in the template's viewable-by titles. An Admin or Manager can also turn off the link of an archived template. An API key can do this only inside its own business, acting with the role and Title stored on the key.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/preview-link/off' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "previewLink": {
    "templateId": "3f9a1c2b7d4e5f60",
    "enabled": false,
    "archived": false
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Preview link is off |
| `403` | Not allowed to use this template, or an API key scoped to another business |
| `404` | Template not found |

### DELETE /v1/businesses/{id}/templates/{tid}/preview-link

**Turn off a template's preview link** · Auth: API key or session

Same as POST `/v1/businesses/{id}/templates/{tid}/preview-link/off`.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `tid` | string | Template ID. |

Example request:

```bash
curl -X DELETE 'https://s.thought.bz/v1/businesses/BUSINESS_ID/templates/TEMPLATE_ID/preview-link' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "previewLink": {
    "templateId": "3f9a1c2b7d4e5f60",
    "enabled": false,
    "archived": false
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Preview link is off |
| `403` | Not allowed to use this template, or an API key scoped to another business |
| `404` | Template not found |

<a id="packages"></a>

## Packages & Signers

### GET /v1/businesses/{id}/packages

**List packages** · Auth: API key or session

Returns packages visible to the caller under the role and Title visibility rules; deleted packages are excluded.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "packages": [
    {
      "id": "9a8b7c6d5e4f3a2b1c0d",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "name": "Employment Contract: Sipho Dlamini",
      "templateIds": [
        "a1b2c3d4e5f60718"
      ],
      "createdBy": "7f3a…",
      "createdByName": "Thandi Mokoena",
      "createdByTitle": "Administrator",
      "status": "sent",
      "shortCode": "Qm7xK2pL9vTa",
      "expiryDays": 14,
      "expiresAt": "2027-01-03T10:10:00Z",
      "autoSign": true,
      "fields": {
        "emp_name": {
          "value": "Sipho Dlamini",
          "locked": true,
          "filledBy": ""
        }
      },
      "marks": [],
      "clientName": "Sipho Dlamini",
      "clientEmail": "sipho@example.co.za",
      "clientPhone": "+27829876543",
      "requireWhatsapp": false,
      "redirectUrl": "",
      "message": "",
      "pdfKey": "packages/b1c2…/9a8b…/frozen.pdf",
      "signedPdfKey": "",
      "pdfHash": "5e884898da28…",
      "consented": false,
      "createdAt": "2026-12-20T10:10:00Z",
      "updatedAt": "2026-12-20T10:10:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Packages |
| `401` | Invalid API key |
| `403` | Key scoped to another business |

### POST /v1/businesses/{id}/packages

**Create a draft package** · Auth: API key or session

Creates a draft from one or more templates and evaluates Business Auto-Sign. Any active role may create packages, limited to templates visible to its Title. A package can include at most 10 agreements. If that limit is reached, the error names the limit (code `package_template_limit`).

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `Name` | string | Optional; defaults to the first template's name. |
| `TemplateIDs` | string[] | Required, at least one template ID. |
| `ClientName` | string | Signer name. |
| `ClientEmail` | string | Signer email. |
| `ClientPhone` | string | Signer phone. |
| `Fields` | object | Map of field ID to {"value": string, "locked": boolean, "filledBy": string}. Lock pre-filled client fields to keep Auto-Sign. |
| `ExpiryDays` | integer | Optional, 1 to 90 days. Sets the signing-link lifetime for this package. If omitted, the package uses the template setting, or the business setting when the template follows it. |
| `PIN` | string | Optional PIN the signer must enter. |
| `RedirectURL` | string | Optional redirect after signing. |
| `Message` | string | Optional message to the signer. |

Header parameters:

| Name | Type | Description |
|---|---|---|
| `Idempotency-Key` | string | Optional. Send the same key when you retry creating a package, for example after a network error. The key is remembered per business and per caller (the signed-in user, or the API key used). Repeating the same request with the same key returns the package created the first time, with the header Idempotent-Replayed: true, instead of making a second draft. Using the same key with a different request body returns 409. 1 to 200 visible ASCII characters. Requests without this header work exactly as before. |

This input struct has no JSON tags, so the canonical keys are the capitalised Go field names (TemplateIDs, ClientName…). Decoding is case-insensitive, so the web app's camelCase (templateIds, clientName…) is also accepted.

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"name": "Employment Contract: Sipho Dlamini", "templateIds": ["a1b2c3d4e5f60718"], "clientName": "Sipho Dlamini", "clientEmail": "sipho@example.co.za", "fields": {"emp_name": {"value": "Sipho Dlamini", "locked": true}}}'
```

Example response:

```json
{
  "package": {
    "id": "9a8b7c6d5e4f3a2b1c0d",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract: Sipho Dlamini",
    "templateIds": [
      "a1b2c3d4e5f60718"
    ],
    "createdBy": "7f3a…",
    "createdByName": "Thandi Mokoena",
    "createdByTitle": "Administrator",
    "status": "draft",
    "shortCode": "",
    "expiryDays": 14,
    "expiresAt": "2027-01-03T10:10:00Z",
    "autoSign": true,
    "fields": {
      "emp_name": {
        "value": "Sipho Dlamini",
        "locked": true,
        "filledBy": ""
      }
    },
    "marks": [],
    "clientName": "Sipho Dlamini",
    "clientEmail": "sipho@example.co.za",
    "clientPhone": "+27829876543",
    "requireWhatsapp": false,
    "redirectUrl": "",
    "message": "",
    "pdfKey": "packages/b1c2…/9a8b…/frozen.pdf",
    "signedPdfKey": "",
    "pdfHash": "5e884898da28…",
    "consented": false,
    "createdAt": "2026-12-20T10:10:00Z",
    "updatedAt": "2026-12-20T10:10:00Z"
  },
  "autoSign": {
    "enabled": true
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Draft created |
| `400` | No template, template not visible, expiry rule broken, invalid Idempotency-Key, or more than 10 agreements (code `package_template_limit`) |
| `409` | Idempotency-Key already used with a different request, or a request with that key is still being processed |

### GET /v1/businesses/{id}/packages/{pid}

**Get a package** · Auth: API key or session

Records a "viewed" audit event with the member's snapshotted name.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "package": {
    "id": "9a8b7c6d5e4f3a2b1c0d",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract: Sipho Dlamini",
    "templateIds": [
      "a1b2c3d4e5f60718"
    ],
    "createdBy": "7f3a…",
    "createdByName": "Thandi Mokoena",
    "createdByTitle": "Administrator",
    "status": "sent",
    "shortCode": "Qm7xK2pL9vTa",
    "expiryDays": 14,
    "expiresAt": "2027-01-03T10:10:00Z",
    "autoSign": true,
    "fields": {
      "emp_name": {
        "value": "Sipho Dlamini",
        "locked": true,
        "filledBy": ""
      }
    },
    "marks": [],
    "clientName": "Sipho Dlamini",
    "clientEmail": "sipho@example.co.za",
    "clientPhone": "+27829876543",
    "requireWhatsapp": false,
    "redirectUrl": "",
    "message": "",
    "pdfKey": "packages/b1c2…/9a8b…/frozen.pdf",
    "signedPdfKey": "",
    "pdfHash": "5e884898da28…",
    "consented": false,
    "createdAt": "2026-12-20T10:10:00Z",
    "updatedAt": "2026-12-20T10:10:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Package |
| `403` | Not visible to you |
| `404` | Document not found |

### POST /v1/businesses/{id}/packages/{pid}/send

**Send a package (creates the short link)** · Auth: API key or session

Freezes the rendered PDF, creates a 12-character base62 short code, sets the expiry, and returns the signing link. Only the creator, an Admin or a Manager may send. Only a draft can be sent for the first time. Calling send again on a package that is still waiting for the client (sent or half-signed) returns the same link and keeps the same document, so a client who already opened the link or started signing can carry on. If that link has expired, the same link is given a new expiry period. Sending is refused when the package is signed, waiting for the business signature (pending_review), declined, cancelled, in the Trash, or was made with an older version of Signing.co.za.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/send' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "package": {
    "id": "9a8b7c6d5e4f3a2b1c0d",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract: Sipho Dlamini",
    "templateIds": [
      "a1b2c3d4e5f60718"
    ],
    "createdBy": "7f3a…",
    "createdByName": "Thandi Mokoena",
    "createdByTitle": "Administrator",
    "status": "sent",
    "shortCode": "Qm7xK2pL9vTa",
    "expiryDays": 14,
    "expiresAt": "2027-01-03T10:10:00Z",
    "autoSign": true,
    "fields": {
      "emp_name": {
        "value": "Sipho Dlamini",
        "locked": true,
        "filledBy": ""
      }
    },
    "marks": [],
    "clientName": "Sipho Dlamini",
    "clientEmail": "sipho@example.co.za",
    "clientPhone": "+27829876543",
    "requireWhatsapp": false,
    "redirectUrl": "",
    "message": "",
    "pdfKey": "packages/b1c2…/9a8b…/frozen.pdf",
    "signedPdfKey": "",
    "pdfHash": "5e884898da28…",
    "consented": false,
    "createdAt": "2026-12-20T10:10:00Z",
    "updatedAt": "2026-12-20T10:10:00Z"
  },
  "link": "https://signing.co.za/s/Qm7xK2pL9vTa"
}
```

| Status | Meaning |
|---|---|
| `200` | Sent, or sent again with the same link |
| `400` | Not allowed, template missing, in the Trash, or not in a state that can be sent (signed, pending_review, declined, cancelled, older version) |

### GET /v1/businesses/{id}/packages/{pid}/duplicate

**See what duplicating a package would involve** · Auth: API key or session

Returns the number of clients, whether each needs a new PIN, the agreements and whether their wording changed since the package was sent (`status` same, changed, unavailable or not_sent, with plain `changes`), whether a wording choice is needed, and how many team values would carry over. It does not return the old client's details.

Example request:

```bash
curl 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/duplicate' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Responses:

| Status | Meaning |
|---|---|
| `200` | Preview: `clients`, `latestClients` (the clients when the latest template is used), `wording`, `teamValueCount`, `canDuplicate`, `blockedReason` |
| `403` | You cannot view this package |
| `404` | Package not found |

### POST /v1/businesses/{id}/packages/{pid}/duplicate

**Duplicate a package for a different client** · Auth: API key or session

Makes a new draft package for a different client from an existing package, which can be in any state (draft, sent, signed, declined, expired, cancelled) and may be in the Trash. The duplicate keeps the same agreements in the same order, the settings (expiry length, counted afresh when it is sent; whether a PIN is used; message; redirect), and the values the team filled in. It never copies anything the client filled in or signed, client marks, consent, business signatures, PDFs, hashes, signing record events, the old PIN, or the old client's details. A Full name, Email or Phone box that held the old client's own name, email or phone is filled from the new client instead. The duplicate gets its own id and, when sent, its own link, dates and signing record. The original is never changed. The person (or API key) duplicating becomes the creator of the new package. Permissions are the same as creating a package: Admin, Manager and Filer can use any template; a Clerk only templates their job title can use. A person who cannot see the original cannot duplicate it. The duplicate cannot be sent until the copied team values have been checked and confirmed with POST .../duplicate-check. Wording: if a template changed since the original was sent, send wording "original" (the wording saved when it was sent) or "latest" (the template as it is now); without a choice the reply is 409 with code wording_choice_needed and the differences. If a template was archived, deleted, or is not available to your job title, the package cannot be duplicated, because an archived template cannot be used for a new package. With the latest wording, values for boxes that were removed or changed type are listed in droppedValues instead of being lost silently. If the original used a PIN, give a new pin for the new client (4 to 32 characters), now or in the check step. Packages with 2 to 10 clients work the same way: send clients with one entry per client, each client who had a PIN gets a new pin, and when the duplicate is sent each new client gets their own signing link (links in the send reply). With wording latest, the duplicate has as many clients as the latest template, which can differ from the original.

Request body (JSON):

| Name | Type | Description |
|---|---|---|
| `clientName`, `clientEmail`, `clientPhone` | string | The new client's details. Never taken from the old client. The name may be left out when the draft is made, but every client must have a name (not blank or only spaces) before the duplicate can be confirmed or sent. |
| `clients` | array | Instead of the three fields above: one entry per client, in order, with name, email, phone, pin and keepSame. Give one entry for each client the duplicate will have: the same number as the original, unless wording latest is used and the template's client count changed since the original was sent (the preview shows that number in latestClients). A package with several clients must use clients. pin is the new PIN for that client, only for a client who had a PIN in the original. keepSame: true keeps the same person as in the original for that client. |
| `pin` | string | New PIN, only when the original used a PIN. |
| `name` | string | Optional package name. Otherwise the original name is kept, with the old client's name swapped for the new client's name. |
| `wording` | string | `original` or `latest`. Needed when the wording changed. |

Header: `Idempotency-Key` (optional), same rules as creating a package. A repeat returns the duplicate made the first time with `Idempotent-Replayed: true`.

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/duplicate' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: dup-2027-0001' \
  -d '{"clientName": "Sipho Dube", "clientEmail": "sipho@example.com", "wording": "original"}'
```

Example response (201):

```json
{
  "package": {"id": "4aec373f3e9914c564c5", "status": "draft", "clientName": "Sipho Dube", "duplicatedFrom": "3d53920c360ceb62e4bc", "duplicateNeedsCheck": true, "duplicateWording": "original"},
  "duplicatedFrom": "3d53920c360ceb62e4bc",
  "wordingUsed": "original",
  "teamValues": [
    {"fieldId": "start_date", "label": "Start date", "value": "2027-02-01", "locked": true},
    {"fieldId": "price", "label": "Monthly fee", "value": "R 4 500 (Lerato staff rate)", "locked": true, "mentionsOldClient": true}
  ],
  "droppedValues": [],
  "needsCheck": true,
  "pinNeeded": false
}
```

Responses:

| Status | Meaning |
|---|---|
| `201` | Duplicate draft created |
| `200` | Idempotent replay of an earlier duplicate |
| `400` | Invalid body, wrong number of clients, or a PIN where the original had none |
| `403` | You cannot view the original, or a template is not available to your job title |
| `404` | Package not found |
| `409` | `wording_choice_needed`, `latest_unavailable`, `original_unavailable`, `template_unavailable`, or Idempotency-Key reused with a different request |

### GET /v1/businesses/{id}/packages/{pid}/duplicate-check

**Show the check step of a duplicate** · Auth: API key or session

Returns the new client's details, the wording used, the package name, the message, and the team values carried over. `mentionsOldClient: true` marks a value, name or message that still contains the first client's name, email or phone.

### POST /v1/businesses/{id}/packages/{pid}/duplicate-check

**Check and confirm a duplicate before it can be sent** · Auth: API key or session

Only the person who made the duplicate, an Admin or a Manager can do this. Send `fields` (a map of field id to `{"value": "..."}`) to correct copied values, `name`, `message`, and `pin` if a new PIN is still needed. Send `"confirm": true` to confirm the check. Send `clientName` (or `clients`: `[{"index": 1, "name": "..."}]`) to give the new client's name if the duplicate was made without one. For a package with several clients, clients can give each client's name and new pin, for example [{"index": 2, "name": "...", "pin": "..."}]; entries with an index may name only some clients. Each client in the check reply has pinNeeded: true while that client still needs a new PIN. Confirming is refused with code `old_client_details` while anything still contains the first client's name, email or phone, with `client_name_missing` while a client's name is blank or only spaces (the message says which name is missing), and with `pin_needed` while a new PIN is missing. Sending is refused too while a client's name is missing. After confirming, send the package with POST .../send.

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/NEW_PACKAGE_ID/duplicate-check' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"confirm": true, "fields": {"price": {"value": "R 4 500"}}}'
```

### POST /v1/businesses/{id}/packages/{pid}/countersign

**Countersign for the business** · Auth: API key or session

For packages waiting in pending_review (or half-signed). Requires an enabled Specimen and 2FA, and the package must be routed to the caller's Title.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/countersign' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "package": {
    "id": "9a8b7c6d5e4f3a2b1c0d",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "Employment Contract: Sipho Dlamini",
    "templateIds": [
      "a1b2c3d4e5f60718"
    ],
    "createdBy": "7f3a…",
    "createdByName": "Thandi Mokoena",
    "createdByTitle": "Administrator",
    "status": "signed",
    "shortCode": "Qm7xK2pL9vTa",
    "expiryDays": 14,
    "expiresAt": "2027-01-03T10:10:00Z",
    "autoSign": true,
    "fields": {
      "emp_name": {
        "value": "Sipho Dlamini",
        "locked": true,
        "filledBy": ""
      }
    },
    "marks": [],
    "clientName": "Sipho Dlamini",
    "clientEmail": "sipho@example.co.za",
    "clientPhone": "+27829876543",
    "requireWhatsapp": false,
    "redirectUrl": "",
    "message": "",
    "pdfKey": "packages/b1c2…/9a8b…/frozen.pdf",
    "signedPdfKey": "packages/b1c2…/9a8b…/signed.pdf",
    "pdfHash": "5e884898da28…",
    "consented": false,
    "createdAt": "2026-12-20T10:10:00Z",
    "updatedAt": "2026-12-20T10:10:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Countersigned and sealed |
| `400` | Not waiting for a business signature, not routed to your Title, or Specimen/2FA missing |

### POST /v1/businesses/{id}/packages/{pid}/decline

**Decline a package** · Auth: API key or session

Declines a package on behalf of the business. Only the person who created the package, an Admin or a Manager may decline, the same people who may send it. Only a package that has been sent and is not finished can be declined: sent, half-signed, or pending_review. A signed package can never be declined. Drafts, packages already declined, cancelled packages and packages in the Trash are refused. There is no decline route for the client; the client simply does not sign.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `reason` | string | Optional reason, stored on the package and in the audit trail. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/decline' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Declined |
| `400` | Not allowed for you, already signed, already declined, not sent yet, or in the Trash |

### GET /v1/businesses/{id}/packages/{pid}/pdf

**Download the PDF** · Auth: API key or session

Returns the finished PDF once the package is signed. While the client has signed and the package is waiting for the business signature (pending_review), it returns a copy made on request, with the client's saved details and signature filled in. That copy says on the page that the client has signed, the business has not signed yet, and it is not the final document. It is named not-final-waiting-for-company-signature.pdf, it is never stored, and opening it adds no audit line. In every other state before signing is finished, it returns the PDF exactly as it was sent. Add ?original=1 to get the PDF exactly as it was sent, in any state. The response header X-Signing-Pdf-Kind says which one you got: signed, waiting or sent. Downloading the finished PDF or the PDF as sent records a "downloaded" audit event.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/pdf' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -o document.pdf
```

Response: Binary application/pdf.

| Status | Meaning |
|---|---|
| `200` | PDF bytes |
| `403` | Not visible to you |
| `404` | Document not found or PDF not ready |

### POST /v1/businesses/{id}/packages/{pid}/delete

**Move an unsigned package to trash (soft delete)** · Auth: API key or session

Admin or Filer only. Once at least one person has finished signing, the package is kept forever and cannot be moved to Trash. A client who only placed a signature or initials and did not finish does not lock the package.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/delete' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Moved to trash |
| `400` | Not allowed, or the package has been signed and is kept forever |

### POST /v1/businesses/{id}/packages/{pid}/restore

**Restore a package from trash** · Auth: API key or session

Admin only.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/restore' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Restored |
| `400` | Not an Admin |

### GET /v1/businesses/{id}/trash

**List trashed packages** · Auth: API key or session

Deleted packages visible to an Admin or Filer.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/trash' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "packages": [
    {
      "id": "9a8b7c6d5e4f3a2b1c0d",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "name": "Employment Contract: Sipho Dlamini",
      "templateIds": [
        "a1b2c3d4e5f60718"
      ],
      "createdBy": "7f3a…",
      "createdByName": "Thandi Mokoena",
      "createdByTitle": "Administrator",
      "status": "sent",
      "shortCode": "Qm7xK2pL9vTa",
      "expiryDays": 14,
      "expiresAt": "2027-01-03T10:10:00Z",
      "autoSign": true,
      "fields": {
        "emp_name": {
          "value": "Sipho Dlamini",
          "locked": true,
          "filledBy": ""
        }
      },
      "marks": [],
      "clientName": "Sipho Dlamini",
      "clientEmail": "sipho@example.co.za",
      "clientPhone": "+27829876543",
      "requireWhatsapp": false,
      "redirectUrl": "",
      "message": "",
      "pdfKey": "packages/b1c2…/9a8b…/frozen.pdf",
      "signedPdfKey": "",
      "pdfHash": "5e884898da28…",
      "consented": false,
      "createdAt": "2026-12-20T10:10:00Z",
      "updatedAt": "2026-12-20T10:10:00Z",
      "deletedAt": "2026-12-21T08:00:00Z",
      "deletedBy": "7f3a…",
      "deletedByName": "Thandi Mokoena"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Trashed packages |

<a id="signing"></a>

## Public Signing & Short Links

### GET /v1/sign/{code}

**Open a signing link** · Auth: Public

Used by the signing page https://signing.co.za/s/<code>. Records a client "viewed" audit event. Rate-limited per IP. The package object only contains what the signing page needs: id, name, status, shortCode, expiresAt, clientName, pinProtected, consented, redirectUrl, message, declineReason, and signedPdfAvailable once the signed PDF is ready. The client's email and phone, who created the package, and internal storage keys are not returned.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Header parameters:

| Name | Type | Description |
|---|---|---|
| `X-Signing-Pin` | string | Required when the package was created with a PIN. Pass in this header (or JSON `pin` body on POST requests); URL query PINs are rejected. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa' -H 'X-Signing-Pin: 1234'
```

Example response:

```json
{
  "package": {
    "id": "9a8b7c6d5e4f3a2b1c0d",
    "name": "Employment Contract: Sipho Dlamini",
    "status": "sent",
    "shortCode": "Qm7xK2pL9vTa",
    "expiresAt": "2027-01-03T10:10:00Z",
    "clientName": "Sipho Dlamini",
    "consented": false,
    "redirectUrl": "",
    "message": ""
  },
  "templates": [
    {
      "id": "a1b2c3d4e5f60718",
      "name": "Employment Contract",
      "kind": "html",
      "headerHtml": "",
      "bodyHtml": "<h1>Employment Contract</h1><p>…</p>",
      "footerHtml": "",
      "fields": [
        {
          "id": "emp_name",
          "type": "fullname",
          "label": "Full name",
          "party": "client",
          "maxLength": 80,
          "safeForAutoSign": true,
          "autoFillSigningDate": false,
          "page": 1,
          "x": 60,
          "y": 300,
          "w": 220,
          "h": 24,
          "required": true
        },
        {
          "id": "emp_sig",
          "type": "signature",
          "label": "Employee signature",
          "party": "client",
          "maxLength": 0,
          "safeForAutoSign": false,
          "autoFillSigningDate": false,
          "page": 3,
          "x": 60,
          "y": 640,
          "w": 200,
          "h": 60,
          "required": true
        }
      ],
      "requireInitialsEveryPage": true,
      "initialsCorner": "bottom-right",
      "excludeFinalSignaturePage": false
    }
  ],
  "business": {
    "name": "Example Trading (Pty) Ltd",
    "brandColor": "#017D47"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Package, its templates and business branding |
| `400` | Invalid, expired, deleted link or wrong PIN |
| `429` | Too many requests |

### POST /v1/sign/{code}/consent

**Record consent to sign electronically** · Auth: Public

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa/consent'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Consent recorded |
| `400` | Unknown code |

### POST /v1/sign/{code}/fields

**Fill a field** · Auth: Public

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `fieldId` | string | Field ID from the template. |
| `value` | string | Value; limited by the field's maxLength. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa/fields'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Saved |
| `400` | Locked field, unknown field, or too long |

### POST /v1/sign/{code}/marks

**Apply initials or a signature to one box** · Auth: Public

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `fieldId` | string | Target box. |
| `kind` | string | "initials" or "signature", and it must match the box type. |
| `method` | string | "draw", "upload" or "typed". |
| `imagePng` | string | The signature or initials image as a PNG data URL: data:image/png;base64,... Required. A client-supplied imageKey is rejected. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa/marks'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Applied |
| `400` | Wrong kind or method |

### POST /v1/sign/{code}/marks/all

**Apply the first initials/signature to all remaining boxes** · Auth: Public

The signer must place the first mark of that kind before applying it to the rest.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `kind` | string | "initials" or "signature". |
| `method` | string | "draw", "upload" or "typed". |
| `imagePng` | string | The signature or initials image as a PNG data URL: data:image/png;base64,... Required. A client-supplied imageKey is rejected. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa/marks/all'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Applied to remaining boxes |
| `400` | First mark of that kind not placed yet |

### POST /v1/sign/{code}/complete

**Finish signing** · Auth: Public

Requires consent, every client signature, and initials when the template asks for them. Then: Business Auto-Sign seals it; otherwise, if a business signer is configured, it moves to pending_review; otherwise it is sealed.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa/complete'
```

Example response:

```json
{
  "package": {
    "id": "9a8b7c6d5e4f3a2b1c0d",
    "name": "Employment Contract: Sipho Dlamini",
    "status": "sent",
    "shortCode": "Qm7xK2pL9vTa",
    "expiresAt": "2027-01-03T10:10:00Z",
    "clientName": "Sipho Dlamini",
    "consented": false,
    "redirectUrl": "",
    "message": ""
  },
  "message": "Signed. Thank you"
}
```

| Status | Meaning |
|---|---|
| `200` | Completed; package status is signed or pending_review |
| `400` | Consent or marks missing |

### GET /v1/sign/{code}/preview

**Link preview text** · Auth: Public

Title and description for link previews.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `code` | string | The 12-character base62 short code from the signing link https://signing.co.za/s/<code>. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/sign/Qm7xK2pL9vTa/preview'
```

Example response:

```json
{
  "title": "Example Trading (Pty) Ltd: Document ready to sign on signing.co.za",
  "description": "A document is ready for you to read and sign."
}
```

| Status | Meaning |
|---|---|
| `200` | Preview |
| `404` | Unknown code |

### GET /v1/template-previews/{token}

**Read a shared template preview** · Auth: Public

Returns what the preview page at https://signing.co.za/p/<token> shows: the business name, the template name, the sanitised header, body and footer HTML, and the field list (id, type, label, party, options, required). It returns no IDs, member details, saved values or signatures. If the token is unknown, the link was turned off, or the template is archived or gone, it returns 404 with available false. Responses are not cached (Cache-Control: no-store) and carry X-Robots-Tag: noindex, nofollow. Limited per IP address.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `token` | string | The token from the preview link: 16 characters, using only lowercase letters a to z and digits 0 to 9. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/template-previews/PREVIEW_TOKEN'
```

Example response:

```json
{
  "available": true,
  "preview": {
    "businessName": "Karoo Sample Supplies (Pty) Ltd",
    "templateName": "Service Agreement",
    "headerHtml": "<p>Karoo Sample Supplies</p>",
    "bodyHtml": "<p>Client: {{client_name}}</p>",
    "footerHtml": "",
    "fields": [
      {
        "id": "client_name",
        "type": "fullname",
        "label": "Client full name",
        "party": "client",
        "required": true
      }
    ],
    "requireInitialsEveryPage": true,
    "initialsCorner": "bottom-right",
    "excludeFinalSignaturePage": false,
    "updatedAt": "2026-12-25T10:00:00Z"
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Preview |
| `404` | Preview not available |
| `429` | Too many requests from this IP address |

<a id="audit"></a>

## Audit Trail

### GET /v1/businesses/{id}/packages/{pid}/audit

**Read a package's audit trail** · Auth: API key or session

Append-only, hash-chained events in order. Each event's hash is SHA-256 over prevHash|packageId|action|state|name|title|userId|detail|createdAt|id, and prevHash equals the previous event's hash.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `pid` | string | Package (document) ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/packages/PACKAGE_ID/audit' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "events": [
    {
      "id": "a1d17001",
      "packageId": "9a8b7c6d5e4f3a2b1c0d",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "action": "drafted",
      "state": "draft",
      "actorType": "member",
      "userId": "7f3a…",
      "name": "Thandi Mokoena",
      "title": "Administrator",
      "role": "Admin",
      "prevHash": "",
      "hash": "2c26b46b68ff…",
      "createdAt": "2026-12-20T10:10:00Z"
    },
    {
      "id": "a1d17002",
      "packageId": "9a8b7c6d5e4f3a2b1c0d",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "action": "sent",
      "state": "sent",
      "actorType": "member",
      "userId": "7f3a…",
      "name": "Thandi Mokoena",
      "title": "Administrator",
      "role": "Admin",
      "detail": "https://signing.co.za/s/Qm7xK2pL9vTa",
      "prevHash": "2c26b46b68ff…",
      "hash": "fcde2b2edba5…",
      "createdAt": "2026-12-20T10:11:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Events |
| `403` | Not visible to you |
| `404` | Document not found |

<a id="apikeys"></a>

## API Keys

### GET /v1/businesses/{id}/apikeys

**List API keys** · Auth: Session (browser)

Admin only. Secrets and hashes are never returned. Every key of the business is listed, newest first, including deactivated keys. Deleted keys are left out. `status` is `active` or `deactivated`. `canReactivate` says whether a deactivated key may be turned back on.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/apikeys' \
  -b cookies.txt -c cookies.txt
```

Example response:

```json
{
  "keys": [
    {
      "id": "0f1e2d3c4b5a6978",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "name": "he3",
      "prefix": "4f8a1c2e",
      "role": "Clerk",
      "title": "Administrator",
      "userId": "7f3a…",
      "scopes": null,
      "revoked": false,
      "createdAt": "2026-12-20T10:00:00Z",
      "status": "active",
      "canReactivate": false
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Keys |
| `403` | Only an Admin can manage API keys, or an API key was used (code `session_required`) |

### POST /v1/businesses/{id}/apikeys

**Create an API key** · Auth: Session (browser)

Admin only. The secret is shown once in the response and stored only as a SHA-256 hash. A business can have at most 10 active API keys. If that limit is reached, the error names the limit (code `api_key_limit`). API key traffic is limited to 200 calls a minute per business and returns 429 with Retry-After.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `name` | string | Label, e.g. "he3". |
| `role` | string | Role the key acts with: Admin, Manager, Filer or Clerk. Defaults to Clerk. |
| `title` | string | Title the key acts with; defaults to the creating Admin's Title. |
| `scopes` | string[] | Stored with the key. The current release does not enforce scopes; access follows the key's role. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/apikeys' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"name": "he3", "role": "Clerk", "title": "Administrator"}'
```

Example response:

```json
{
  "key": {
    "id": "0f1e2d3c4b5a6978",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "he3",
    "prefix": "4f8a1c2e",
    "role": "Clerk",
    "title": "Administrator",
    "userId": "7f3a…",
    "scopes": null,
    "revoked": false,
    "createdAt": "2026-12-20T10:00:00Z"
  },
  "secret": "sk_4f8a1c2e…(shown once)"
}
```

| Status | Meaning |
|---|---|
| `200` | Key created |
| `400` | Invalid role, or the active API key limit is reached (code `api_key_limit`) |
| `403` | Only an Admin can manage API keys, or an API key was used (code `session_required`) |

### POST /v1/businesses/{id}/apikeys/{kid}/revoke

**Deactivate an API key** · Auth: Session (browser)

Admin only. The key stops working at once and stays in the list as deactivated. Turn it back on with the reactivate endpoint.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `kid` | string | API key ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/apikeys/KEY_ID/revoke' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true,
  "key": {
    "id": "0f1e2d3c4b5a6978",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "he3",
    "prefix": "4f8a1c2e",
    "role": "Clerk",
    "title": "Administrator",
    "userId": "7f3a…",
    "scopes": null,
    "revoked": true,
    "createdAt": "2026-12-20T10:00:00Z",
    "status": "deactivated",
    "canReactivate": true
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Deactivated |
| `403` | Only an Admin can manage API keys, or an API key was used (code `session_required`) |
| `404` | No such key in this business, or it was deleted |

### POST /v1/businesses/{id}/apikeys/{kid}/reactivate

**Turn a deactivated API key back on** · Auth: Session (browser)

Admin only. The key works again with the same secret. A key that was stopped because the account that created it was disabled stays off and cannot be turned back on; create a new key instead.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `kid` | string | API key ID. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/apikeys/KEY_ID/reactivate'   -b cookies.txt -c cookies.txt   -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true,
  "key": {
    "id": "0f1e2d3c4b5a6978",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "he3",
    "prefix": "4f8a1c2e",
    "role": "Clerk",
    "title": "Administrator",
    "userId": "7f3a…",
    "scopes": null,
    "revoked": false,
    "createdAt": "2026-12-20T10:00:00Z",
    "status": "active",
    "canReactivate": false
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Turned back on |
| `400` | The active API key limit is reached (code `api_key_limit`) |
| `403` | Only an Admin can manage API keys, or an API key was used (code `session_required`) |
| `404` | No such key in this business, or it was deleted |
| `409` | The key was stopped when its owner's account was disabled, so it stays off |

### DELETE /v1/businesses/{id}/apikeys/{kid}

**Delete an API key for good** · Auth: Session (browser)

Admin only. The key stops working at once, is removed from the list, and can never work again. This cannot be undone. If you only want to pause a key, deactivate it instead.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `kid` | string | API key ID. |

Example request:

```bash
curl -X DELETE 'https://s.thought.bz/v1/businesses/BUSINESS_ID/apikeys/KEY_ID'   -b cookies.txt -c cookies.txt   -H 'X-CSRF-Token: CSRF_TOKEN'
```

Example response:

```json
{
  "ok": true
}
```

| Status | Meaning |
|---|---|
| `200` | Deleted |
| `403` | Only an Admin can manage API keys, or an API key was used (code `session_required`) |
| `404` | No such key in this business, or it was already deleted |

### PATCH /v1/businesses/{id}/apikeys/{kid}

**Rename an API key** · Auth: Session (browser)

Admin only. Changes only the name shown for the key, active or deactivated. The key itself, its role, owner and status stay the same, so anything using the key keeps working. The name is trimmed, must not be empty, can be up to 80 characters, and cannot contain line breaks or other hidden characters. On the Signing.co.za website, use the Edit button next to a key's name on the API Keys tab.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |
| `kid` | string | API key ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `name` | string | The new name for the key. |

Example request:

```bash
curl -X PATCH 'https://s.thought.bz/v1/businesses/BUSINESS_ID/apikeys/KEY_ID' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"name": "he3 sync"}'
```

Example response:

```json
{
  "ok": true,
  "key": {
    "id": "0f1e2d3c4b5a6978",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "name": "he3 sync",
    "prefix": "4f8a1c2e",
    "role": "Clerk",
    "title": "Administrator",
    "userId": "7f3a\u2026",
    "scopes": null,
    "revoked": false,
    "createdAt": "2026-12-20T10:00:00Z",
    "status": "active",
    "canReactivate": false
  }
}
```

| Status | Meaning |
|---|---|
| `200` | Renamed |
| `400` | The name is empty, longer than 80 characters, or contains hidden characters |
| `403` | Only an Admin can manage API keys, or an API key was used (code `session_required`) |
| `404` | No such key in this business, or it was deleted |

<a id="webhooks"></a>

## Webhooks

Webhook endpoints can be registered and listed today, and each registration returns a secret once. Today the backend does not yet send outbound webhook requests, so no delivery payload or signature header is defined yet. Until delivery is live, check progress by polling GET /v1/businesses/{id}/packages/{pid} for the package status and GET /v1/businesses/{id}/packages/{pid}/audit for the audit trail.

### GET /v1/businesses/{id}/webhooks

**List webhook endpoints** · Auth: API key or session

Admin only. Secrets are not returned.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Example request:

```bash
curl -X GET 'https://s.thought.bz/v1/businesses/BUSINESS_ID/webhooks' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY'
```

Example response:

```json
{
  "webhooks": [
    {
      "id": "aa11bb22cc33dd44",
      "businessId": "b1c2d3e4f5a6b7c8d9e0",
      "url": "https://example.co.za/hooks/signing",
      "events": [],
      "createdAt": "2026-12-20T10:00:00Z"
    }
  ]
}
```

| Status | Meaning |
|---|---|
| `200` | Webhooks |
| `403` | Only an Admin can manage webhooks |

### POST /v1/businesses/{id}/webhooks

**Register a webhook endpoint** · Auth: API key or session

Admin only. Stores the URL and events and returns a signing secret once.

Path parameters:

| Name | Type | Description |
|---|---|---|
| `id` | string | Business ID. |

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `url` | string | HTTPS endpoint to receive events. |
| `events` | string[] | Event names to subscribe to. |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/businesses/BUSINESS_ID/webhooks' \
  -H 'Authorization: Bearer sk_YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"url": "https://example.co.za/hooks/signing", "events": []}'
```

Example response:

```json
{
  "webhook": {
    "id": "aa11bb22cc33dd44",
    "businessId": "b1c2d3e4f5a6b7c8d9e0",
    "url": "https://example.co.za/hooks/signing",
    "events": [],
    "createdAt": "2026-12-20T10:00:00Z"
  },
  "secret": "5d41402abc4b…(shown once)"
}
```

| Status | Meaning |
|---|---|
| `200` | Registered |
| `403` | Only an Admin can manage webhooks |

> See the Webhooks section: outbound delivery is not active in the current release.

<a id="seal"></a>

## Sealing

Today, when everyone has signed, Signing.co.za makes a new PDF on its server. The finished PDF contains the full signed agreement, the client's filled-in details, their initials and signatures, any business countersignature, and a signing record on the last page listing the SHA-256 fingerprint of the document as sent and the SAST audit trail. No certificate is applied, and the PDF is not encrypted or locked, so the file itself does not show a later change. The SHA-256 fingerprint of this PDF is written in the audit trail, which you can read with GET /v1/businesses/{id}/packages/{pid}/audit. A certificate seal that shows any later change is planned.

### POST /v1/seal/hash

**Sign a SHA-256 digest** · Auth: Public

Low-level helper. It signs a 32-byte SHA-256 digest given as 64 hex characters and returns the SHA-256 hash of that signature, as hex. It does not return the signature itself, and it does not return or seal a PDF. Rate-limited per IP.

Request body (JSON):

| Field | Type | Description |
|---|---|---|
| `hash` | string | 64 hex characters (32 bytes). |

Example request:

```bash
curl -X POST 'https://s.thought.bz/v1/seal/hash' \
  -b cookies.txt -c cookies.txt \
  -H 'X-CSRF-Token: CSRF_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"hash": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}'
```

Example response:

```json
{
  "signature": "a3f1…"
}
```

| Status | Meaning |
|---|---|
| `200` | SHA-256 hash of the signature, as hex |
| `400` | Hash missing or not 64 characters |
| `429` | Too many requests |
| `500` | Signer unavailable |

> Today, when everyone has signed, Signing.co.za makes a new PDF on its server. The finished PDF contains the full signed agreement, the client's filled-in details, their initials and signatures, any business countersignature, and a signing record on the last page listing the SHA-256 fingerprint of the document as sent and the SAST audit trail. No certificate is applied, and the PDF is not encrypted or locked, so the file itself does not show a later change. The SHA-256 fingerprint of this PDF is written in the audit trail, which you can read with GET /v1/businesses/{id}/packages/{pid}/audit. A certificate seal that shows any later change is planned.

<a id="webhooks-guide"></a>

## Webhooks

Webhook endpoints can be registered and listed today, and each registration returns a secret once. Today the backend does not yet send outbound webhook requests, so no delivery payload or signature header is defined yet. Until delivery is live, check progress by polling GET /v1/businesses/{id}/packages/{pid} for the package status and GET /v1/businesses/{id}/packages/{pid}/audit for the audit trail.

- Register: `POST /v1/businesses/{id}/webhooks` with `{ "url": "https://example.co.za/hooks/signing", "events": [] }` (Admin). The response includes `secret` once.
- List: `GET /v1/businesses/{id}/webhooks` (Admin).
- Signature verification: no signature header is emitted today because nothing is delivered yet. When delivery goes live, this page will document the exact header and algorithm.

## embed.js

Add the signing widget to any web page. When a visitor opens it, it shows the signing page `https://signing.co.za/s/<code>` in a modal iframe.

```html
<script src="https://signing.co.za/embed.js"></script>
<button id="sign">Review &amp; sign</button>
<script>
  document.getElementById('sign').addEventListener('click', function () {
    SigningWidget.open('Qm7xK2pL9vTa', {
      onComplete: function (event) {
        // event = { type: 'signing.completed', code: 'Qm7xK2pL9vTa' }
        console.log('Signed', event.code);
      }
    });
  });
</script>
```

| API | Description |
|---|---|
| `SigningWidget.open(code, options)` | Opens the modal. `code` must be 12 to 16 letters/digits (short codes are 12); otherwise it throws `Provide a 12 to 16 character signing code.` Returns `{ close }`. |
| `options.onComplete(event)` | Called when the signing page posts `{ type: 'signing.completed', code }` after the signer completes. Only messages from the embed.js origin are accepted. The modal then closes. |
| `close()` | Closes the modal without completing. |

Clicking the dark overlay also closes the modal. The iframe origin is taken from the `embed.js` script URL, defaulting to https://signing.co.za.

## Schemas

### Package status values

| Value | Meaning |
|---|---|
| `draft` | Created, not yet sent. |
| `sent` | Sent; short link active. |
| `half-signed` | The client has started applying marks. |
| `pending_review` | Client finished; waiting for a business countersignature. |
| `signed` | Completed and sealed. |
| `declined` | Declined by the business. |
| `cancelled` | Reserved status value. |

### Roles

| Value | Meaning |
|---|---|
| `Admin` | Full control: settings, members, API keys, webhooks, restore. |
| `Manager` | Edits templates and can send packages. |
| `Filer` | Can view all documents and move them to trash. |
| `Clerk` | Creates and sees own documents and documents visible to its Title. |

### Audit actions

drafted, sent, resent, viewed, downloaded, consented, field_filled, initialled_box, signed_box (each also with a _bulk suffix when applied to all boxes), client_completed, pending_review, auto_signed, countersigned, sealed, downloaded_signed_pdf, declined, deleted, restored.

Each audit event carries `prevHash` and `hash`, forming a SHA-256 hash chain per package.

### Member status

`active`, `paused`, `removed`.

Full object shapes (Business, Member, Template, Field, Package, AuditEvent, APIKey, Webhook) are in https://signing.co.za/openapi.json under `components.schemas`.

---

## Signing, Password Proof, and Disable Account Updates

### Finished signed PDF
When all required parties have signed, Signing.co.za renders the finished PDF on its server from the immutable package snapshot captured at send time. The PDF contains the full signed agreement, filled-in client and company values (with dates formatted such as `25 December 2026`), drawn/uploaded/typed client signatures and initials, per-page corner initials when required, any business countersignature, and a Signing Record on the last page showing the true agreement page count, the SHA-256 fingerprint of the document as sent (`frozen.pdf`), and the SAST audit trail in plain English with human field labels. There is no certificate-based digital seal yet.

### Public signing endpoints
PIN-protected links require the PIN in the `X-Signing-Pin` HTTP header or in the JSON `pin` field on POST requests. URL query PINs are rejected.
- `GET /api/v1/sign/{code}`: returns `{ "package", "templates", "documents", "values", "marks", "business" }`. Legacy pre-snapshot packages return `410 Gone` with `code: "legacy_package"`.
- `GET /api/v1/sign/{code}/document.pdf`: returns the PDF for the signer. Once the package is signed, this is the finished signed PDF. While the client has signed and the package is waiting for the business signature (pending_review), it is a copy made on request, with the client's saved details and signature filled in, which says on the page that the client has signed, the business has not signed yet, and it is not the final document (file name not-final-waiting-for-company-signature.pdf). Before the client finishes, and after a decline, it is the PDF exactly as it was sent. Add `?original=1` to get the PDF exactly as it was sent, in any state. The response header `X-Signing-Pdf-Kind` says which one you got: signed, waiting or sent. The same PIN rules apply.
- `POST /api/v1/sign/{code}/marks` and `/marks/all`: require `imagePng` (`data:image/png;base64,...`), accept `method` `"draw"` (or `"drawn"`), `"upload"` (or `"uploaded"`), or `"typed"`, and reject client-supplied `imageKey`.

### Password change (`POST /api/v1/auth/password`)
Request fields: `password` (min 10 chars), `currentPassword`, `code` (2FA), `forgot`. Response: `{ "ok": true, "otherSessionsEnded": <number> }`. Error codes: `session_required` (403), `2fa_required` (400), `2fa_invalid` (400), `current_password_required` (400), `current_password_wrong` (400), `email_link_required` (400), `too_many_tries` (429).

### Disable and re-enable account
- `GET /api/v1/auth/account/disable`
- `POST /api/v1/auth/account/disable` (error codes: `session_required`, `2fa_pending`, `confirm_required`, `2fa_required`, `2fa_invalid`, `current_password_required`, `current_password_wrong`, `email_link_required`, `too_many_tries`, `last_admin`, `busy`)
- `POST /api/v1/auth/account/re-enable/request`
- `GET /api/v1/auth/account/re-enable/{token}`
- `POST /api/v1/auth/account/re-enable`

## Separate PDFs Per Agreement (Multi-Agreement Packages)

When a package contains 2 or more agreements and is sent after this release, each agreement gets its own PDF:

- **As sent**, **waiting for business signature** (generated on request with `X-Signing-Pdf-Kind: waiting`), and **finished signed PDF** (all-or-nothing atomic sealing with its own stored SHA-256 hash).
- Each finished PDF has its own page numbers (`Page 1 of N` for that agreement), its own signatures, initials and business signature where that agreement has them, and its own Signing Record last page naming the agreement, the package and the signers.
- Single-agreement packages and packages sent before this release are unchanged.

### Team endpoints

- `GET /v1/businesses/{id}/packages/{pid}/documents`: returns `separateDocumentPdfs`, `kind`, `zipPath`, and `documents[]` (1-based `index`, `templateId`, `name`, `filename`, `pdfHash`, `signedHash`, `signedPdfAvailable`, `pdfPath`).
- `GET /v1/businesses/{id}/packages/{pid}/documents/{n}/pdf`: downloads 1-based agreement `n`'s PDF. Supports `?original=1` and `?download=1`. Sets `X-Signing-Pdf-Kind` (`sent`, `waiting`, or `signed`) and `X-Signing-Pdf-Scope: document`. Returns `409` (`code: "combined_pdf_only"`) for pre-release multi-agreement packages.
- `GET /v1/businesses/{id}/packages/{pid}/documents.zip`: downloads a ZIP archive of all agreements' PDFs (supports `?original=1`).

### Public signing endpoints

Same `X-Signing-Pin`, trash, expiry and rate-limit checks as `GET /v1/sign/{code}/document.pdf`:

- `GET /v1/sign/{code}/documents/{n}/pdf`: downloads 1-based agreement `n`'s PDF (`?original=1`, `?download=1`).
- `GET /v1/sign/{code}/documents.zip`: downloads a ZIP archive of all agreements' PDFs (`?original=1`).

### Existing package-level PDF endpoints

`GET /v1/businesses/{id}/packages/{pid}/pdf` and `GET /v1/sign/{code}/document.pdf` keep working for all packages. On multi-agreement packages they return a combined PDF containing all agreements (with `X-Signing-Pdf-Scope: combined`) so existing callers never silently receive only one agreement.


## Clients

Per-business client directory gathered automatically from packages (answers collected only after client submission) or added by hand. Signatures, initials, PINs, OTPs and IP addresses are never stored on client records. Sensitive fields (ID, passport, tax, bank numbers) stay masked until revealed and are never sent to AI. AI organizing of client data is off until a signed-in Admin of that business opts in. The permission applies only to that business. An API key cannot grant this consent.

- `GET /v1/businesses/{id}/clients` - List or search clients (`q`, `status`, `kind`, `tag`, `ai=1`, `cursor`, `limit`). All roles (Admin, Manager, Filer, Clerk) can search active clients; `status=hidden` is Admin only. `ai=1` runs only after the Admin opt-in; otherwise `aiStatus` is `opt_in_required`.
- `POST /v1/businesses/{id}/clients` - Add a client by hand (`displayName` required; Admin, Manager and Clerk; Filer is 403). Records the creator.
- `POST /v1/businesses/{id}/clients/sync` - Backfill clients from existing packages (idempotent, read-only on packages).
- `GET /v1/businesses/{id}/clients/suggestions` - Get tidy, duplicate and tag suggestions (`ai=1` for optional Gemini ideas). AI ideas run only after the Admin opt-in.
- `GET /v1/businesses/{id}/clients/ai-organize` - Read whether AI organizing of this business's client data is on. Off and undecided by default.
- `PATCH /v1/businesses/{id}/clients/ai-organize` - Turn AI organizing on or off. Signed-in Admin session only. An API key is refused. Body: `enabled`, and `confirmedPermission` must be true to turn it on. Records who changed it and when.
- `GET /v1/businesses/{id}/clients/organize` - Simple summary, same-business record comparisons, and auto-complete suggestions that reuse details this business already holds. Empty while the opt-in is off.
- `GET /v1/businesses/{id}/clients/tidy-report` - Get the weekly AI tidy report filtered to the clients the caller can see (runs at most once every 7 days within the Clients AI budget share, and only after the Admin opt-in).
- `POST /v1/businesses/{id}/clients/tidy/undo` - Undo a weekly AI tidy formatting or merge change (`changeId`; Admin only).
- `GET /v1/businesses/{id}/clients/{clientId}` - View client details, masked sensitive fields, linked agreements, merge snapshots and history.
- `PATCH /v1/businesses/{id}/clients/{clientId}` - Update client details (Admin and Manager for any client; Clerk for clients they created; Filer is 403). Earlier values are preserved.
- `POST /v1/businesses/{id}/clients/{clientId}/reveal` - Reveal one masked sensitive field (logged).
- `POST /v1/businesses/{id}/clients/{clientId}/merge` - Combine a duplicate client into this client (Admin and Manager for any clients; Clerk only when they created both clients; Filer is 403; undoable).
- `POST /v1/businesses/{id}/clients/{clientId}/undo-merge` - Undo a merge (Admin and Manager; Clerk for own-client merges; blocked if source was POPIA-removed).
- `POST /v1/businesses/{id}/clients/{clientId}/hide` - Soft-delete (hide) a client record (Admin and Manager for any client; Clerk for clients they created; Filer is 403; logged).
- `POST /v1/businesses/{id}/clients/{clientId}/undelete` - Restore a hidden client record to active (Admin only; logged).
- `GET /v1/businesses/{id}/clients/{clientId}/export` - Export a client's data as JSON (Admin/Manager).
- `DELETE /v1/businesses/{id}/clients/{clientId}` - Permanently remove a client record under POPIA (Admin/Manager). Scrubs personal details from the record, history, merge snapshots and merged targets without altering any signed agreements or PDFs.
- `POST /v1/businesses/{id}/packages` also accepts optional `clientId` / `clientIds` to link a saved client and auto-fill blank client name, email and phone.


## Business handles, template permalinks and public library

- `PATCH /v1/businesses/{id}`: accepts optional `handle` (3 to 30 lowercase letters, numbers or single hyphens; Admin only). Renaming a handle keeps the old handle as a 301 redirect.
- `GET /v1/businesses/{id}/handle-check?handle={handle}`: checks whether a business handle is valid and available (Admin only).
- `PATCH /v1/businesses/{id}/templates/{tid}/permalink`: sets or clears `handle` (2 to 80 chars, unique per business) and toggles `publicProfile` ("List on public profile", requires both business handle and template handle; works on both draft and published templates).
- `GET /v1/public/doc/{segment}`: public read-only endpoint. Resolves a business handle (listing published public templates), an old business handle (returns redirect), or a published template's private `publicId` (returns redirect when both handles exist, otherwise returns the read-only template).
- `GET /v1/public/doc/{business}/{template}`: public read-only template preview by permalink.
- `POST /v1/public/doc/copy`: authenticated endpoint. Copies a published template (never a package) into `businessId` as an unpublished draft, enforcing the business's active template limit (100).
- `GET /v1/public/lib.md`: AI-readable Markdown catalogue of the Thought (Pty) Ltd free agreement library.
- `POST /v1/public/lib/ask`: public Helper AI box endpoint on `/lib` (rate-limited per IP; suggests closest templates or logs a template request).
