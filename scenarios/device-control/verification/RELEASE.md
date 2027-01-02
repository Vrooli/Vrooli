# Qualify a website verification release

The local client can run free private checks from the owner's socket.
The hosted checkout owner is Landing Page Business Suite (LPBS). Its
ordinary build keeps hosted checkout disabled by default. No public seller,
production signature, live payment route or hosted capacity is implied by
a green qualification.

## Build and check the standalone clients

Use a private Linux build directory with Go, GNU coreutils, Bash and jq.
The ordinary package does not need a browser, database or checkout worker.
The dedicated worker remains Linux amd64 only. From the repository root,
prepare a private rehearsal with a new, absolute output path.

```sh
out="$(mktemp -d)/clients"
make -C scenarios/device-control verification-clients OUT="$out" REHEARSAL=1
```

Set `CLIENT_TARGET=macos-arm64` to build just one target. Run the
[verifier](release/target.go) with `--targets` for the complete catalog.
It drives the compiler and validates the native executable format, CPU,
Go metadata and signed platform. Each directory contains one plugin and
an independently built verifier. Treat both as untrusted until reviewed.
Scenario to Plugin composes a private projection of the source declaration
and checks the skill, executable checksum, MCP command and archive. The
source manifest and developer's local executable stay untouched.

`REHEARSAL=1` generates a new synthetic key per target in test memory.
The signature check rejects a substituted platform, modified package or
manifest, unapproved hash, wrong role and archive-supplied key. On a
matching host the native check installs twice, discovers MCP tools, reads
a local synthetic offer, checks changed receipts and content, and removes
the verified files. Set `VROOLI_VERIFICATION_CLIENT_PREVIOUS` to an absolute
path to a previous, distinct native `client.tar.gz` built with the same Go
pin to exercise a two-build upgrade under that disposable authority.

### Qualify on the destination host

A cross-build does not demonstrate native execution. Transfer the selected
rehearsal directory and independently authenticate its archive digest.
Use a reviewed checkout and the pinned Go toolchain on each target.
For example, on an Apple Silicon Mac use a native arm64 shell and Go
installation. Substitute `macos-amd64` for a native Intel Mac.

```sh
export GOTOOLCHAIN="$(cat scenarios/device-control/verification/assets/go.version)"
export VROOLI_VERIFICATION_CLIENT_CHECK="$HOME/review/macos-arm64"
export VROOLI_VERIFICATION_CLIENT_SHA256="$APPROVED_REHEARSAL_SHA256"
go test ./scenarios/device-control/verification/release -count=1 -v -run '^TestInstalledServiceClient$'
go test ./scenarios/device-control/verification/mcp -count=1 -v -run '^TestPrivateClientStorage$'
```

The same two tests apply to the Linux arm64 and Windows x64 candidates.
On Windows set the same environment variables through `$env:` in PowerShell.
Point `VROOLI_VERIFICATION_CLIENT_CHECK` at the directory containing
`rehearsal/` and `rehearsal-public.pem`. Require a run with the target
and digest in its output. A skipped test is insufficient. Check the native
platform's code signing, quarantine and filesystem protections before
release. Run the real order and CI checks against the designated private
service separately. Windows requires an owner-only protected ACL on a
local filesystem. Wine cannot establish native filesystem protection.
Run `go test ./scenarios/device-control/verification/mcp -count=1 -v -run '^TestProtectedClientDescriptor$'`
on Windows to check the owner and permission entries separately. A passing
descriptor test still requires the real file and directory check above.

For a release candidate, use a fresh output path and omit `REHEARSAL`.
This prepares **unsigned** canonical manifests only. Review each target,
the independent verifier and the exact digest before requesting an external
signature. To inspect a foreign archive, supply its canonical `--target`
during preparation or verification. Installation and removal always
require the running host's platform.

## Run the candidate

