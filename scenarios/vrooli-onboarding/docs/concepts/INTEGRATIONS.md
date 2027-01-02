# Integrations

## Apps on this computer

| App | What onboarding asks | Without it |
|---|---|---|
| Agent Manager | To run a coding agent on a copy, and which agent does the work | The first job says what is missing; the rule is left out |
| Workspace Sandbox | To run a project's tests on a copy, and to undo what was kept | The first job says what is missing |
| Data Backup Manager | Where copies go, the last one, to practise with one, and to save app data through its existing targets, plans and runs | "We cannot say whether there is a copy"; the rule is left out; the save section says it cannot save |
| Notification Hub | The quiet hours, and which phones and tablets get alerts | The rule and the phones are left out |
| Vrooli Bridge | Which computers are joined, what each allows, who asks to join, and to carry a question or a folder there | The list shows this computer and says why; changes go on waiting |
| Compute Manager | What a rented computer costs, and to end the rental | "We cannot see the bills now"; nothing is given back |

A question never wakes an app. Work a person asked for does. The code is in
`api/internal/neighbours`. The way coding agents work is in the profile
[`first-job.json`](../../.vrooli/agent-manager/first-job.json): always on a copy, and
nothing is saved without a yes. An Agent Manager that does not know the profile yet
gets it with the first job. Its role is "Who does the work"; a person changes
that in Agent Manager.

**Whose yes it is.** Agent Manager takes a yes, a no or a changed profile only from a
person it can verify itself. Onboarding cannot vouch for one, also not when they are
signed in here, because that sign-in is not made out to Agent Manager. So keep is
refused with the page in Agent Manager where the person answers, and an answer given
there counts here. We never answer in our own name.

**Ending a rental** goes to Compute Manager with the person's own proof from this
request. Onboarding has none of its own for it, so it cannot end one by itself.

**What Vrooli Bridge cannot do yet** is refused with a sentence, never promised:
finding computers nearby and joining one from here; restarting one.

### Connecting another computer

