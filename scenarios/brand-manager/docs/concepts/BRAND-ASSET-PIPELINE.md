# Delivering an approved brand

Approval saves the flat image in the version record. Lighting, finishes and the exploded view stay in the editor. Preview lists the app files a delivery would change. Applying that version writes finished assets into the scenario resolved by the repository contract.

```sh
brand-manager delivery preview "$brand" --version "$version" --scenario "$scenario"
brand-manager delivery apply "$brand" --version "$version" --scenario "$scenario"
```

The app needs a readable `.vrooli/service.json` and a complete `ui/index.html` head. The CLI and editor record the resulting assignment in the workspace. Each app can pin its own version. To remove that link while keeping the last delivered appearance, use `brand-manager delivery detach "$brand" --scenario "$scenario"`.

## HTTP operation

`POST /api/v1/delivery` takes a JSON body. Send `{"scenario":"books","brand":"novel","version":2,"preview":true}` for a file list and change `preview` to false to publish. The response includes the scenario, brand, version and scenario-relative paths in `files`. Detach takes the scenario, brand and `"detach":true`. This endpoint handles app files. Direct callers must persist assignment changes separately in the workspace.

The editor can preview a draft by including `name`, `description`, `icon` and optionally `dark`. Artwork uses square PNG data URLs of 16–4096 pixels. A write requires a stored approval. Its approved artwork overrides caller input. Imported versions that predate saved PNGs need the editor to render their artwork or a fresh approval before CLI delivery.

## Files owned by the app

| Location | Contract |
|---|---|
| `.vrooli/service.json` | The service display name follows the brand. The branding block records the identifier, approved version and targets. Existing target declarations survive. |
| `.vrooli/brand.lock.json` | The identifier, version, SHA-256 digest of each delivered public file and the version check's blocking policy at delivery time. |
| `ui/index.html` | The title, home screen names, links, social card metadata and tab selector. The body, scripts and unrelated head tags survive. |
| `ui/public/public/` | Two 32-pixel tab icons, a theme selector, a 180-pixel touch icon, 192- and 512-pixel install icons, a 1200 × 630 share card and the web manifest. |
| `ui/public/mobile-icon.png` | Opaque 1024-pixel master shared by Android and desktop packaging. |

Browsers receive one opaque default tab icon. A same-origin script follows the light or dark preference, including live changes. This avoids browsers picking the last of several icons regardless of its media query.

Scenario to Desktop checks the receipt and refreshes staged sizes and the Windows icon using the master. A custom override still takes precedence. Scenario to Android reads the finished bundle's `mobile-icon.png` and `public/site.webmanifest` to generate launcher and store artwork and record the brand version. Rebuild the web bundle after delivery.

## Detecting changes

Brand Manager compares the app's pin against the latest approved version and checks every file listed in the receipt. The HTML page and service manifest also contain application code and configuration, so only the dedicated public files are hashed. Test Genie can verify those hashes when the provider is unavailable. Offline checks cannot tell whether a newer version exists. Reapply the release to refresh the offline policy after changing who uses the app or setting aside the version check.

Delivery stages the files and restores previous files on a failed rename. The receipt is installed last. If a build reports drift, review the changed file and apply the intended approved version again. Reapply an older version to roll back the appearance. Detaching preserves the delivered images.

## Regression checks

Run `go test ./internal/delivery` from the Brand Manager API directory. It uses a temporary repository with a custom scenario directory and isolated workspace. The test covers preview, approval precedence, all five catalog answers, repeat delivery, a changed tab icon, detach and failed staging. The Test Genie API's `TestOfflineBrandingDetectsChangedIcon` covers the unavailable provider and both internal and external releases.