Use a provisioned Linux amd64 worker with the assets in
[the worker guide](README.md#operate-the-worker). The integrated rehearsal
also needs the LPBS test database container and its pre-provisioned image.
Run from a reviewed checkout. Use a new, private output directory.

```sh
out="$PWD/tmp/website-verification-$(date -u +%Y%m%dT%H%M%SZ)"
VROOLI_VERIFICATION_HOSTED_QUALIFICATION=1 \
  make -C scenarios/device-control verification-qualify OUT="$out"
```

Omit the environment variable to qualify only the package and private
worker. With `VARIANT` and `RELEASE_ID` set together, the private worker
phase checks the retained settings, browser and Node assets using the
current Go test server. The hosted phase always builds isolated peers from
the checkout and supplies a synthetic one-slot activation. Neither phase
selects a running release or qualifies a cloud host.

| Evidence in the output directory | What to check |
| --- | --- |
| `plugin.log` | Scenario to Plugin composed the archive, verified conformance and discovered the declared MCP tool in a clean offline home. |
| `rehearsal/` and `signature.log` | The portable verifier accepted only the exact synthetic candidate. Tampered bytes, a bundle-supplied key and a relabeled rehearsal failed. |
| `installed.log`, `examples/`, `integrity.log` | Confirm READY, a passing baseline, 12 regressions, 12 repairs and refusal of a substituted Node wrapper and missing settings. Inspect the screenshots. |
| `admission.log` | Confirm one job across separate workspace pools, exact cutoff, zero admission on invalid activation and recovery of accepted evidence during drain. |
| `hosted.log`, `hosted/` | The installed client discovered the advertised commands and input schema in five launch modes without calling the seller. The checkout saw one test slot. A different buyer and changed assertions failed. Separate CI processes verified both viewports, the site grant and the ZIP. Recovery preserved the digest after grant withdrawal with price and worker routes unavailable. |

The hosted test serves `https://example.com/release` from an embedded
throwaway TLS server through a test-only DNS answer. The production
destination policy evaluates that answer. Only the test binary connects the
approved pin to its loopback listener. A browser never connects directly to
the network. No public DNS lookups or external site requests are necessary.
Keep qualification outputs private. Delete the temporary session after
verification. The harness removes its private key from reach when the test
process exits and never writes it to disk.

## Capture a repeatable example

Pass a private, absolute `SAMPLE_DIR` to the same qualification to compare
two self-contained HTML files with the installed client. Supply regular
`before.html` and `after.html` files up to 4 MiB each, plus `check.json`
with the isolated URL `https://example.com/release`. The first page must
fail a check and the second must pass. Use only non-sensitive fixtures.
For example, recreate the [storefront sample](../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md#keep-the-public-documents-aligned)
from the repository root.

```sh
work="$(mktemp -d)"
shop=scenarios/landing-page-business-suite/ui/public/services/website-verification/sample
mkdir "$work/source"
cp "$shop/check.json" "$work/source/"
cp "$shop/shop.html" "$work/source/before.html"
sed 's/<html lang="en">/<html lang="en" class="fixed">/' \
  "$shop/shop.html" > "$work/source/after.html"
make -C scenarios/device-control verification-qualify \
  SAMPLE_DIR="$work/source" OUT="$work/qualified"
jq '.changes' "$work/qualified/sample/after/comparison.json"
```

The Juniper example should report one mobile layout fix. Inspect all
four screenshots and their hashes in `sample/before` and `sample/after`.
Copy the two report files without reformatting. The example omits internal
diagnostics and its linked JSON must match the buyer archive byte for byte.
The website owner reviews the result before updating the example. No
command here modifies a public page, contacts the example domain or
publishes a ZIP.

## Verify an approved build

The [portable verifier](release/main.go) uses the
[shared release envelope](../../../packages/resource-deployment/release_trust.go).
Trust a separate reviewed build of this tool. Treat every file received
with the archive as untrusted. Review the actual installer, skill, MCP
configuration, executable revision and package digest before approving a
build. The embedded Go build metadata identifies the binary and toolchain.
It cannot attest to the source review.

```sh
GOTOOLCHAIN="$(cat scenarios/device-control/verification/assets/go.version)" CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' \
  -o "$out/verify-release" ./scenarios/device-control/verification/release
mkdir "$out/candidate"
cp "$out/client.tar.gz" "$out/candidate/client.tar.gz"
"$out/verify-release" --prepare --dir "$out/candidate" \
  > "$out/candidate/release-manifest.json"
```

The last command writes canonical bytes without a trailing newline.
Only the external release authority may sign the approved candidate.
It returns `release-manifest.sig.json` containing the v1 envelope, signer
ID, `rsa-pkcs1v15-sha256` algorithm and base64 signature. The released role
is `website-verification-client`. The test harness can sign only the
`website-verification-client-rehearsal` role with a new ephemeral key.
Never promote its signature or configure its public key as a release root.

Supply the public PKIX PEM, key ID and exact SHA-256 through an independent
trusted channel. The digest selects the approved build even if an older
archive carries a valid signature. Use the [managed install](INSTALL.md#install-from-a-trusted-archive) or
write a verified copy to a new file for review.

```sh
"$out/verify-release" --dir "$out/candidate" --public-key "$PUBLIC_KEY" \
  --key-id "$KEY_ID" --sha256 "$EXPECTED_SHA256" --out "$out/verified.tar.gz"
```

The portable check covers this archive and its release metadata.
[Managed plugin publication](../../scenario-to-plugin/README.md#release-evidence)
separately requires its scan, SBOM, provenance, signature and governed
release evidence. No command here publishes or changes a registry.

## Review a rented worker

Run the [dedicated worker qualification](DEDICATED.md#reproduce-the-private-qualification)
using the exact client archive from the previous step. This adds a real
one-slot process, signed activation, a private database, independent buyer
sessions and certificate rotation. The earlier `hosted.log` uses a shared
test server and cannot qualify isolation.

```sh
make -C scenarios/device-control verification-worker-qualify \
  CLIENT_DIR="$out" OUT="$out/dedicated"
```

For current upstream evidence, supply the [security review](DEDICATED.md#review-a-new-runtime)
instead of the offline test observation.
Follow the [deployment review and supervisor handoff](DEDICATED.md#prepare-a-deployment-review).
Keep the ordinary owner on the local profile. Its retained activation
settings can restrict concurrent owner work, but only the dedicated
listener satisfies checkout's isolation precondition. The local test
cannot establish provider coverage, authority to sell or the health
of an enrolled machine.

## Before enabling hosted orders

1. Have the commercial owner approve one Offer Desk revision, quote,
   delivery definition, refunds, privacy, retention and support terms.
   Rehearse the [LPBS checkout](../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md)
   through reconciliation, loss recovery and [worker erasure](DEDICATED.md#release-the-worker-copy).
   Confirm the buyer's expiry, recover a lost deletion reply and verify
   the order, result and recovery key no longer return private data.
   Qualify the [approved seller route](../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md#release-the-agent-checkout)
   and the [host wallet handoff](INSTALL.md#buy-one-verification-with-x402)
   separately. Require rejection of underfunded caps and altered terms,
   one settlement after a lost reply, and successful retrieval after
   removal of the private wallet response. Never proxy the test route.
2. Confirm isolated worker capacity, egress restrictions, resource limits
   and the operator-approved HTTPS origin list. Verify a healthy page,
   real defect, blocked target, exhausted pool and expired grant at the
   intended capacity. Set account and service-wide quotas at the hosted
   ingress. The process-local guard resets on restart and cannot coordinate
   multiple replicas. Keep all personal sessions out of the worker.
   LPBS derives a separate partition per private buyer. The dedicated
   worker scopes job keys, reports and images to that partition. Keep
   direct Device Control endpoints private. Before sharing a
   host across tenants, independently qualify ingress authorization,
   per-tenant quotas, data isolation, erasure and failure recovery.
3. Confirm a site administrator controls the grant path independently of
   customer-uploaded content and understands the requested page and button.
   The experimental `/.well-known/vrooli-website-verification/` path uses
   the [well-known URI convention](https://www.rfc-editor.org/rfc/rfc8615.html).
   Settle the registration or choose an approved path before public use.
   Site control alone establishes neither contractual authority nor legal
   ownership. The worker independently checks the exact allowlist, TLS,
   destination addresses and redirect refusal, following
   [OWASP's SSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html).
4. Require a trusted release channel, service credentials with the single
   verification scope, external payment approval and a reviewed rollback
   plan. Until the owners authorize a live route, keep public checkout
   closed. Continue allowing private verification.

If eligibility or evidence integrity fails, stop admitting new commercial
orders at LPBS. Preserve prior order IDs, buyer-bound retrieval, receipts
and reconciliation. Recover by the original idempotency key. Avoid
duplicate jobs or payment attempts. Use a previously approved release and
repeat qualification before reopening. Removing an individual site grant
blocks fresh checks while accepted results remain recoverable.

## Check a delivery independently

From a private output directory, compare the archive digest to the exact
order receipt. Confirm that `report.json` in the ZIP matches the accepted
input fingerprint and grant. Compare both screenshot sizes and hashes to
their evidence entries. Report IDs, timestamps and ZIP digests can differ
between independent deliveries even when every screenshot is identical.

The [shared ZIP reader](bundle/read.go) checks the order's report ID,
canonical JSON from checkout, requested checks, site binding, evidence
paths, sizes, digests and JPEG dimensions. The ZIP stays in memory. LPBS
derives the displayed counts from the verified report. A failed website
check can still produce a complete report.

The verifier checks the site binding at the time of execution. LPBS
preserves the ZIP and digest through reconciliation. The client checks the
service origin, original buyer, report, grant and evidence. These checks
rely on the authenticated service response or a separately retained receipt.
The package signature authenticates client distribution only. Individual
reports carry no independent service signature.
