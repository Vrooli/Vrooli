# Public page checks

## North Star

A visitor can discover the intended public page, recognize the approved offer and complete its action on a phone or keyboard. Private previews refuse anonymous access.

The `seo` phase in Test Genie evaluates evidence for a named deployment. It runs when explicitly selected. A cloud target by itself says nothing about public HTML exposure. Search Hub owns the separate in-app search phase. Brand Manager owns approved identity.

## How to verify

```sh
test-genie provider-contract check seo seo-optimizer --no-restart --json
test-genie execute seo-optimizer seo --wait
```

This example checks SEO Optimizer itself. Replace the target with the installed scenario under review. Use the wait command in the execution receipt if the client disconnects. A successful contract check establishes that the provider speaks the protocol. Review the actual release assessment separately. The Connect provider serves `DescribeProvider` and `ValidateScenario` locally. It makes no network requests, changes or purchases while validating. It only accepts installed scenarios and their own repository paths.

## Gather public evidence separately

Run the observer from `scenarios/seo-optimizer/api` as the authorized deployment reader. This explicit local command opens public pages in anonymous Device Control sessions. It never starts the API, reads project notebooks, shares a personal browser or submits a form. Test Genie does not invoke this command.

For a single diagnostic, choose a public page and the section a visitor should reach. The output directory must be new. This example checks the link to the private check instructions on Website Verification.

```sh
go run . observe-release --scenario landing-page-business-suite \
  --page https://vrooli.com/services/website-verification/ \
  --action '#private' --out "$HOME/website-verification-check"
```

A diagnostic produces `diagnostic.json` with an empty release identifier. It can identify problems before an owner exports a deployment. It cannot qualify a release. Read `routes[].assertions` for the actual outcome. Exit zero here means the diagnostic was recorded.

For deployment evidence, request an independent export of the actual routes from the deployment owner. Each `sourceHash` is the lowercase SHA-256 of the exact served HTML after transport decompression, including whitespace. The owner must supply an immutable release identifier shared by the target declaration. An example of the export shape follows. Replace all illustrative values with the authentic export. Never generate it from the target declaration or diagnostic.

```json
{
  "scenario": "bookshop",
  "release": "site-2026-12-31.1",
  "exposure": "public",
  "routes": [
    {"url":"https://example.org/books","sourceHash":"<64 lowercase hexadecimal characters>"}
  ]
}
```

```sh
go run . observe-release --scenario bookshop \
  --inventory "$HOME/deployments/bookshop.json" --out "$HOME/checks/bookshop-release-1"
```

The command checks the release identifier and exposure, then visits the exported URLs including any missing from the declaration. It never follows page redirects. It uses separate 1440 px keyboard and 390 px emulated touch checks. It can verify a unique same-page fragment link with a visible destination. Repeated destinations, non-fragment actions, inaccessible controls, hidden client content and unavailable devices remain unresolved. The probe does not complete purchases, authenticate, or test a return-of-control sequence.

The observer writes an immutable snapshot into a fresh private directory. The command exits 1 if the offline assessment needs work or additional evidence, and 2 on input or storage errors. The Go launcher reports a nonzero child exit as an error. Short or interrupted runs may leave unreferenced artifacts. Only a completed receipt is eligible for validation. Each artifact is named by the SHA-256 of its bytes. Retain the original run. Place any separately reviewed copy under deployment-owner control and configure the validation service with read-only access to that directory. An ordinary workspace user must never control this path.

## Evidence contract

The target owner declares a release in `.vrooli/seo.json`. A single public route might look like this.

```json
{
  "release": "site-2026-12-31.1",
  "exposure": "public",
  "routes": [{
    "url": "https://example.org/books",
    "heading": "Find a book",
    "action": "https://example.org/books#catalog",
    "offer": "library-card-6"
  }]
}
```

