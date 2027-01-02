# Run an isolated website verification worker

Open Device Control and choose **Runs → Check a local sample** for a free
private check with no sign-in. The CLI and MCP client reach the same local
workspace over its owner socket. For a checkout rehearsal, use the
dedicated Linux worker and the
[LPBS sandbox](../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md).
This worker has no desktop connection, Studio, workspace listener, personal
browser, device endpoints, payment access or interactive workflow controls.
The public sale path remains closed.

## Reproduce the private qualification

Use a provisioned Ubuntu 24.04 amd64 builder with the
[browser inputs](README.md#operate-the-worker), Bubblewrap, nested user
namespaces and a systemd user manager with delegated cgroup v2 controllers.
The client journey also needs LPBS's local PostgreSQL test image and test
peer dependencies. No provider, enrolled machine, remote site, payment
account or signing service is used.

The Go worker and buyer client are static Linux amd64 executables. Only
the worker needs the browser runtime. The current Chrome shell and Node
use the x86-64 dynamic loader. Their ELF symbol tables require up to
`GLIBC_2.25` for Chrome and `GLIBC_2.28`, `GLIBCXX_3.4.21` and
`CXXABI_1.3.11` for Node. These are dependency checks on the pinned
executables. The reviewed pilot image remains Ubuntu 24.04. Check the
bundled `deb.deps`, library availability, fonts and actual startup on
that image. Other distributions have no dedicated approval.

From the repository root, use fresh private output paths.

```sh
out="$(mktemp -d)"
make -C scenarios/device-control verification-qualify OUT="$out/client"
make -C scenarios/device-control verification-worker-qualify \
  CLIENT_DIR="$out/client" OUT="$out/qualification"
```

This offline rehearsal uses synthetic vulnerability, enrollment and deployment
observations. Use [a fresh release review](#review-a-new-runtime) for real
advisory evidence. Without `CLIENT_DIR`, the second command checks the worker
alone. The target builds in a disposable directory outside the checkout. It generates
independent in-memory issuer and deployment keys and runs the packaged
binary under transient resource limits. Its first launch uses the real
host broker and only internal fixtures. A restarted worker uses a test-only
host adapter that connects one approved synthetic DNS answer to a private
TLS site. The browser, worker binary and socket handoff stay the same.
Only the test program contains the loopback substitution.

Check the following outcomes.

- An unbounded process, a changed approval, a duplicate worker, private
  addresses, unauthorized origins and mismatched site bindings fail.
- Widening database file permissions closes capacity and refuses new jobs.
- A simulated update notice blocks approval. Withdrawing the deployment
  health observation stops the listener. A different target is rejected.
- Two clients reuse an order key. Each receives its own report and JPEGs.
  Cross-buyer reads return 404. Erasing the first copy twice succeeds,
  both images and the report disappear, and replay returns 409 after
  restart. The other buyer retains access. The deliberate stale-certificate
  check produces a TLS rejection in the test log.
- The installed client lists the expected tools in five modes, including
  a zero budget and read-only delivery. Discovery makes no seller requests.
- With the client archive supplied, the original installed MCP client
  obtains a site grant, delivers both viewports and recovers its exact ZIP
  after revocation. A separate client session reuses the CI label. It
  cannot use the first grant and receives its own defect report.
- Compare `qualification/deliveries/result.zip` against the recovered archive digest in
  the log. Inspect both clients' images privately. Remove test outputs
  once the review is complete.

## Review a new runtime

Start on a trusted Linux x64 builder with [the worker provisioned](README.md#provision-the-worker).
Use a new private directory. The first target builds and verifies an actual
portable client. The second packages the dedicated executable and offline
runtime. The review reads public upstream feeds and the local Security Health
index. It does not send executable contents or dependency queries to a public
scanner. It needs `jq`, `curl`, `unzip`, `govulncheck`, `security-health` and the
[reviewed compiler](assets/go.version).

```sh
out="$(mktemp -d)"
make -C scenarios/device-control verification-qualify OUT="$out/client"
make -C scenarios/device-control verification-worker-package OUT="$out/worker"
make -C scenarios/device-control verification-review OUT="$out/review" \
  CLIENT_DIR="$out/client" WORKER_DIR="$out/worker"
(cd "$out/review" && sha256sum --check evidence.sha256)
VROOLI_VERIFICATION_SECURITY_REVIEW="$out/review/security.json" \
  make -C scenarios/device-control verification-worker-qualify \
    CLIENT_DIR="$out/client" OUT="$out/qualification"
```

A changed worker or client fails qualification. The qualification rebuilds
the worker independently. Keep the checkout and dependencies fixed through
the run. If a digest changes, compare both builds, review the changed inputs
and repeat the release review. Keep the local test key
outside every production trust store. Review the selected files privately.

| Artifact | Operator check |
| --- | --- |
| `review/security.json` | Check the worker, runtime, client and evidence digests and the upstream versions. |
| `review/{client,worker}.build` | Inspect the actual binary dependencies, compiler and flags. The binary scans use the downloaded [Go vulnerability database](https://go.dev/doc/security/vuln/). |
| `review/*.scan`, `review/axe-core.json`, `review/playwright-core.json` | Resolve any match or missing record. A clean scan covers known advisories observed by those sources. |
| `qualification/host.json`, `qualification/worker.log` | Check the measured local environment, original lease, cross-buyer refusals, restart and shutdown on loss of health. Machine and checkout observations in this rehearsal are synthetic. |
| `qualification/deliveries/` | Compare each report with the ZIP and verify the desktop and mobile JPEGs for both buyers. |

The [review command](review.sh) compares Linux Chrome stable in
[Google Version History](https://developer.chrome.com/docs/web-platform/versionhistory/guide)
with the [Chrome for Testing](https://googlechromelabs.github.io/chrome-for-testing/)
stable channel and the compiled pin. It checks the selected Node 24 LTS line
against the [Node distribution index](https://nodejs.org/dist/index.json)
and requires the compiler in the [currently supported Go releases](https://go.dev/dl/?mode=json).
The signed review must cover the whole lease. Maximum age is 24 hours for
the review and 72 hours for the vulnerability database. Security Health
records must be less than 24 hours old at review time.

Before changing pins, read the [Chrome desktop release notes](https://chromereleases.googleblog.com/),
[Node security releases](https://nodejs.org/en/blog/vulnerability) and
[Go release history](https://go.dev/doc/devel/release). At qualification
on December 17, 2026 these were
[Chrome 159.0.8154.107](https://chromereleases.googleblog.com/2026/12/stable-channel-update-for-desktop_0515809033.html),
[Node 24.24.0](https://nodejs.org/en/blog/release/v24.24.0) and Go 1.26.12.
Review the original archive sources, independently check sizes and SHA-256
values and update the [archive pins](assets/stage/source.go). Change
Playwright through Scenario Dependency Analyzer on
`tools/verification-browser`. The runtime also includes UI Health's
[document geometry function](../../ui-health/api/internal/uiruntime/capture/geometry.js).
It measures the authorized main document directly. Embedded previews and
the UI Health smoke-test wrapper cannot choose a different document.
Changes to that shared file require a fresh runtime pin and qualification.
Inspect the candidate content digest before
changing the [runtime pin](assets/assets.go).

```sh
go run ./scenarios/device-control/verification/assets/stage --inspect \
  --archives "$REVIEWED_ARCHIVES"
```

Rebuild under the new digest using the Chrome and Node archives. The
dedicated worker does not use the interactive driver or its video encoder.

```sh
go run ./scenarios/device-control/verification/assets/stage --provision \
  --archives "$REVIEWED_ARCHIVES"
```

Repeat the review. A current channel can change between observations.
Investigate disagreements before proceeding. Never substitute a release name
for reviewed bytes. Retain a previously approved package for recovery while
its approval remains valid.

## Prepare a deployment review

The worker accepts one approved launch per state directory. The
[Compute Manager workload](../../compute-manager/docs/operations/RUNBOOK.md#compare-a-website-verification-worker)
and [Scenario to Cloud review](../../scenario-to-cloud/docs/reference/api-endpoints.md#get-preflightcapacity)
own eligibility. A machine in inventory or a synthetic test result cannot
authorize deployment. Require Deployment Manager review for the exact
enrolled target, image, credentials, signed inputs and recovery procedure.

1. **Bind the exact artifacts.** Use the worker and review from the
   [preceding procedure](#review-a-new-runtime). Keep the approved client
   SHA-256 and the advisory evidence with the release authority. Independently
   verify all code before running it on a target. The worker cannot establish
   the integrity of a writable or untrusted executable.

2. **Identify the selected target.** Use the authorized desktop session and
   the existing deployment owner. On an enrolled candidate the operator
   obtains these two observations.

   ```sh
   scenario-to-cloud preflight capacity website-verification "$INSTANCE_ID" --json > capacity.json
   scenario-to-cloud deployment health --deployment "$CHECKOUT_DEPLOYMENT" --json > deployment-health.json
   ```

   Use the trusted checkout deployment co-located on that target. Confirm
   the release, configuration and Bridge enrollment through Deployment Manager.
   The capacity result must say `eligible_for_deployment_review` and include
   the original one-slot environment, target and enrollment digests,
   UTC `reviewed_at`, `admit_before` and `lease_ends_at`.
   The cutoff is 120 seconds before expiry. The lease
   cannot exceed one hour. Do not reissue or extend these times.

   The worker matches `target_sha256` to the digest of the exact
   `machine:<id>` in the [typed health observation](../../scenario-to-cloud/docs/reference/health-contract.md).
   A host name, an SSH locator, a stale, partial or unknown observation
   or a missing release or configuration digest blocks launch. Health files
   must come through the authenticated supervisor. A JSON file alone proves
   neither enrollment nor authority. The separate `binding_sha256`
   covers the approved rental, spend receipt and current Bridge
   enrollment, including its generation and host key. A replacement
   node on the same machine requires a new approval.

3. **Measure the dedicated target.** The operator's laptop or the machine
   approving enrollment is outside this check. Use the target's approved
   Ubuntu 24.04 amd64 image with the browser libraries and fonts listed in
   `verification/runtime/dedicated/chrome-headless-shell-linux64/deb.deps`.
   Require an unprivileged service account, nested Bubblewrap isolation,
   delegated cgroup v2 limits and a current kernel. On the trusted builder,
   obtain the [Canonical security notices for Noble](https://ubuntu.com/security/oval)
   and transfer the XML through the deployment owner.

   ```sh
   curl -q --fail --proto '=https' \
     https://security-metadata.canonical.com/oval/com.ubuntu.noble.usn.oval.xml.bz2 \
     -o noble.usn.oval.xml.bz2
   bzip2 -dc noble.usn.oval.xml.bz2 > noble.usn.oval.xml
   ```

   Have the approved target supervisor run the next commands on the
   dedicated machine. Keep the scan private. Supply absolute paths. Use
   the same cgroup and privilege controls as launch for `--inspect-host`.
   Do not install packages or change machine policy during verification.

   ```sh
   umask 077
   TZ=UTC oscap oval eval --results "$PRIVATE/noble-results.xml" "$PRIVATE/noble.usn.oval.xml"
   "$RELEASE/verification-worker" --inspect-host \
     --deployment-health "$PRIVATE/deployment-health.json" \
     --oscap-results "$PRIVATE/noble-results.xml" > "$PRIVATE/host.json"
   ```

   A successful scanner exit can report missing patches. Require one
   positive Noble inventory check, complete results, zero matching patch
   notices and fresh scan and feed times covering the entire lease. The same
   24-hour review and 72-hour feed limits apply. Review the trusted scan
   source and match the result hash in `host.json`. These checks cover
   Canonical's published notices. Assess other host software, image provenance,
   kernel, fonts and egress policy separately. A reboot, package update,
   changed CA roots, Bubblewrap, `prlimit`, release or configuration
   requires new measurements and approval.

4. **Prepare the signed activation.** Put these regular files beside the
   trusted release executable. Keep the machine's identity, private keys,
   raw scan and mutable health file outside the release.

   | File | Reviewed input |
   | --- | --- |
   | `capacity.json` | The original successful Scenario to Cloud capacity review. |
   | `host.json` | The measured enrollment, target boot and package fingerprints with the notice scan receipt. |
   | `security.json` | The exact review of both binaries, runtime and upstream versions. |
   | `issuer.json` | A public RS256 JWKS snapshot from the authorized Scenario Authenticator issuer. |
   | `origins.json` | Up to eight exact approved HTTPS origins. Start with `[]` for fixtures. No credentials, path, port or trailing slash. |

   ```sh
   "$RELEASE/verification-worker" --prepare > "$RELEASE/release-manifest.json"
   ```

   The [release envelope](../../../packages/resource-deployment/release_trust.go)
   binds the executable, runtime and all five files. The external deployment
   authority reviews the exact inputs and returns `release-manifest.sig.json`.
   Verify the selected digest, signer and executable through an independent
   channel before execution. The worker regenerates canonical bytes and
   verifies that signature at launch.

## Hand off to checkout

Run under the deployment supervisor with an unprivileged dedicated account,
a clean environment, a read-only release and a fresh, owner-only mode 0700
state directory. For a disposable disk, supply a dedicated ext4 scratch
filesystem on a plain cryptsetup mapping mounted `nosuid,nodev,noexec`.
Generate the key in memory at first boot and discard it on detach.
The launcher checks mount flags and the cryptsetup device identifier.
The supervisor remains responsible for the key, backups and host policy.
A memory-only `nosuid,nodev` tmpfs is also supported with zero swap.
Do not use a regular checkout directory for worker state.
Require `NoNewPrivileges`, no swap,
at most 2 CPUs, 3072 MiB of memory and 384 tasks in the worker's cgroup.
Keep checkout and its secrets outside that cgroup. The following is the
process contract for the approved supervisor.

```sh
"$RELEASE/verification-worker" --public-key "$APPROVED_PUBLIC_KEY" \
  --key-id "$APPROVED_KEY_ID" --sha256 "$APPROVED_MANIFEST_SHA256" \
  --deployment-health "$PRIVATE/deployment-health.json" \
  --live-capacity "$PRIVATE/live-capacity.json" \
  --state "$PRIVATE_STATE_DIRECTORY"
```

The deployer supplies the trusted public key outside the artifact. The
worker does not modify host policy. Attach a private pipe to standard
input and keep the supervisor's write end open without sending any data.
Closing the pipe stops the worker. Detached launches and regular files
are refused. Use
the two authenticated reads from step 2. Keep `capacity.json` in the
signed release unchanged. Deliver a fresh copy of the successful capacity
response to the mutable path outside the release, alongside current
deployment health. Replace each private file atomically every minute.
Only successful responses for the original binding can renew eligibility.
Missing, changed, stale, partial or unhealthy evidence stops the worker.
The launcher checks within five seconds and at the observation deadlines,
at most 120 seconds from the producer's UTC timestamps.

Immediately before the scheduled cutoff, refresh once while eligible.
Stop new orders at cutoff. Keep supplying deployment health while the
last matching review covers in-flight work. Do not renew a draining
rental or extend its deadline. A failed isolation, storage or browser
check prevents startup. Below 16 MiB free space, admission closes while
existing buyers can still retrieve completed reports.
Close routing immediately when the process exits. If enrollment, funding,
issuer approval or provider capacity is revoked, close the supervising pipe
and stop ingress without waiting for a health timeout.

Wait for one `READY` object from the trusted launch pipe. The browser
handshake and the desktop and mobile fixture checks share a 45-second
execution deadline. A worker that misses it cannot offer capacity.
Confirm `isolation=dedicated-v1`, one slot and the original `admit_before`,
`lease_ends_at`, `target_sha256` and `binding_sha256`. Match the worker digest,
runtime identity, compiler and reviewed client SHA-256. Pass `url` and
`certificate_pem` through the private
supervisor channel. For the tagged LPBS rehearsal these correspond to
`LPBS_TEST_DEVICE_CONTROL_URL` and `LPBS_TEST_DEVICE_CONTROL_CERT_PEM`.
Preserve the PEM newline. Never learn the pin from a listening port.
Each restart rotates the leaf and requires a new trusted handoff.
Only numeric IPv4 loopback HTTPS is admitted. Never expose or forward it.

LPBS authenticates with its sole verification role. It supplies the
[opaque buyer partition](site.go) on every request except capacity.
An HTTPS preflight or job also requires the matching site binding.
The trusted checkout owner can derive these values, so its isolation
and authorization remain part of the security boundary. The
[dedicated client](dedicated.go) pins the TLS leaf before sending a token.
Checkout and worker require matching isolation headers. The worker returns
the original UTC cutoff. Read one available slot through LPBS and verify
the exact approved site grant before admitting any new order.

## Release the worker copy

Once LPBS has durably stored the verified ZIP, it can release the worker
copy before capture. Call `DELETE /api/v1/verifications` over the same
pinned connection, with the service credential, isolation header, original
buyer partition and `Idempotency-Key: service-order:<uuid>:job:<uuid>`.
Omit the site grant, query and body. Only the checkout role has this
operation. The worker never needs a buyer's private credential.

| Response | Checkout action |
| --- | --- |
| 204 | Record confirmation. This includes a repeated deletion or reservation of a missing key to prevent late execution. |
| 409 | A job is running. Retry the same key after the indicated delay. |
| Other response or lost reply | Keep deletion unconfirmed and retry through the original worker. |

The worker removes the page URL, site grant, input hash, checks and images.
It keeps the partition, job identifiers, status, timing and cost so that
replays cannot start a second job. As a fallback, pruning runs before
reads and submissions and clears checkout copies aged one hour or more.
An idle or stopped worker cannot run cleanup. Retire its encrypted volume
at lease end. LPBS owns buyer access, expiry and erasure of the delivered
ZIP. Files the buyer has saved remain under the buyer's control.

## Confinement and shutdown

- Bubblewrap isolates the API filesystem, processes and network. Only a
  private state subdirectory, a local listener and a host broker cross the
  boundary alongside the reviewed read-only runtime and temporary mounts.
  The host retains one validated public address per approved origin per
  lease and passes only connected port-443 sockets. The worker verifies
  HTTPS names and certificates. Caller credentials and cookies never go
  to the target.
- The browser gets a fresh, narrower namespace per job with no state or
  listener. A [Linux seccomp filter](https://docs.kernel.org/userspace-api/seccomp_filter.html)
  restricts socket creation to Unix IPC and blocks additional kernel
  interfaces. The worker checks a real socket denial before opening a page.
  Anonymous page requests use the bounded standard-I/O broker.
  The browser runs inside that job boundary without a second Chromium
  renderer sandbox. The sealed process cannot create further namespaces
  or use the host's privileged helper. Keep those restrictions in force.
  Account for the shared kernel in the deployment review.
- The state lock and quotas are local to one worker. The API uses a
  private SQLite database with buyer-scoped rows, secure deletion enabled
  and a size guard below 512 MiB. LPBS retains each verified ZIP. Close
  checkout before replacing the release or rotating the issuer. A restart
  can recover only the same signed release while admission is still open.
- During drain, new admission closes and the running worker continues
  serving accepted receipts. Reconcile outstanding deliveries through
  LPBS. The launcher stops the worker at lease end. Preserve required
  receipts separately and retire the private volume through the approved
  retention and erasure procedure. Stopping the worker does not erase it.
- The worker cannot observe early provider cancellation or issuer
  revocation. The supervisor must close ingress immediately on either.
  Recheck actual host egress policy, time synchronization, patched runtime,
  quotas, tenant trust, erasure and recovery independently. A process
  namespace shares the host kernel. Keep the host dedicated and complete
  the [commercial gates](RELEASE.md#before-enabling-hosted-orders) before
  considering any public access.
