# API Endpoints

Onboarding business operations use generated unary Connect-RPC procedures.
The machine-readable source is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json);
the API registry and endpoint generator keep it aligned with the running
handlers. Requests that support another node carry a `target` field and use the
same generated procedure address for local and remote calls.

## Operational REST exceptions

Health probes accept ordinary HTTP requests from lifecycle managers, load
balancers and curl. The icon route resolves the app id through the library.
It never treats the id as a file path. See
[`REST_EXCEPTIONS.md`](../internal/REST_EXCEPTIONS.md) for the ownership rule.

| Method | Path | Use |
|---|---|---|
| GET | `/health` | Infrastructure health probe |
| GET | `/api/v1/health` | Client-facing health alias |
| GET | `/api/v1/library/icons/{app}` | PNG bytes with an ETag, 304 for a matching tag, 404 when missing or 503 when unavailable. Errors are plain text. |
| POST | `/api/v2/handoff` | Bridge sends its JSON request to the same selection service as `CreateHandoff`. Write access is required. |

The [Bridge adapter](../../api/handlers/handoff/rest.go) accepts the target,
machine and node identifiers, node kind and optional desired selection.
It returns JSON. A malformed request receives 400, a missing identity 401,
insufficient access 403 and a failed precondition 412. Other failures return
500. Each error body has an `error` string.

## Connect services

Each row is invoked with `POST /<fully-qualified-service>/<method>` by a
generated client. The catalog lists the exact procedure paths and CLI mappings.
The generated client types define the request and response fields.

| Service | Methods | Purpose |
|---|---|---|
| `LibraryService` | `GetOverview`, `ListApps`, `GetApp`, `ListParts`, `AwaitChange`, `OpenApp`, `PlanChange`, `ApplyChange`, `GetChange`, `ListChanges` | The one list of every app and engine, and the one way to change it. `GetOverview` also returns the resolved onboarding state root and the source used to select it. |
| `KeysService` | `ListKeys`, `CheckKey` | The keys a person brings, who wants them, and whether they are here. `CheckKey` uses a stored key once at its own provider, with a question that costs nothing. No message can carry a value. |
| `SupportService` | `GetSupport`, `RefreshSupport`, `SetInvitation` | Read supporter access, refresh it from the website, and manage the invitation. |
| `AccountService` | `GetAccount`, `StartSignIn`, `GetSignIn`, `SignOut` | Connect the website account used for supporter benefits. This grants no access to the computer. |
| `PermissionRegistryService` | `ListPermissions`, `ReadPermission`, `WritePermission` | List the available permissions, inspect a decision or update it. |
| `HouseService` | `GetHouse`, `SetWorld` | The rooms, the chosen world, and the product's name. |
| `SetupService` | `GetSetup`, `ListWants`, `PlanSetup`, `ExportSetup`, `GetRecovery`, `StartPracticeRestore`, `MakeRecoverySheet`, `GetLeaving`, `PlanLeaving`, `ConfirmLeaving` | A plan for this computer. `LibraryService.ApplyChange` applies it. `PlanLeaving` freezes one removal plan from recorded ownership and `ConfirmLeaving` rechecks the reviewed version against live ownership before returning the guarded terminal lines. Neither removes anything, runs a shell or mints a credential. A person runs the lines. |
| `HeldCopyService` | `DescribeCopy`, `ListCopy`, `StartRecovery`, `GetRecovery` | Owner-only relay to Data Backup Manager. Inspect a mounted backup, select items, restore into new folders and check each result. Even preview and status require write authorization. |
| `FirstJobService` | `GetJobForm`, `StartJob`, `GetJobRun`, `DecideJob`, `StopJob`, `ListRepeats`, `SaveRepeat`, `RemoveRepeat` | A ready-made job on a copy of a project, and its repeats. |
| `ComputersService` | `ListComputers`, `CreateInvite`, `ListKnocks`, `AnswerKnock`, `ListWaiting`, `QueueChange`, `CancelWaiting`, `PlanMove`, `StartMove`, `GetMove`, `GiveBack`, `ListNearby`, `AskToJoin`, `GetAsk`, `SetLevel`, `AskForMore`, `RestartComputer`, `ForgetComputer`, `PlanBring`, `StartBring`, `GetBring`, `StopBring`, `ContinueBring` | Manage trusted computers, permissions, pending changes and transfers. Check `can_discover` before asking for nearby computers. Invitations work without discovery. |
| `MovingService` | `HandOver`, `TakeIn`, `KeptSizes`, `PackKeys` | One computer's side of a move, asked by the computer where the person said yes. |
| `OperatorInputsService` | `ListOperatorInputs`, `ResolveOperatorInputs` | Read pending questions and submit typed answers. |
| `ReadinessService` | `GetReadiness` | Everything that the chosen apps need, and what is missing or not known. |
| `ApplyService` | `GetApplyPlan`, `ReviewApply`, `StartApply`, `GetApplyRun`, `CancelApply` | A yes to a selection that is already in the settings. Web Console uses it. Same engine as the library. |
| `SelectionService` | `CreateHandoff`, `GetHandoff` | The choices for another computer: scenario-to-cloud leaves them, Bridge reads them. |
| `CredentialsService` | `ProvisionCredential`, `DiagnoseCredentials`, `RevealCredential` | Relay a write-only value, diagnose the authority, and reveal exactly one value to a verified human with the onboarding write capability after explicit confirmation. `RevealCredential` is the single value-returning procedure; it is audited without the value. |
| `HostService` | `ListHostRequirements`, `PatchHostSafeguardConfig`, `SetNotificationRecipient` | Read host requirements and delegate changes to safeguards and the notification recipient. |
| `OperatorStateService` | `GetOperatorState`, `PatchOperatorState` | Read or field-mask patch the single operator-state document. |
| `GlossaryService` | `SearchGlossary`, `SearchConfiguration` | What a word means, and on which screen something is changed. Search Hub asks. |

## Error and security contract

Connect errors preserve `invalid_argument`, `unauthenticated`,
`permission_denied`, `unavailable`, `deadline_exceeded`, `aborted`, and
`internal` distinctions. Mutation authorization consumes the verified principal
installed by `api-core/authn` and the shared onboarding capability.
Provisioning, key checks and diagnostics never return a credential value.
`RevealCredential` requires separate confirmation from an authorized human.
Recovery sheets and key transfers return encrypted files.
The browser-only AuthService returns identity metadata. Its session cookie is
HttpOnly. Scenario Authenticator owns local accounts and token signing. See [`ERROR-HANDLING.md`](../internal/ERROR-HANDLING.md)
and [`SECURITY.md`](../internal/SECURITY.md).

## Auxiliary browser authentication

The UI-only `AuthService/Login` procedure is mounted at
`/vrooli.vrooli_onboarding.v1.auth.AuthService/Login`. It forwards sign-in to
Scenario Authenticator and establishes the HttpOnly onboarding session cookie.
This procedure is outside the onboarding operator/CLI endpoint catalog.
The [sign-in adapter](../../api/internal/signin/connect.go) handles browser
login. The [account module](../../api/handlers/account/module.go) serves the
separate `support.AccountService` for website benefits.