Use an immutable deployment identifier and the offer owner's approved claim revision. Routes must be distinct HTTPS page URLs without credentials, fragments or queries. Allowed exposure values are `public`, `private` and `api-only`. The private mode requires route URLs. API-only requires an empty inventory.

An independently authorized deployment observer writes `<scenario>.json` under `SEO_RELEASE_EVIDENCE_DIR`. Keep this directory read-only for the provider and outside the target checkout. An editor of project notes must have no write access. The observer must inventory actual deployed routes independently, including routes absent from the declaration. The [release provider](../api/internal/release/release.go) limits routes per receipt to 100 and the file size to 16 MiB.

| Field | Required evidence |
|---|---|
| `scenario`, `release`, `exposure` | Deployed scenario, immutable version and observed exposure |
| `inventoryHash` | For public releases, digest of the retained independent deployment export. |
| `routes[].artifacts` | Digests of `keyboard.jpeg`, `touch.jpeg`, `keyboard.navigation` and `touch.navigation`. Each navigation file includes the release, URL, source and browser hashes, timestamp, viewport mode, thumbnail digest and independent Device Control result. |
| `observedAt` | UTC RFC 3339 observation less than one day old |
| `routes[].page` | A fresh SEO capture report from the public URL, including HTTP and browser digests, page checks and link results. Omit screenshot thumbnails for large inventories. A private preview instead needs its URL and anonymous `source.httpStatus`. |
| `routes[].action`, `routes[].offer` | Observed action destination and verified offer revision |
| `routes[].imageHash` | Lowercase SHA-256 of the actual served sharing image. Store those bytes in the same directory under the digest, without a filename extension. |
| `routes[].assertions` | A map of independent check results. Use `pass`, `fail` or `unknown`. |

The observer supplies assertions for `discovery`, `alternates`, `structuredData`, `socialClaim`, `imageAccessibility`, `offer`, `keyboard`, `touch` and `returnControl`. Evaluate social copy and crop against the approved claim. Check image text, redirects, visible results and each platform's price, sign-in, download and checkout promises. A screenshot alone cannot establish these assertions. Keep underlying artifacts with the observer. The observer leaves offer, platform, social copy, accessibility, return control, language, discovery and structured data assertions unknown until their respective owners verify them. It does not copy approvals from the declaration. The deployment owner supplies the remaining independently reviewed evidence in a separate receipt copy. The provider compares the deployment export, route bytes, retained image, action and both navigation artifacts offline. Missing or stale proof cannot clear readiness. The observer supports public HTTPS inventories only. Private and API-only deployments still require their own independent operator evidence.

Redacted thumbnails and image bytes can contain personal information. The private evidence directory also includes public metadata and links. Limit access and retention to the release review. Raw HTML, cookies, signed-in sessions and full browser archives are excluded.

## The rungs and their gates

Unknown (L0) holds readiness until fresh evidence arrives. Needs work (L1) means an observed mismatch requires repair. Verified (L2) requires a complete, clear assessment.

## What each finding means

The `public-page` finding identifies a route, an observation and the evidence required for the next check.

- **Verified** means all declared routes match the observed inventory and all required checks passed. Preview routes require an anonymous 401 or 403.
- **Needs work** identifies a concrete mismatch or failure. Failure takes priority over missing evidence. Inspect the per-route findings and repeat affected journeys after repair.
- **Unknown** means a declaration, observation or required check is missing, expired, inapplicable to this release or unavailable. Test Genie receives a not-evaluated status.
- **Skipped** means both inventories explicitly describe an API-only service with no HTML routes.

Only a verified release should clear the public-page gate. A passing private check demonstrates preview protection only. It does not certify the eventual public release. The provider verifies received checks, known destinations and image bytes, and relies on the independently controlled receipt directory for evidence provenance.

## The canonical fix

Resolve the source of each mismatch with the owner. Align routing and metadata with the approved offer, test the real controls on desktop and mobile, and obtain a fresh, independently observed deployment receipt. Repeat the phase for the same scenario. Preserve old evidence for comparison.
