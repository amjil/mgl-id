# mgl-id (Go)

Greenfield rewrite of the OIDC / account center. Plan: [`docs/go-rewrite.md`](docs/go-rewrite.md).

Current status: **M4 partially complete** (revoke/introspect, TOTP MFA, authorized-app revocation, CSRF, JWKS key-rotation CLI, account-deletion grace period, **River background jobs + SMTP**; OAuth tokens / authorize codes persist in Postgres).

## Front-end dependencies (sibling checkouts)

UI shell and IME come from sibling packages; copy is Traditional Mongolian (not Chinese):

- `../mgl-common-ui.js`
- `../mgl-web-ime` (falls back to `../mgl-xamt-app/assets/vendor/mgl-web-ime` if `dist` is missing)

```bash
make vendor-ui
```

## Local run

```bash
export GOPROXY=https://goproxy.cn,direct
go mod tidy
export DATABASE_URL='postgres://amjil@localhost:5432/mgl_id_go?sslmode=disable'
export FOSITE_GLOBAL_SECRET='local-dev-secret-at-least-32-bytes-long'
export AUTO_MIGRATE=true
export AUTO_SEED=true
# optional: export ADMIN_PASSWORD='your-long-password'
export MGL_ID_ISSUER=http://100.64.0.8:4004
export HTTP_ADDR=:4004
make run
```

Step by step:

```bash
make migrate
make seed   # prints admin + Xamt/Nomio/Dev credentials
make run
```

Key rotation (set `OIDC_RSA_PRIVATE_KEY_FILE` first; restart the process after rotating):

```bash
export OIDC_RSA_PRIVATE_KEY_FILE=/var/lib/mgl-id/oidc.pem
make rotate-signing-key
# Old public keys remain in JWKS for JWKS_OVERLAP_SECONDS (default 3600)
```

### Routes

| Area | Paths |
| --- | --- |
| Auth / account | `/login` `/register` `/account` … |
| OIDC | discovery / JWKS / authorize / token / userinfo / **revoke** / **introspect** |
| Account | `/account/security` (MFA) `/account/applications` (revoke consent) `/account/privacy` (grace-period delete) `/account/verify-email` `/mfa` (login challenge) |
| CSRF | `GET /api/v1/csrf-token`; form `_csrf_token` / header `X-CSRF-Token` |
| Admin | `/admin` `/admin/users` `/admin/registrations` `/admin/audit` `/admin/clients` |
| Dev callback | `/dev/callback` |

Smoke: `CLIENT_ID=... CLIENT_SECRET=... python3 scripts/smoke_oidc.py`

OAuth authorize codes / access / refresh / PKCE / OIDC sessions live in `oauth_sessions` (migration `00006_oauth_sessions.sql`); tokens survive process restarts.

## Switching relying parties (Xamt / Nomio)

The Go service uses a new issuer and new client credentials — **not compatible** with old Boruta cookies/tokens. Switch steps:

1. Run `make seed` on the Go service and note each client’s `id` / `secret` (or copy after rotating at `/admin/clients`).
2. Confirm `redirect_uri` is on that client’s allowlist (override with `XAMT_REDIRECT_URIS` / `NOMIO_REDIRECT_URIS`, then re-seed/sync).
3. Configure the relying app:

```bash
export MGL_ID_ENABLED=true
export MGL_ID_ISSUER=<Go issuer, e.g. http://100.64.0.8:4004>
export MGL_ID_CLIENT_ID=<id printed by seed>
export MGL_ID_CLIENT_SECRET=<secret printed by seed>
```

4. Cut over: stop the old Elixir `mix phx.server`, start Go with `make run` (same port, or update the relying-party issuer).

In development, `http://` redirects are allowed to localhost, RFC1918 private networks, and Tailscale CGNAT (`100.64.0.0/10`, e.g. `http://100.64.0.8:4002/...`). Public `http` redirects are still rejected.
5. Users must register/log in again (wipe-DB strategy); old passwords are not migrated.

## Environment variables

| Variable | Default | Notes |
| --- | --- | --- |
| `HTTP_ADDR` | `:4004` | Listen address |
| `MGL_ID_ISSUER` | `http://100.64.0.8:4004` | OIDC issuer |
| `DATABASE_URL` | (empty) | Postgres |
| `FOSITE_GLOBAL_SECRET` | random | ≥32 chars; must be fixed in production |
| `OIDC_RSA_PRIVATE_KEY` / `_FILE` | generated at startup | Persist RSA PEM in production |
| `ADMIN_USERNAME` | `admin` | Initial admin |
| `ADMIN_EMAIL` | `admin@localhost` | Initial admin email |
| `ADMIN_PASSWORD` | `admin-change-me-now` | Applied only on create; ≥12 |
| `AUTO_MIGRATE` | `false` | Run goose up on start |
| `AUTO_SEED` | `false` | Seed admin + clients on start |
| `SECURE_COOKIE` | `false` | Prefer `true` in production |
| `APP_ENV` | `development` | Environment name |
| `DELETION_GRACE_DAYS` | `14` | Account deletion grace period (days before hard DELETE) |
| `JWKS_OVERLAP_SECONDS` | `3600` | How long old public keys stay in JWKS after rotation |
| `REGISTRATION_REVIEW_MODE` | `conditional` | `conditional` / `always` / `never` (manual registration review) |
| `OIDC_RSA_PRIVATE_KEY_FILE` | (empty) | Persistent RSA PEM path; rotation CLI writes here |
| `SMTP_HOST` | (empty) | Set to enable real SMTP; empty uses LogMailer |
| `SMTP_PORT` | `587` | SMTP port (465 implies SSL) |
| `SMTP_USERNAME` / `SMTP_PASSWORD` | (empty) | SMTP auth |
| `SMTP_FROM` | `noreply@id.amjil.net` | From address |
| `SMTP_TLS` | `starttls` | `starttls` / `ssl` / `none` |

### Mail and River

- Password-reset and similar mail go through the River `mailers` queue (`deliver_email`); workers call SMTP/LogMailer.
- Periodic job `cleanup_expired` (hourly, also on startup): purge grace-period deletions, expired JWKS, expired sessions/reset tokens/link initiations.
- `make migrate` / startup runs the River schema migrate; `/health/ready` requires DB + River ready.

```bash
export SMTP_HOST=smtp.example.com
export SMTP_PORT=587
export SMTP_USERNAME=...
export SMTP_PASSWORD=...
export SMTP_FROM=noreply@id.amjil.net
```
