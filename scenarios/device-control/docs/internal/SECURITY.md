# Authority, privacy and incident response

## Data Sensitivity

A screen shows what the person can see, including account details, messages and other applications. Treat raw pixels, video, site storage, traces and report files as private. URLs and element text can contain personal data. The [data guide](../concepts/DATA.md) identifies the stores, age policy and deletion boundaries.

| Material | Handling |
| --- | --- |
| Native lease and browser grant | Keep with the current actor. Use the session ID for inspection. Never copy a bearer into a timeline or a bug report. |
| Personal tab and profile | Explicitly share the intended target. Keep other tabs, cookies and the operating system out of scope. |
| Input and clipboard | Enter secrets during a private handoff. Suppress sensitive input in the semantic record. Do not rely on a text filter to protect pixels. |
| Screenshots and video | Stop recording before sensitive work. Confirm the preview, masks and recipients before export. [Capture limitations](../concepts/REDACTION.md) apply. |
| Automation and evidence | Review literal values, targets, screenshots and each nested step. A recording is a candidate for reuse. Require an explicit review of any new effect. |
| Buyer order file | Keep in a private directory. The bearer can retrieve private output. Share a sanitized finding, never the file. |

## Threat Model

A webpage can trigger requests to local services. A caller can also supply misleading identity headers, a workflow can reference a different target and a disconnected controller can submit old input. Check scope at the destination for every effect. Revalidate transient targets, control ownership and revocation. After uncertain delivery observe the result before repeating an action.

The local workspace assumes a trusted machine. Bind it to loopback or the approved ingress. Keep untrusted code off the operator host. Browser origin checks address cross-site requests. A general-purpose network client can construct HTTP headers. Never expose the operator listener as a public service. Only the [dedicated worker](../../verification/DEDICATED.md) belongs behind the approved hosted verification channel.

## Auth And Authorization

1. **Local access** starts at [operator.Open](../../api/internal/operator/local.go). A person opening the application gets the local workspace immediately. A verified agent run is a trusted operator of the machine's local tools by default, so it lists and controls devices and drives the browser without a per-run grant. Protection is an opt-in exception: `operator.Protect` names a specific resource that stays refused to agents, and the registry is empty unless an owner names one. A rejected credential, a cross-site request, an unverified asserted identity and a request to a protected resource cannot fall back to local access. Keep checks for missing and failed credentials distinct.
2. **Agent access** is the trusted default for the local tools. A managed browser opens a fresh real-Chrome context; attach to a personal tab still needs the person's explicit tab share because it exposes their own signed-in session, not because the agent is refused. Scope the target and permitted destinations. A custom profile can restrict this. A run cannot claim a session by supplying another actor's identifier.
3. **Native input** requires a current exclusive lease. For a remote device, Bridge establishes reach and allowed operations. The local strategy verifies feasibility. A direct Studio desktop additionally requires local enrollment and confirmation in the active GUI login.
4. **Observation** never grants control. Starting control, starting capture and allowing transfer are separate decisions. Verify [browser ingress](../../api/browser/ingress.go) before exposing a workflow, evidence or callback route.
5. **Paid access** covers only the ordered verification. Match the buyer, site, checks, resource limits and artifact. The seller controls order state. Do not forward any private workspace authority to a worker.

## Secrets

Keep provider secrets with Integration Hub or the credential authority. Browserbase is an explicit provider choice. AI analysis requires the selected funding route and consent. Do not silently switch to a cloud browser or remote inference after a local failure. Use secret references in saved programs. Suppress request headers, signed URLs, grant receipts and private step data in diagnostics.

## Device authentication boundary

Device unlock is distinct from ADB trust, display power, app login, and human
authentication. Profiles are reference-only rows in device-control SQLite;
Vrooli's credential authority is the sole secret store. Provisioning accepts a
bounded stdin stream, and unlock resolution exists only in memory for one
lease-scoped transaction. The Android adapter maps numeric digits to named
key-code events, never `adb input text`, and clears its temporary buffer.

An unlock is successful only after a fresh keyguard probe reports
`lock_state=unlocked`. A successful ADB command, a dismissed animation, a
foreground package, or a screenshot cannot prove authentication. The default
policy is one attempt with no automatic retry. Provider absent, provider
unavailable, and unconfigured are separate outcomes. Password, pattern,
biometric, and unknown OEM paths fail closed or report `human_required`.

Unlock requests require the same exclusive device lease as every other verb.
Safe audit metadata records profile id, method, provider state, attempts,
outcome, and state transition; it never records the credential reference value
or resolved secret. UI and CLI surfaces show only profile metadata and typed
next actions.

These policy questions remain open for the first physical-device strategy:

1. **Redaction policy.** Authorized local captures are unredacted by default.
   Optional transforms cover configured regions or text patterns and do not
   semantically classify screen content. External sharing and publication keep
   their own approval and retention boundaries.
2. **Unattended agent control.** Should an agent ever hold a device lease
   without a human present? This is a policy question, not a technical one;
   the bounds and audit make it *safe to observe*, not automatically
   *appropriate to allow*.
3. **Grant granularity.** Per-consumer scoped grants — by device, by verb
   class, by time window — versus a single all-or-nothing control grant.

## Desktop security invariants

- Preserve any current login owner. A different user session or an ambiguous seat cannot acquire an existing grant. Verify both the effective desktop session and each platform permission.
- Keep the unconfigured helper idle. Confirm the current API runtime and helper generation before lifecycle changes. A cleanup receipt and observed process exit answer different questions.
- Bind pointer, keyboard, semantic and clipboard writes to the current control epoch. Cancel in-flight work on transfer. Screen delivery and presented cursor motion are passive.
- Revoke Studio and Bridge reach independently. An explicitly enrolled Studio-only desktop stays out of Portal discovery. A discoverable display still needs a lease to accept input.

## Open Security Decisions

Before expanding distribution, qualify the actual compositor, macOS permissions and remote route on each host. Record the operating system, consent outcome and typed failure. A private nested desktop proves the tested path only. Review sensitive fields in every new recording source and deny unreviewed evidence transfer.

## Security Gaps

There is no general guarantee of automatic video redaction. A retained recording can include pixels outside a field the system recognized. Treat any possible exposure as an incident. Stop sharing, release or revoke the affected controller, restrict access to artifacts and determine the affected scope from metadata. Work through the secret owner for any necessary rotation. Do not paste the content into logs or chat.

## Cross-References

- [`../concepts/DATA.md`](../concepts/DATA.md) — data ownership and retention
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — external services and secrets
- [`ERROR-HANDLING.md`](ERROR-HANDLING.md) — error response behavior
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved security debt
