---
title: "Admin Endpoints"
description: "Admin portal management APIs (auth, branding, assets, remote profiles)"
category: "reference"
order: 7
audience: ["developers"]
---

# Admin Endpoints

Endpoints for admin portal authentication, branding, asset management, and remote profile management.

## Authentication

### POST /admin/login

Authenticates an admin user.

**Authentication:** None

**Request:**
```json
{
  "email": "admin@localhost",
  "password": "<replace-at-deploy>",
  "totp_code": "123456"
}
```

`totp_code` is an authenticator-app code or a recovery code. Omit it on the
first attempt; when two-factor authentication is on, a correct password
returns `failed_precondition` and the client asks for the code.

**Response:**
```json
{
  "authenticated": true,
  "email": "admin@localhost",
  "reset_enabled": false
}
```

Sets session cookie for subsequent requests.

**Errors:**
- `401 Unauthorized` / `unauthenticated` - Invalid credentials or wrong two-factor code
- `failed_precondition` - Password accepted; two-factor code required
- `429` / `resource_exhausted` - Too many failures for this email (5 / 15 min) or client IP (20 / 15 min)

---

### Two-factor authentication

All require an admin session except `reset`. Sensitive operations additionally
require recent administrator reauthentication; clients should handle the
stable `admin_reauthentication_required` reason by calling the reauthentication
procedure and retrying once.

