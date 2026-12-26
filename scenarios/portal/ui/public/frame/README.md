# Portal Frame browser surface

This is a standalone, browser-based frame surface served at `/frame/` when Portal UI static assets are built and served. It is a portable candidate, not an Aluratek-specific build and not a claim that the actual frame can open it.

## Current behavior

- Resumes the last selected Photos or Widgets experience; Photos is the first-run default.
- Stores selected JPEG, PNG, WebP, and GIF copies in this browser origin's IndexedDB. It never requests a file upload, and it displays storage usage when the browser exposes a quota. The owner can ask the browser for persistent storage and download a local copy; keep originals elsewhere because browser storage can still be cleared.
- Validates a selected import batch before writing it in one IndexedDB read/write transaction. A transaction failure aborts the batch instead of reporting or retaining a partial import.
- Advances Photos by touch swipe or keyboard arrows, opens a control overlay on tap, auto-advances at eight-second intervals, and returns to the launcher on a bottom-edge upward swipe or Escape/Backspace.
- Offers honest disconnected states for weather and home feeds, local widget visibility preferences, and links to Portal apps.
- Installs a small same-origin service worker shell cache. Photos are stored separately in IndexedDB.

Portal production build copies this surface to `dist/frame/`; its tests remain under `src/frame/` and are not shipped.

The Portal UI server also stamps every `/frame` response with an HTTP Content-Security-Policy, `frame-ancestors 'none'`, no-referrer, nosniff, same-origin resource policy, and a Permissions-Policy denying camera, microphone, and geolocation. This response policy complements the HTML meta policy; the HTTP header is required for `frame-ancestors`. It does not create a separate origin or protect IndexedDB from other Portal scripts.

The local album is only private from other browser origins. Any script executing on Portal's origin can access that origin's IndexedDB, and these files are not encrypted at rest. Do not use this as the production personal-photo surface until the chosen frame/host trust boundary and photo-service authorization model are established. Portal's supported deployment currently serves this route on the same origin; no separate frame host is configured.

## Pairing boundary

There is no QR encoder, pairing call, token, remote upload, or external media request in this slice. The management view says pairing is unavailable. Device Sync Hub has a reusable auth/trust group and transfer API, but it relays files through server blob storage and has not been proven to provide the requested frame-local/on-frame-confirm flow. Actual-device model, firmware, access, storage and rollback remain unknown.

Pure interaction and file-validation checks run with:

```bash
node --test src/frame/frame-model.test.mjs
```
