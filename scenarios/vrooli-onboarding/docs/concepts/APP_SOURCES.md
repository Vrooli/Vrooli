# Verified third-party package sources

Vrooli Onboarding can install and update an added app from a local signed
package or an HTTPS link with the same plan/apply path as official offers.
Sources are verification inputs, not a trust root: the signed package must
verify with the installation's existing release key.

## Accepted locations

- A local directory containing `entry.signed.json`, `component.tar.gz` and an
  optional `started.json`.
- A local path to `entry.signed.json` or `component.tar.gz` with its sibling.
- An HTTPS URL returning a JSON `SignedEntry` whose `artifact_url` is an HTTPS
  URL for the archive.

The plan/apply path refuses plain HTTP, URLs with credentials or fragments,
symlinked sources, archives whose size or digest differs from the signed entry,
archive path escapes, wrong app identity, incompatible OS/architecture or
runtime, and desktop packages without signed startup proof. A local
`started.json`, when present, must verify against the entry. Network errors
and refusals use fixed sentences and never echo the private location.

## Updates, provenance and recovery

- Official-installed apps update only from the official list.
- Third-party installed apps update only from an explicit source with the same
  publisher. The usual changed-here consent applies.
- Provenance is stored beside each third-party release as
  `<release>.source.json`, holding only the source kind, opaque locator
  fingerprint, release id and entry digest. Official releases have no record
  and old installs read as official.
- `InspectSource` reads an offer without changing anything and may learn the
  app id from the signed entry. It reports compatibility/proof flags and
  whether an installed app can be updated from that source.
- Local sources never need the network. An unavailable HTTPS source blocks the
  plan without changing the installation and succeeds again when it returns.
- Installed apps stay listed and can still be updated from an explicit source
  when the saved catalog is damaged, newer than this build, or absent. A
  source package introduces its app identity from the verified signed entry;
  it does not need a catalog listing. In a source checkout the CLI package
  operator implements the same source inspection, planning and provenance
  operations as the desktop installer.
- The private path or link never appears in plan JSON, plan IDs, CLI output,
  progress, outcomes, errors, or the stored provenance record. The short-lived
  server-side plan review record carries it only to finish the exact approved
  plan, and the change journal holds only the opaque review handle. Expired
  review records are cleared.

## Moving work between publishers

A matching app name alone cannot establish continuity. If an installation
belongs to a different publisher, keep its data and its working application
together. Use the app's export controls in that installation. Review the
file in a separately trusted destination and verify the saved work after
reopening it. Leave the original installation intact until that check
succeeds. Never copy a publisher key or edit an ownership record to make
the new package take over.

For Nooch, check the export's exclusions before moving any work. A saved
week and its shopping list can travel together. Prices, routines and
credentials are among the exclusions. Personal Planner requires an empty
destination and checks the workspace again at restore. Protect both
files as personal data. A successful transfer verifies those records
only. Updates still require independent verification of publisher,
release and rollback.

## Go contract (Onboarding API)

`scenarios/vrooli-onboarding/api/internal/library/packages.go` defines
`PackageSourceKind`, `PackageSourceRequest`, `PackageSourceOffer`,
`PackageProvenance` and the narrow `PackageSources` interface. `*Library`
exposes `Sources PackageSources` (nil when this host has no source-capable
package operator). `library.NewPackageSources(operator)` adapts an
`appinstall.SourceOperator`.

Onboarding transport RPCs (`InspectPackageSource`, `GetPackageProvenance`)
serialize these types. `AddApp.source` / `UpdateApp.source` carry the private
locator to `PlanChange`; the resulting plan shows only kind, fingerprint and
publisher. `ApplyChange` replays the exact approved wish. CLI:
`vrooli scenario add|update <app> --source <path-or-url>`,
`vrooli scenario source-inspect [app] --source <path-or-url>`, and
`vrooli scenario source-provenance <app>`, with the plan hint and any child
failure output redacting the locator as `<same source>`.

## Tests

- `go test ./internal/appinstall -run 'TestLocalSource|TestHTTPSLink|TestSource|TestPrivateWish|TestCLI'`
- `go test ./internal/cli/scenariocli ./internal/cli/scenariohandlers -run TestApp`
- From `scenarios/vrooli-onboarding/api`:
  `go test ./internal/library ./handlers/library -run 'TestPackageSources|TestPlannerKeepsPrivateSource'`
