# API Endpoints

Onboarding business operations use generated unary Connect-RPC procedures.
The machine-readable source is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json);
the API registry and endpoint generator keep it aligned with the running
handlers. Requests that support another node carry a `target` field and use the
same generated procedure address for local and remote calls.

## Operational REST exceptions

The two health routes are dependency-free `ops_probe` checks for lifecycle
managers, load balancers, and curl. The icon route serves an app's own picture
to an `<img>`; the id is looked up in the library and never used as a path. See
[`REST_EXCEPTIONS.md`](../internal/REST_EXCEPTIONS.md) for the ownership rule.

| Method | Path | Use |
|---|---|---|
| GET | `/health` | Infrastructure health probe |
| GET | `/api/v1/health` | Client-facing health alias |
| GET | `/api/v1/library/icons/{app}` | An app's own picture, or 404 |

## Connect services

Each row is invoked with `POST /<fully-qualified-service>/<method>` by a
generated client. The exact fully-qualified paths, request fields, governance,
and CLI mappings are in `.vrooli/endpoints.json`.

| Service | Methods | Purpose |
|---|---|---|
| `LibraryService` | `GetOverview`, `ListApps`, `GetApp`, `ListParts`, `AwaitChange`, `OpenApp`, `PlanChange`, `ApplyChange`, `GetChange`, `ListChanges` | The one list of every app and engine, and the one way to change it. |
| `KeysService` | `ListKeys`, `CheckKey` | The keys a person brings, who wants them, and whether they are here. `CheckKey` uses a stored key once at its own provider, with a question that costs nothing. No message can carry a value. |
| `HouseService` | `GetHouse`, `SetWorld` | The rooms, the chosen world, and the product's name. |
| `SetupService` | `GetSetup`, `ListWants`, `PlanSetup`, `ExportSetup`, `GetRecovery`, `StartPracticeRestore`, `GetLeaving` | The paragraph that describes this computer, as one plan. `LibraryService.ApplyChange` makes it. Leaving is only described; a person runs the line. |
| `FirstJobService` | `GetJobForm`, `StartJob`, `GetJobRun`, `DecideJob`, `StopJob`, `ListRepeats`, `SaveRepeat`, `RemoveRepeat` | A ready-made job on a copy of a project, and its repeats. |
| `ComputersService` | `ListComputers`, `CreateInvite`, `ListKnocks`, `AnswerKnock`, `ListWaiting`, `QueueChange`, `CancelWaiting`, `PlanMove`, `StartMove`, `GetMove`, `GiveBack`, `ListNearby`, `AskToJoin`, `GetAsk`, `SetLevel`, `AskForMore`, `RestartComputer`, `ForgetComputer` | A person's computers. Always answered here. What Vrooli Bridge cannot do yet answers `unimplemented` with a sentence. |
| `MovingService` | `HandOver`, `TakeIn` | One computer's side of a move, asked by the computer where the person said yes. |
| `OperatorInputsService` | `ListOperatorInputs`, `ResolveOperatorInputs` | Read pending questions and submit typed answers. |
| `ReadinessService` | `GetReadiness` | Everything that the chosen apps need, and what is missing or not known. |
| `ApplyService` | `GetApplyPlan`, `ReviewApply`, `StartApply`, `GetApplyRun`, `CancelApply` | A yes to a selection that is already in the settings. Web Console uses it. Same engine as the library. |
| `SelectionService` | `CreateHandoff`, `GetHandoff` | The choices for another computer: scenario-to-cloud leaves them, Bridge reads them. |
| `CredentialsService` | `ProvisionCredential`, `DiagnoseCredentials`, `RevealCredential` | Relay a write-only value, diagnose the authority, and reveal exactly one value to a verified human with the onboarding write capability after explicit confirmation. `RevealCredential` is the single value-returning procedure; it is audited without the value. |
| `HostService` | `ListHostRequirements`, `PatchHostSafeguardConfig`, `SetNotificationRecipient` | Read host requirements and delegate the two governed writes. |
| `OperatorStateService` | `GetOperatorState`, `PatchOperatorState` | Read or field-mask patch the single operator-state document. |
| `GlossaryService` | `SearchGlossary`, `SearchConfiguration` | What a word means, and on which screen something is changed. Search Hub asks. |

## Error and security contract

Connect errors preserve `invalid_argument`, `unauthenticated`,
`permission_denied`, `unavailable`, `deadline_exceeded`, `aborted`, and
`internal` distinctions. Mutation authorization consumes the verified principal
installed by `api-core/authn` and the shared onboarding capability; credential
values are write-only. The AuthService is a browser-only facade: it returns
identity metadata, never exposes the session cookie to JavaScript, and does not
own accounts or token signing. See [`ERROR-HANDLING.md`](../internal/ERROR-HANDLING.md)
and [`SECURITY.md`](../internal/SECURITY.md).

## Auxiliary browser authentication

The UI-only `AuthService/Login` procedure is mounted at
`/vrooli.vrooli_onboarding.v1.auth.AuthService/Login`. It forwards sign-in to
Scenario Authenticator and establishes the HttpOnly onboarding session cookie;
it is intentionally not part of the onboarding operator/CLI endpoint catalog.
