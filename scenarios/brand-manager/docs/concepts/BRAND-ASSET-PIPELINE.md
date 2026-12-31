# Delivering an approved brand

Approval saves the flat image in the version record. Lighting, finishes and the exploded view stay in the editor. Preview lists the app files a delivery would change. Applying that version writes finished assets into the scenario resolved by the repository contract.

```sh
brand-manager delivery preview "$brand" --version "$version" --scenario "$scenario"
brand-manager delivery apply "$brand" --version "$version" --scenario "$scenario"
```

The app needs a readable `.vrooli/service.json` and a complete `ui/index.html` head. The CLI and editor record the resulting assignment in the workspace. Each app can pin its own version. To remove that link while keeping the last delivered appearance, use `brand-manager delivery detach "$brand" --scenario "$scenario"`.

## HTTP operation

`POST /api/v1/delivery` takes a JSON body. Send `{"scenario":"books","brand":"novel","version":2,"preview":true}` for a file list and change `preview` to false to publish. The response includes the scenario, brand, version and scenario-relative paths in `files`. Detach takes the scenario, brand and `"detach":true`. This endpoint handles app files. Direct callers must persist assignment changes separately in the workspace.

The editor can preview a draft by including `name`, `description`, `icon` and optionally `dark`. Artwork uses square PNG data URLs of 16–4096 pixels. A write takes the name, description and artwork from the stored approval. For an older import without a saved PNG, the editor offers a new approval before delivery. CLI users must approve the artwork first.

## Recovering an interrupted assignment

A successful installation and a saved library link are separate outcomes. If the app changed and the library save failed, retry the workspace save from the open editor. Preserve unsaved edits before reloading, especially after a revision conflict.

After reopening the library, open the brand’s **Places** tab. **Review link** compares the installed version with saved links. The catalog exposes `verifiedLock` only for a versioned pin with matching file hashes. That pin may be older than the latest approval. A legacy manifest, an unavailable check or a damaged receipt cannot establish it.

Choose **Update library link** to recheck the app and load the exact approval. The editor records that version, removes the same app from any prior owner, and preserves other apps and working drafts. The action uses ordinary revision-checked workspace saves and never calls delivery. If the release has changed, inspect the checks again before proceeding. For a batch, review each affected app separately.

## Connect Apply

Use `ApplyService.PreviewApply` and `ApplyService.ApplyBrand` for individual elements of the current Connect brand. Colors and typography share `ui/src/styles/brand.css`. Identity updates `ui/public/manifest.json`. On unpinned apps the icon renderer uses the vector mark and declared target profiles. A successful apply records the applied elements in the Connect assignment index.

An existing lock or a positive service pin reserves icon files for versioned delivery. Connect can still apply other elements when the service and receipt agree with the requested Connect brand ID and version. It keeps the icon assignment and reports icons as skipped. If a marker is missing, the brand IDs differ or the versions disagree, Connect skips the requested elements to protect the existing release. Use delivery to publish a numbered approval or refresh a receipt. Use catalog checks to verify the installed hashes.

Connect stages the complete set of requested files and checks for changed inputs before installing. A competing release stops the write. The assignment must reference the version used to render the files. A failed assignment write triggers file rollback. If rollback itself fails, inspect the app and its backups before trying again.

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


Run `go test ./internal/apply ./handlers/apply ./internal/appfiles` for Connect release ownership and rollback. With a built UI and Chrome available, run `go test -tags e2e -run '^Test(Manual|ReleaseRecovery)Browser$' .` from the API directory. Set `CHROMIUM_PATH` to the local Chrome executable if needed. The recovery case interrupts the assignment save, reopens the library, updates the link and checks that the browser published only once.
