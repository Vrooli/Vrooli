# Website verification for agents and CI

The plugin contains one command, its stdio configuration and the
[verification skill](../skills/verify-website/SKILL.md). Chromium runs on
the service. A standalone agent needs no Vrooli installation, Go, Node
or local browser. This release path supports private checkout rehearsals
and read-only retrieval. There is no public seller or production signature.

## Install from a trusted archive

Choose the exact client for the agent host. The verifier's `--targets`
lists architecture, Go target and executable path. Release IDs are
`linux-amd64`, `linux-arm64`, `macos-arm64` (Apple Silicon), `macos-amd64`
(Intel Mac) and `windows-amd64` (Windows x64). A package can be built
before native checks are complete. Require the release owner's native
results for your selected target before relying on it.

Obtain the target-specific verifier, release public PEM, key ID and
approved archive SHA-256 through an independent trusted channel. An
archive's own checksum cannot establish its source. The incoming directory
holds `client.tar.gz`, `release-manifest.json` and
`release-manifest.sig.json`. Keep the public key and verifier outside that
directory. Choose a new absolute plugin path under your own account.
The verifier checks the detached signature, pinned digest, CPU, executable,
MCP command, skill layout and toolchain before installing any files.

On Linux or macOS, use a native terminal and the verifier selected above.

```sh
plugin="$HOME/website-verification"
"$TRUSTED_VERIFIER" --dir "$INCOMING" --public-key "$PUBLIC_KEY" \
  --key-id "$KEY_ID" --sha256 "$EXPECTED_SHA256" --install "$plugin" || exit 2
client="$plugin/verification/bin/device-control-verification"
```

On Windows, use PowerShell under your normal account.

```powershell
$plugin = Join-Path $HOME 'website-verification'
& $TrustedVerifier --dir $Incoming --public-key $PublicKey --key-id $KeyID --sha256 $ExpectedSHA256 --install $plugin
if ($LASTEXITCODE) { throw 'Verification client installation refused' }
$client = Join-Path $plugin 'verification\bin\device-control-verification.exe'
```

Stop if platform security refuses the executable. Keep operating system
signature and quarantine controls enabled. The native install leaves the
shell's PATH and agent settings unchanged.

### Update or remove

Keep the signed incoming directory. The installed manifest and signature
serve as its receipt. Repeating the same installation checks every file.
Close any clients first and keep reports and settings outside the plugin.

- To upgrade, repeat the install command with the new signed directory
  and approved digest. Add `--previous` with the absolute path of the old
  signed directory. Both must belong to the same target, key and role.
- To remove, use the same trusted inputs for the installed release and
  replace `--install` with `--remove`. This also works before a key rotation.
  Remove the host's MCP entry separately.
- If the receipt, files or contents changed, the verifier refuses the
  operation. Preserve the directory for review and use a fresh destination.

For an archive-only handoff, replace `--install` with `--out` and a new
private file path. This writes the verified snapshot without running
anything. The optional GNU/Linux `verification/install.sh` copies only
the executable to a user bin directory and has no managed plugin receipt.

## Connect a stdio agent

A plugin host can load plugin.json and mcp.json from the extracted root.
Otherwise register the absolute installed executable as the command, with
`--service` as its first argument. The included [skill](../skills/verify-website/SKILL.md)
explains the tools. Configure the endpoint in the host before invoking them.
No endpoint, secret, shell script or price ceiling belongs in tool arguments.

Without an endpoint, the installed command supports offline discovery.
It can list all seven rehearsal tools, but it cannot start a job. Choose
the local rehearsal or existing order setup below. Run
`"$client" --service --ready` with those settings and restart the agent's
stdio process after changing them. The available tools reflect the
configured access. Increasing a budget cannot connect a missing endpoint.

For a current MCP host, call `server/discover` and include the following
`params._meta` fields on discovery, `tools/list` and each `tools/call`.
Use your actual client identity. Add `io.vrooli/idempotencyKey` on calls
that need a stable request key. The key is a retry identifier only.

```json
{
  "io.modelcontextprotocol/protocolVersion": "2026-07-28",
  "io.modelcontextprotocol/clientInfo": {"name": "release-check", "version": "1"},
  "io.modelcontextprotocol/clientCapabilities": {}
}
```

Older clients can negotiate through `initialize` with protocol version
`2025-11-25`, send `notifications/initialized`, then call `tools/list`.
The client keeps order and evidence access scoped to its configured host.

For a local rehearsal use the HTTPS origin and public PEM certificate
provided by the disposable LPBS test server. A zero cap permits discovery
and price lookup. Add `--max-sandbox-usd-minor 100` to the client arguments
only for simulated checkout up to one USD per job.

```sh
export DEVICE_CONTROL_VERIFICATION_SANDBOX_ORIGIN="$ORDER_TLS_URL"
export DEVICE_CONTROL_VERIFICATION_SANDBOX_CA="$ORDER_TLS_CA"
"$client" --service --ready
```

A READY receipt names the check it performed. Offer discovery returns the
test quote and the current count of available browser slots. A busy or
unavailable worker still returns the quote, with `BUSY` or `UNAVAILABLE`
and exit code 2. Only `offer.capacity.status = ready` permits a new test
order. A slot remains unreserved until the service admits the job.
Verified delivery checks the existing report and both digests.
The service never creates an order on startup.

