# Integrations

## Apps on this computer

| App | What onboarding asks | Without it |
|---|---|---|
| Agent Manager | To run a coding agent on a copy, and which agent does the work | The first job says what is missing; the rule is left out |
| Workspace Sandbox | To run a project's tests on a copy, and to undo what was kept | The first job says what is missing |
| Data Backup Manager | Where copies go, the last one, and to practise with one | "We cannot say whether there is a copy"; the rule is left out |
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

**Changes on another computer** follow the same rules as changes at home. The first
computer has full control of every computer that joined it, and joining is the one yes.
Bridge signs which person at which computer asks, so nobody else can. Below full
control, which somebody has to set on purpose, everything is shown and nothing changes.
A limit set from here is lifted here. One that a person set at the other computer is
lifted there: "Ask for more" sends them the question through Bridge. It goes one way: a
joined computer has no rights here.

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