`POST /landing_page_business_suite.v1.AdminAuthService/Reauthenticate` verifies
the current password and TOTP or recovery code for the current admin session.

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/admin/mfa` | `{enabled, enabled_at, recovery_codes_left, enrollment_in_progress}` |
| POST | `/admin/mfa/enroll` | Start setup; returns `{secret, otpauth_uri}` shown once. Login policy is unchanged until confirmed |
| POST | `/admin/mfa/confirm` | `{code}` → turns two-factor on and returns ten one-use `recovery_codes` |
| POST | `/admin/mfa/disable` | `{code}` (authenticator or recovery code) → turns two-factor off |
| POST | `/admin/mfa/recovery-codes` | `{code}` → replaces all recovery codes |
| POST | `/admin/mfa/reset` | `{email}`; **scoped local recovery principal or temporary legacy service-secret overlap** (browser sessions are refused). Operator recovery for a lost authenticator and lost recovery codes; the CLI wraps it as `landing-page-business-suite admin-mfa-reset --email <email>` |
| POST | `/admin/admin-credentials/reset` | `{email, new_password?, new_email?}`; **scoped local recovery principal or temporary legacy service-secret overlap** (browser sessions are refused). Operator recovery for a locked-out administrator. Updates the stored bcrypt hash, mirrors the new password into the `admin-default-password` authority value so a restart cannot revert it, revokes the account's sessions, and records a security event. The password is never echoed. |

Secrets are sealed with the generated `admin-mfa-encryption-key` ring;
recovery codes are stored as bcrypt hashes.

The service-principal recovery endpoints are the only `/admin/*` mutating
surfaces besides downloads, API keys, Stripe settings, and remote-profile
write-through that may cross a stored remote-profile session; the allowlist is
exact and server-enforced (`remoteProfileProxyAllowlist`).

---

### GET /admin/auth/delivery

Customer sign-in email outcomes for the last 24 hours:
`{window_hours, delivery, delivery_24h: {sent, failed, delivered, bounced, deferred, dropped, last_error, last_webhook_event}}`.

**Authentication:** Admin session or metrics reader token

### GET /admin/auth/email-readiness

Returns read-only From-domain, alignment, SPF, DKIM, DMARC, and signed-webhook
readiness checks. Statuses are `pass`, `warn`, or `fail`; DNS and provider
settings are never modified.

**Authentication:** Admin session required. CLI: `landing-page-business-suite admin-email-readiness`.

### GET /admin/provider-credentials

Returns the cached verdicts of the hourly provider-credential verification:
`{results: [{provider, capability, status, detail, checked_at}]}` where status
is `pass`, `fail`, `not_configured` or `unknown` (the provider could not be
reached). Providers are `sendgrid`, `smtp` and `stripe`.

Presence is not usability, so these are authentication attempts rather than
configuration reads: SendGrid is asked for the key's scopes, the relay is asked
to accept a login over TLS and then quits, and Stripe is asked for its account
after its key mode is compared with the declared mode. Nothing is sent and
nothing is created, and a detail never contains a credential value.

**Authentication:** Admin session required.

### POST /admin/auth/delivery-probe

Accepts `{to}` and sends a sign-in email tagged with probe context. The CLI
prints the request ID and polls normalized provider status for up to five
minutes. This proves provider acceptance and mailbox-server delivery, not inbox
placement.

**Authentication:** Admin session required.

---

### POST /admin/logout

Logs out the current admin session.

**Authentication:** Admin session required

**Response:**
```json
{
  "success": true,
  "message": "Logged out"
}
```

---

### GET /admin/session

Checks if current session is valid.

**Authentication:** None (returns auth status)

**Response:**
```json
{
  "authenticated": true,
  "email": "admin@localhost",
  "reset_enabled": false
}
```

Or when not authenticated:
```json
{
  "authenticated": false,
  "email": null,
  "reset_enabled": false
}
```

---

### GET /admin/profile

Returns the authenticated admin profile and whether defaults are still in use.

**Authentication:** Admin session required

**Response:**
```json
{
  "email": "admin@localhost",
  "is_default_email": true,
  "is_default_password": true
}
```

---

### PUT /admin/profile

Updates the admin email and/or password. `current_password` is required for all changes.

**Authentication:** Admin session required

**Request (update email):**
```json
{
  "current_password": "changeme123",
  "new_email": "owner@example.com"
}
```

**Request (update password):**
```json
{
  "current_password": "changeme123",
  "new_password": "StrongerPass123!"
}
```

**Response:**
```json
{
  "email": "owner@example.com",
  "is_default_email": false,
  "is_default_password": false
}
```

**Errors:**
- `400 Bad Request` - Missing fields or weak password
- `401 Unauthorized` - Current password invalid
- `409 Conflict` - Email already in use

---

## Remote Profiles

Remote profiles let the admin UI/CLI manage a deployed LPBS instance by storing an encrypted
`admin_session` cookie and proxying allowlisted admin requests. Remote sessions are encrypted
at rest using the independent credential-authority-backed
`remote-profile-encryption-key` ring.

### GET /admin/remote-profiles

Lists configured remote profiles.

**Authentication:** Admin session required

**Response:**
```json
{
  "profiles": [
    {
      "id": 1,
      "tag": "prod",
      "label": "Production",
      "api_base": "https://example.com/api/v1",
      "connector_id": "b88495f9f4c14e5c90183f5f6f8d0b2a",
      "remote_session_id": "af9d9f4b...",
      "status": "active",
      "has_session": true,
      "session_expires_at": "2026-02-04T18:15:00Z",
      "last_login_at": "2026-02-04T17:15:00Z",
      "last_used_at": "2026-02-04T17:45:00Z",
      "created_by": 1,
      "created_at": "2026-02-04T17:00:00Z",
      "updated_at": "2026-02-04T17:45:00Z"
    }
  ]
}
```

---

### POST /admin/remote-profiles

Creates a new remote profile.

**Authentication:** Admin session required

**Request:**
```json
{
  "tag": "prod",
  "label": "Production",
  "api_base": "https://example.com/api/v1"
}
```

**Notes:**
- `api_base` must end with `/api/v1` (the remote LPBS API base)
- HTTPS is required in production environments

**Response:** Remote profile object (see list response)

**Errors:**
- `409 Conflict` - Tag already exists
- `400 Bad Request` - Invalid tag or api_base

---

### PUT /admin/remote-profiles/{id}

Updates a remote profile.

**Authentication:** Admin session required

**Request (partial fields allowed):**
```json
{
  "label": "Production (VPS)",
  "api_base": "https://example.com/api/v1"
}
```

**Response:** Updated remote profile object

---

### DELETE /admin/remote-profiles/{id}

Deletes a remote profile.

**Authentication:** Admin session required

**Response:**
```json
{
  "success": true
}
```

---

### POST /admin/remote-profiles/{id}/login

Logs in to the remote LPBS instance and stores the remote session cookie.

**Authentication:** Admin session required

**Request:**
```json
{
  "email": "admin@localhost",
  "password": "your-remote-admin-password"
}
```

**Response:** Updated remote profile object

**Errors:**
- `401 Unauthorized` - Remote credentials invalid

---

### POST /admin/remote-profiles/{id}/logout

Clears the stored remote session cookie.

**Authentication:** Admin session required

**Response:** Updated remote profile object

---

### POST /admin/remote-profiles/{id}/test

Validates the stored remote session.

**Authentication:** Admin session required

**Response:** Updated remote profile object

**Errors:**
- `401 Unauthorized` - Remote session expired

---

### GET /admin/remote-profiles/{id}/session-links

Returns "both sides" session visibility for one profile:
- local stored-session status (`has_session`, local status, expiry)
- remote-side sessions discovered on the connected LPBS deployment for this profile's connector id

**Authentication:** Admin session required

**Response:**
```json
{
  "profile_id": 1,
  "profile_tag": "prod",
  "connector_id": "b88495f9f4c14e5c90183f5f6f8d0b2a",
  "local_has_session": true,
  "local_status": "active",
  "local_session_expires_at": "2026-02-04T18:15:00Z",
  "remote_session_id": "af9d9f4b...",
  "remote_sessions": [
    {
      "session_id": "af9d9f4b...",
      "admin_email": "admin@localhost",
      "connector_id": "b88495f9f4c14e5c90183f5f6f8d0b2a",
      "profile_tag": "prod",
      "origin": "lpbs-local",
      "created_at": "2026-02-04T17:15:00Z",
      "last_activity": "2026-02-04T17:45:00Z",
      "expires_at": "2026-02-11T17:15:00Z"
    }
  ]
}
```

---

### POST /admin/remote-profiles/{id}/remote-revoke

Revokes all remote-side sessions linked to this profile connector, then clears the local stored session.

**Authentication:** Admin session required

**Response:** Same shape as `GET /admin/remote-profiles/{id}/session-links`

---

### GET /admin/remote-profile-sessions

Lists incoming connector sessions on the current LPBS instance (this is what the deployed LPBS uses to show and revoke remote-profile logins).

**Authentication:** Admin session required

**Query params:**
- `connector_id` (optional): filter to one connector

**Response:**
```json
{
  "sessions": [
    {
      "session_id": "af9d9f4b...",
      "admin_email": "admin@localhost",
      "connector_id": "b88495f9f4c14e5c90183f5f6f8d0b2a",
      "profile_tag": "prod",
      "origin": "lpbs-local",
      "created_at": "2026-02-04T17:15:00Z",
      "last_activity": "2026-02-04T17:45:00Z",
      "expires_at": "2026-02-11T17:15:00Z",
      "ip_address": "203.0.113.10",
      "user_agent": "LPBS-RemoteProfile/1 connector_id=..."
    }
  ]
}
```

---

### DELETE /admin/remote-profile-sessions/{session_id}

Revokes one incoming connector session on the current LPBS instance.

**Authentication:** Admin session required

**Response:**
```json
{
  "success": true
}
```

---

### POST /admin/remote-profiles/{id}/proxy

Proxies an allowlisted remote admin request using the configured remote profile
authentication. Session profiles use the encrypted remote session cookie;
service profiles use the sealed destination service secret as a bearer token.

**Authentication:** Admin session required

**Request:**
```json
{
  "method": "POST",
  "path": "/admin/download-artifacts/commit",
  "query": { "bundle_key": "landing-page" },
  "headers": { "Content-Type": "application/json" },
  "body": {
    "artifact_id": 42,
    "app_key": "landing-suite",
    "platform": "windows"
  }
}
```

**Allowlisted paths (prefix match):**
- `/admin/download-storage`
- `/admin/download-artifacts`
- `/admin/download-assets`
- `/admin/download-components`
- `/admin/download-apps`

The proxy also permits these exact Connect settings procedures, always with
`POST` and the Connect protocol header:

- `/landing_page_business_suite.v1.AdministrationService/ListAPIKeys`
- `/landing_page_business_suite.v1.AdministrationService/CreateAPIKey`
- `/landing_page_business_suite.v1.AdministrationService/DeleteAPIKey`
- `/landing_page_business_suite.v1.AdministrationService/TestAPIKey`
- `/landing_page_business_suite.v1.AdministrationService/SetAPIKeyActive`
- `/landing_page_business_suite.v1.StripeSettingsService/GetStripeSettings`
- `/landing_page_business_suite.v1.StripeSettingsService/UpdateStripeSettings`
- `/landing_page_business_suite.v1.AppListReleaseService/PrepareAppList`
- `/landing_page_business_suite.v1.AppListReleaseService/PublishAppList`
- `/landing_page_business_suite.v1.AppListReleaseService/WithdrawApp`

Secret reveal procedures and arbitrary Connect methods remain unavailable. The
remote profile identifies the target; credentials are never returned by profile
reads or forwarded from caller headers.

**Response:** Pass-through status + body from remote LPBS

### POST /admin/download-components/register

Registers an already committed component archive with its detached
release-authority signature. The request includes `{artifact_id, platform,
entry}`. LPBS verifies the committed artifact's bundle, component ID, version,
size, SHA-256, content type, OS, and architecture before storing a free
component asset. LPBS does not sign component entries. The public catalog serves
all architecture variants; artifact retrieval selects one with
`/api/v1/components?id=<id>&os=<os>&arch=<arch>`.

**Authentication:** scenario-to-desktop deployment service principal, or an
admin session with recent authentication.

This endpoint is intended to be called through the deployment remote-profile
proxy after the release producer uploads and commits the archive.

An entry of kind `app` is a whole app that Vrooli can add. It is kept as a
release and never appears in the component catalog. People see it when a list
that names it is published.

### The list of apps

`AppListService.GetAppList` is public and cacheable. It returns the list exactly
as the release key signed it. LPBS never holds that key, so it can store and
serve the list but not change it.

| Step | Who | What |
|---|---|---|
| 1 | an administrator | gives the app a record with a name, a tagline and an icon, and `app_price` in its metadata: `included`, `in_your_plan` or `buy` |
| 2 | the release path | uploads the signed package and registers it (above) |
| 3 | the release path | `PrepareAppList`: the list that the records describe now, unsigned |
| 4 | the owner of the release key | `vrooli release-authority sign-app-list` |
| 5 | the release path | `PublishAppList`: refused with `aborted` when the records changed after step 3 |

An app without `app_price` is left off the list, and so is one that costs
something, because this site cannot tell yet who paid for it. Neither stops the
others: `PrepareAppList` names them in `left_out` with the reason. A paid app
cannot become free by an omission. `WithdrawApp` stops offering an app; people
who have it keep it. It also reaches people with the next published list.

A release is served at `/api/v1/apps/<id>/releases/<sha256>`, its file at
`.../file`. The file of an app that is not `included` answers 403. Older
releases stay available, because a published list names one until a newer list
is signed.

**Authentication** for steps 3 and 5 and for `WithdrawApp`: the
scenario-to-desktop deployment service principal, or an admin session with
recent authentication. To check a signature the site reads
`install/vrooli-release.pub` under `VROOLI_ROOT`, and refuses to publish when it
is not there.

---

## Branding

### GET /admin/branding

Returns full branding configuration.

**Authentication:** Admin session required

**Response:**
```json
{
  "site_name": "My Landing",
  "tagline": "Your tagline here",
  "logo_url": "/uploads/logo.png",
  "favicon_url": "/uploads/favicon.ico",
  "default_title": "My Landing - Home",
  "default_description": "Build amazing products with our platform",
  "theme_primary_color": "#F97316",
  "canonical_base_url": "https://example.com",
  "robots_txt": "User-agent: *\nAllow: /"
}
```

---

### PUT /admin/branding

Updates branding settings.

**Authentication:** Admin session required

**Request:**
```json
{
  "site_name": "My Landing",
  "tagline": "Your tagline",
  "logo_url": "/uploads/logo.png",
  "favicon_url": "/uploads/favicon.ico",
  "default_title": "My Landing - Home",
  "default_description": "...",
  "theme_primary_color": "#F97316",
  "canonical_base_url": "https://example.com",
  "robots_txt": "User-agent: *\nAllow: /"
}
```

**Response:**
```json
{
  "success": true,
  "message": "Branding updated"
}
```

---

### POST /admin/branding/clear-field

Clears a specific branding field (resets to default).

**Authentication:** Admin session required

**Request:**
```json
{
  "field": "logo_url"
}
```

**Response:**
```json
{
  "success": true,
  "message": "Field cleared"
}
```

---

## Variant SEO

### PUT /admin/variants/{slug}/seo

Updates SEO configuration for a variant.

**Authentication:** Admin session required

**Request:**
```json
{
  "title": "Custom Page Title",
  "description": "Custom meta description",
  "og_image_url": "/uploads/og-image.png",
  "canonical_url": "https://example.com/variant"
}
```

**Response:**
```json
{
  "success": true,
  "message": "SEO updated"
}
```

---

## Asset Management

### GET /admin/assets

Lists uploaded assets.

**Authentication:** Admin session required

**Response:**
```json
{
  "assets": [
    {
      "id": 1,
      "filename": "logo.png",
      "url": "/uploads/logo.png",
      "category": "logo",
      "alt_text": "Company logo",
      "size_bytes": 24567,
      "mime_type": "image/png",
      "uploaded_at": "2024-01-15T10:30:00Z"
    }
  ]
}
```

---

### POST /admin/assets/upload

Uploads a new asset file.

**Authentication:** Admin session required

**Content-Type:** `multipart/form-data`

**Form Fields:**

| Field | Type | Description |
|-------|------|-------------|
| `file` | file | The file to upload |
| `category` | string | Optional: `logo`, `favicon`, `og_image`, `general` |
| `alt_text` | string | Optional: alt text for accessibility |

**Response:**
```json
{
  "id": 2,
  "url": "/uploads/new-image.png",
  "filename": "new-image.png"
}
```

**Example:**
```bash
curl -X POST http://localhost:3000/api/v1/admin/assets/upload \
  -H "Cookie: session=xxx" \
  -F "file=@logo.png" \
  -F "category=logo" \
  -F "alt_text=Company Logo"
```

---

### GET /admin/assets/{id}

Returns asset metadata.

**Authentication:** Admin session required

**Response:** Single asset object

---

### DELETE /admin/assets/{id}

Deletes an asset.

**Authentication:** Admin session required

**Response:**
```json
{
  "success": true,
  "message": "Asset deleted"
}
```

---

## Download Storage

Download bucket credentials are owned by the host credential authority. The
settings row stores only non-secret configuration; the API projects credential
values back as presence flags and never serializes them.

### GET /admin/download-storage

Returns the current storage settings. Non-secret fields fall back to deployment
defaults when unset (bucket `<bundle-key>-downloads`, region `us-east-1`,
prefix `artifacts`, signed URL TTL `900`), so the admin portal always opens with
a usable starting point that the operator may override.

**Authentication:** Admin session required

**Response:**
```json
{
  "settings": {
    "provider": "s3",
    "bucket": "business-suite-downloads",
    "region": "us-east-1",
    "endpoint": "",
    "force_path_style": false,
    "default_prefix": "artifacts",
    "signed_url_ttl_seconds": 900,
    "public_base_url": "",
    "access_key_id_set": true,
    "secret_access_key_set": true,
    "session_token_set": false,
    "credentials_from_authority": true,
    "settings_row_available": true,
    "access_key_id_state": "configured",
    "secret_access_key_state": "configured",
    "session_token_state": "missing",
    "credentials_source": "authority",
    "session_token_optional": true
  },
  "credentials_guide": {
    "identity": "vrooli/landing-page-business-suite",
    "bucket": "business-suite-downloads",
    "region": "us-east-1",
    "policy_name": "VrooliDeliveryBucketAccess",
    "policy_document": "{ ... }",
    "iam_users": { "local": "vrooli-lpbs-local", "production": "vrooli-lpbs-prod" },
    "steps": [ { "number": 1, "title": "Sign in to AWS", "detail": "..." } ],
    "warnings": [ "..." ],
    "local_commands": [ "vrooli credentials provision ..." ],
    "production_commands": [ "..." ],
    "rotation_steps": [ "..." ],
    "session_token_note": "...",
    "private_bucket_note": "..."
  }
}
```

The per-field `*_state` values are the canonical presence vocabulary:
`configured`, `missing`, `unavailable`, or `authority_error`. `unavailable` and
`authority_error` mean the authority could not answer; they must never be
treated as an absent credential. `credentials_guide` always carries the complete
AWS and Vrooli provisioning instructions for the configured bucket.

### PUT /admin/download-storage

Updates storage settings. Non-secret fields are persisted to
`download_storage_settings`.

**Authentication:** Admin session required

**Request:**
```json
{
  "provider": "s3",
  "bucket": "business-suite-downloads",
  "region": "us-east-1",
  "default_prefix": "artifacts",
  "signed_url_ttl_seconds": 900,
  "access_key_id": "AKIA...",
  "secret_access_key": "…"
}
```

`access_key_id`, `secret_access_key`, and `session_token` are **written through
to the host credential authority** (`vrooli/landing-page-business-suite`
`delivery-s3-*` fields); they are never stored in the settings row. An empty
string clears the stored value. Supplying a credential without an available
credential authority is rejected.

### POST /admin/download-storage/test

Runs the two-level delivery validation and returns a structured result. The
required access key ID and secret access key must be present, then the bucket is
proven to accept object **list, write, read, and delete** with a uniquely named
canary under the internal `.vrooli/healthchecks/<uuid>` prefix that is always
deleted. The bucket's region must agree with the configured region. A
discoverable bucket alone is not sufficient.

**Authentication:** Admin session required

**Success response (200):**
```json
{ "success": true, "validation": { "ready": true, "bucket": "vrooli-bucket", "region": "us-east-1", "latency_ms": 42 } }
```

**Failure response (non-2xx):** returns `error`, `error_type` (the stable
diagnostic code), and the full `validation` object, including
`validation.diagnostic`:

```json
{
  "error": "write readiness object: PutObject denied on bucket \"vrooli-bucket\"",
  "error_type": "put_object_denied",
  "validation": {
    "ready": false,
    "bucket": "vrooli-bucket",
    "region": "us-east-1",
    "diagnostic": {
      "code": "put_object_denied",
      "summary": "write readiness object: PutObject denied on bucket \"vrooli-bucket\"",
      "operation": "PutObject",
      "bucket": "vrooli-bucket",
      "region": "us-east-1",
      "remediation": "Add s3:PutObject for the bucket object ARN to the VrooliDeliveryBucketAccess policy.",
      "retryable": false
    }
  }
}
```

Diagnostics never include credentials, authorization headers, signatures,
session tokens, or complete presigned URLs. If cleanup fails after a successful
write, the code is `cleanup_failed` and the non-sensitive `canary_key` is
retained for later removal.

---

## Download App Management

### GET /admin/download-apps

Lists all download apps with their assets.

**Authentication:** Admin session required

**Response:**
```json
{
  "apps": [
    {
      "app_key": "vrooli-pro",
      "name": "Vrooli Pro",
      "description": "The complete automation suite",
      "enabled": true,
      "platforms": {
        "windows": {
          "download_url": "https://...",
          "version": "1.2.3"
        },
        "mac": {
          "download_url": "https://...",
          "version": "1.2.3"
        }
      },
      "store_links": {
        "app_store": "https://apps.apple.com/...",
        "google_play": "https://play.google.com/..."
      },
      "release_notes": "Bug fixes and improvements"
    }
  ]
}
```

---

### POST /admin/download-apps

Creates a new download app.

**Authentication:** Admin session required

**Request:**
```json
{
  "app_key": "new-app",
  "name": "New App",
  "description": "App description",
  "platforms": { ... },
  "store_links": { ... }
}
```

---

### PUT /admin/download-apps/{app_key}

Updates a download app.

**Authentication:** Admin session required

**Request:** Same as POST

---

### DELETE /admin/download-apps/{app_key}

Deletes a download app and its installer assets.

**Authentication:** Admin session required

**Response:**
```json
{
  "success": true
}
```

---

## System

### POST /admin/reset-demo-data

Resets all data to demo defaults.

**Authentication:** Admin session required

**Environment:** Requires `ENABLE_ADMIN_RESET=true`

**Response:**
```json
{
  "success": true,
  "message": "Demo data reset complete"
}
```

**Warning:** This deletes all variants, sections, metrics, and subscriptions.

---

## See Also

- [API Overview](OVERVIEW.md)
- [Admin Guide](../../guides/ADMIN_GUIDE.md) - Using the admin portal
- [Payments](payments.md) - Stripe settings