For a first sandbox check, try `fixture://broken` with the request from
the skill. Read the failed report and request both screenshots in the
same MCP session. Try `fixture://healthy` under a new key for a separate
passing example. These are different pages. To compare a repair, keep the
URL and all assertions identical across releases, then call
`website-verification-repeat` with the previous ID and a fresh key.

For read-only HTTPS retrieval use `DEVICE_CONTROL_VERIFICATION_SERVICE_ORIGIN`
instead of the two sandbox variables. Set
`DEVICE_CONTROL_VERIFICATION_ORDER_FILE` to a private file. Use mode 0600
on Linux or macOS. On Windows, use a protected ACL with the current user
as sole owner and sole full-control entry, without inherited permissions.
If this is unavailable, leave buyer data off that host. The file must
contain JSON fields `origin`, `order_id` and `buyer_proof` for
one existing LPBS order. Keep this file outside the project, model context
and CI artifacts. The origin must match exactly. The client checks TLS
certificates, pins public DNS, refuses redirects and limits this connection
to GET. Use `website-verification-order` to recover a reconciled delivery.
The service contract currently accepts sandbox receipts only. No payment
tools are available in retrieval mode.

## Authorize a hosted HTTPS check

A private owner can check an approved page directly. A hosted job also
requires a temporary file from the site's owner. For local practice, the
LPBS qualification fixture can serve an isolated copy of this site. Its
operator supplies the URL and a disposable site directory. Never copy
test grants onto a real site.

1. Send the exact HTTPS check to `website-verification-site-challenge`.
   Use one host-supplied `_meta.io.vrooli/idempotencyKey` for this check.
2. Review the page, assertions and expiry. The authorized site owner can
   serve the returned `grant` object alone as JSON at the returned `path`.
   Never place buyer credentials, session files or the entire response there.
3. Call `website-verification-preflight` with the same check and key.
   A ready response lasts only for that observation. A busy response is
   retryable. For a denial, verify the exact origin, file and expiration.
   Neither operation creates an order.
4. In the same MCP session, run `website-verification` with the same check
   and key. The verifier rechecks authorization before launching. Remove
   the public grant after the run. For a new comparison, use a fresh key
   and obtain a new grant before calling `website-verification-repeat`.

For CI across processes, use `--sandbox-session` with an absolute path
in a private directory and a positive host-approved test cap. The first
command creates an owner-only file bound to the HTTPS rehearsal certificate
and endpoint. The client derives a buyer proof from that session and
your CI label. Checkout isolates the order label by buyer. A new session
means a new order, even with an identical label. Keep the session outside
logs and build artifacts. The example assumes `approved.json` contains
the exact HTTPS check and `CAP` is the approved ceiling in USD minor units.

```sh
session="$(mktemp -d)/session.json"
check_site() {
  "$client" --service --max-sandbox-usd-minor "$CAP" \
    --sandbox-session "$session" --key "$RUN_KEY" "$@"
}
check_site --site-challenge approved.json
# The operator can now serve the exact public grant on the disposable site.
check_site --preflight approved.json &&
  check_site --ci approved.json --out result
```

After a dropped response, rerun only the CI step with the same private
session, key, input and ceiling. Choose another new output directory.
The client checks for the original order before requesting a quote. It can
recover a completed delivery after grant withdrawal or a worker shutdown.
A different buyer or changed input cannot claim it. A new job needs its
own active grant. Keep the session only until retries and review are complete.

## Gate a build

Save this request as check.json, then substitute the approved page and
read-only assertions for your release.

```json
{"url":"fixture://healthy","profile":"standard","expect_text":"Ready","interaction":{"click":"Show details","expect_text":"Details"}}
```

With the local rehearsal settings above, run a baseline and a candidate.
Use a fresh key per check. The output directories must be new.

```sh
"$client" --service --max-sandbox-usd-minor 100 --ci check.json \
  --key baseline-1 --out baseline
"$client" --service --max-sandbox-usd-minor 100 --ci check.json \
  --key candidate-1 --out candidate --against baseline
```

Exit 0 passes. Exit 1 is a product defect with evidence. Exit 2 requires
investigation of missing evidence, authorization, input or infrastructure.
Always retain the private result directory for completed runs, including
exit 1. Compare report.json with the matching JPEGs under evidence/.
comparison.json records changes by viewport and names the prior report.
The before paths are relative to the prior directory. The after paths are
relative to the current one. A changed JPEG alone does not fail the gate.
result.zip is the exact buyer delivery. Keep it private.

For a configured existing buyer order, omit the sandbox budget and key.
The client verifies the requested input against the delivered job.
A local Device Control owner can instead omit `--service` and use the private
socket with the same CI flags and a new key. In this mode `--ready` checks
a real browser fixture and its screenshot.

On Windows, set the same environment variables with `$env:` in
PowerShell. For an existing order on a configured HTTPS origin, a CI step
can preserve the command's exit status as follows.

```powershell
& $client --service --ci check.json --out candidate --against baseline
exit $LASTEXITCODE
```