In **Computers → Add a computer**, choose Windows or Mac or Linux and review
the setup before copying anything. The invitation uses the fixed tag in this
installation's release receipt. An unverified release, a development checkout
without a matching receipt, or an older Bridge that cannot confirm the command
or the inventory permissions prevents this invitation. A Linux owner who
independently verified a specific release can use the
[Bridge procedure](../../../vrooli-bridge/docs/guides/add-a-machine.md#join-from-the-machine).

Check the release, download source and Bridge address. On Windows the command
runs in PowerShell. Administrator approval installs the Vrooli tools and
source files and sets Bridge to start with Windows. The `minimal` profile
adds no apps. Declining the subsequent pairing request leaves the local
installation in place.

1. The new computer sets its own `look-only` limit. It asks to join without a
   pairing code. This gives it no rights on the first computer.
2. The owner compares the request ID and three words on both screens. Choose
   **No** if they differ. A new **Look only** approval grants the `inventory`
   preset. It covers Vrooli and Bridge reads such as hardware and status.
   Viewing other apps, changing settings and sending jobs require more access.
3. An explicit **Run jobs** or **Do anything** approval expands what the
   controller may request. A limit set on the other computer still applies.
   Lifting it there can enable previously approved operations immediately.
   A returning identity keeps previous grants. Review both the Bridge grant
   and the computer's own limit before assuming access has narrowed.

An existing computer's **Look only** setting uses the ordinary Bridge
`read-only` preset, which allows reads across apps. The controller changes
its own grant. Only a person on the joined computer can lift a local limit
there. **Ask for more** sends that person a request through Bridge.

The issuing screen also carries non-secret typed invitation details: the
controller address and Ed25519 identity, fixed signed release, minimal
look-only profile, exact `vrooli:read` and `vrooli-bridge:read` scopes,
necessary components and target computer. The receiving Cepheus app validates
those details locally, then asks the installed Bridge agent for one timed
request through its existing pairing protocol. It never treats command text as
input and never creates a second node identity. The same request words,
fingerprint, approval, refusal, expiry, cancellation and controller mismatch
are shown before or instead of connecting. A paired computer can reconnect to
the same controller; a different controller is refused until disconnected.
Only a non-secret attempt record (join id, public controller key, deadlines and
a fixed typed failure code) is kept; invitation details, command text,
confirmation words, raw agent output and tokens are never persisted. The typed
failure code separates browser sign-in/HTML responses, timeouts or unreachable
routes, refused connections, untrusted/redirected routes, controller mismatch,
refusal and expiry. Older unknown codes map to the generic `unavailable` path
and never change authority. If Vrooli Onboarding restarts between asking to
join and the owner's decision, following that join reports the durable approved
agent when its saved controller pin and node id exist. Otherwise it reports the
same safe typed next step to review the exact invitation and ask again while it
is still valid. It starts no second agent and does not approve or pair on its own.
When an active reviewed join fails as unreachable for a literal RFC1918 IPv4
controller, the failure detail may suggest this computer's current private IPv4
on that route for comparison with the controller's Add a machine screen. That
address is selected in memory from the OS routing table only, never persisted,
logged, sent to telemetry, or presented as proof of a firewall fault; it is
omitted when the route or address is not safely usable.

When an invitation is valid and for this controller but this computer lacks the
matching signed release or Bridge agent, **Connect this computer** offers the
existing reviewed managed connection only for that exact invitation release.
It shows the fixed version, publisher/source, included Vrooli CLI, matching
Bridge CLI and agent, storage and decision code; review triggers no install and
confirmation requires the person at this computer and the exact review digest.
Installing that small bundle needs no full setup and does not pair this
computer, grant access, publish anything or start a join. On success the same
invitation is checked again and **Ask to join** remains a separate user choice.
Unsupported computers, damaged or different versions, expired invitations,
controller mismatches and missing matching signed media are stated plainly
instead of offering an unsigned shortcut. A verified managed runtime receipt
selects its fixed release for invitation checks without depending on a running
local controller; damaged selections fail closed. Where the
platform provides a parent-death signal, a waiting child agent stops with
Onboarding instead of being left orphaned.

An approval is bound to the request that is still asking: a missing,
incomplete, expired or overlong request is refused before Bridge is asked.
Requests carry Bridge's short deadline and never last more than seven days.
Removing a computer revokes its connection. Its queued changes are dropped with
a message and never run if the same node is seen again, and it needs a new
approval to join again. When a computer wakes, queued work is planned again
against the current versions and rights. Reduced scope holds the work without
planning it until rights return, and a plan with a new warning waits for the
person to read it. Viewing an existing computer through its own authenticated
address needs no enrollment or worker install and never permits changes.

**An app that moves takes its keys along.** The plan names each key that the app cannot
work without, that is stored here and that is missing there, so the yes to the move is
the yes to that. After the app's data is in place and before the app starts, Bridge
sends each key encrypted to that computer's own key store, and we wait until it says
that it has it. Onboarding never sees a value. If the move goes back, only the keys it
brought are taken away again. A key that was there already is left as it is. A key that
is missing on both computers is named for the person to enter. When an app comes back
to this computer its keys stay there and none comes back: no computer hands out keys.

Whether a coding agent is signed in is asked with the local check its
`resource.json` declares (`harness.sign_in_probe`). It costs nothing and stays on this
computer. An agent without such a check is shown as not known.

**Which coding agents there are** is Agent Manager's to say, also while it sleeps:
onboarding reads its `config/role-policy-catalog.json`. Offered is every role beneath
the default one that names a single agent. Who is paid follows from the model of that
role in the agent's `model-policy.json`; the key that takes, from its `resource.json`.
So a new agent needs no change here, except its maker's page in `rules.json`. All are
offered, first those that work, each other one with what is missing and where a
person mends that. The code is `api/internal/setup/agents.go`.

A role whose model runs on this computer is offered as "A model on this computer". The
part that runs it says in its own `model-policy.json` how much graphics memory and disk
that takes; when this computer has less, the reason is shown and no way to mend it. The
role on Vrooli credits is not offered yet (`notOffered` in `rules.json`).

## Current ownership

Scenario requirements are declared in `service.json#integrations[]`. Integration
Hub owns owner-scoped connection metadata and explicit scenario/context
bindings. Its reviewed key catalog covers model, search, research, media,
payments, deployment, data, analytics, and other portfolio services; selected
providers have fixed-endpoint acceptance checks. Google account selection is a
specialized Hub flow. A catalog entry alone does not promise an OAuth/device
driver, tool implementation, or supported scenario binding. API Library owns
searchable external API, MCP, and repository discovery, including unreviewed
leads that cannot create Hub connections. See the Hub owner guide at
[`scenarios/integration-hub/docs/START-HERE.md`](../../../../scenarios/integration-hub/docs/START-HERE.md),
the [connection contract](../../../../docs/configuration/integrations/connections.md),
and [API Library discovery](../../../api-library/README.md#search-outside-the-built-in-directory).

Onboarding reads declared requirements in
[`checkup.go`](../../api/internal/checkup/checkup.go). It emits a deferred readiness
item containing the connector name, purpose, requested scopes, required flag,
and multi-connection note. It does not query Integration Hub, compare a
manifest's requested scopes with a connection, create a binding, or prevent
scenario startup. No connection binding is stored in Onboarding's
`operator-state.json`.

This behavior is covered by
[`TestV2ReadinessReportsDeclaredIntegrationsWithoutFabricatingProviders`](../../api/internal/checkup/checkup_test.go).
The UI presents the deferred status and any declared requirement. The current
Web Console consumer uses Integration Hub directly through
[`integration_hub_client.go`](../../../../scenarios/web-console/api/integration_hub_client.go).

## Deferred onboarding flow

The deferred step is intentional: it reports what a scenario declares but does
not invent a connection or imply that a supported provider flow exists. Hub
connection management and onboarding's manifest resolution have different
scopes. Owners can manage supported Hub connections directly, but onboarding
does not turn scenario declarations into Hub bindings.

For the manifest field and its present readiness behavior, see
[`docs/configuration/scenarios.md`](../../../../docs/configuration/scenarios.md#scenario-integration-declarations).
For resource-owned credential behavior, see
[`docs/configuration/secrets.md`](../../../../docs/configuration/secrets.md).
Do not change the step from deferred until the owner implements and validates an
explicit manifest-to-connection workflow, including scope and multi-binding
semantics.
