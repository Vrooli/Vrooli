# Package sources in Cepheus

The library screen at `/apps/source` adds an app from a trusted package link or
a local package already on this computer. The same screen is used by the
account-managed and desktop paths; the server decides which targets and package
proofs are valid.

## Flow

1. `InspectPackageSource` verifies the signed entry and returns
   `PackageSourceOffer`: app identity, publisher, version, source kind, opaque
   fingerprint, release time, download and unpacked cost, compatibility, proof,
   and whether the app is installed or can update.
2. The screen shows that identity and cost before anything changes. It refuses
   incompatible packages, packages without signed startup proof, and updates
   that would not apply.
3. "Review installation/update" turns the verified `appId` into an `AddApp` or
   `UpdateApp` wish carrying the private `source` locator.
4. `PlanChange` returns the exact changes, cost, blockers, warnings and lifts
   under an opaque short-lived local review handle. The plan displays only
   `sourceKind`, `sourceFingerprint`, and `publisher`; the locator is never
   returned, put in the plan ID, address, or browser history.
5. A person says yes to that exact plan. `ApplyChange`, progress, failure
   explanations, undo and go-back remain the existing library change flow. The
   change journal carries only the opaque review handle; the executor resolves
   the exact reviewed source when the approved step runs. Review records expire
   after 15 minutes and their private locator is cleared on expiry.
6. A lift shown on a review-handle plan (for example allowing a changed copy to
   be kept beside an update) replans on the server with `PlanChange` carrying
   the handle and the allowed lift kind. The server updates the stored wishes
   without accepting or returning the private locator, and the same handle
   replans with the lift applied.

`GetPackageProvenance` lets an installed package app show its verified source
identity after installation.

## Privacy and scope

- A local path is only user intent on the computer named by the request. Only
  the signed package files are read; there is no directory browser.
- The locator is not logged, returned, put in an error, or shown in a plan.
- A source is a verified reason to review a plan, never permission to grant
  anything. Publisher and capability authority stay with the existing
  installer and authorization rules.
- Inspection requires a person who may change the computer. Provenance is a
  normal read.

## Tests

- `go test ./handlers/library ./internal/library ./internal/authz`
- `npx vitest run src/flows/source.test.tsx` in `ui/`
