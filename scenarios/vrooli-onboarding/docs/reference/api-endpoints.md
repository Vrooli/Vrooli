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
| `LibraryService` | `GetOverview`, `ListApps`, `GetApp`, `ListParts`, `AwaitChange`, `OpenApp`, `PlanChange`, `ApplyChange`, `GetChange`, `ListChanges`, `InspectPackageSource`, `GetPackageProvenance` | The one list of every app and engine, and the one way to change it. `GetOverview` also returns the resolved onboarding state root and the source used to select it. `InspectPackageSource` verifies a local package or HTTPS link without returning its private location; `GetPackageProvenance` reports the recorded origin of an installed release. |
| `GitSourceService` | `InspectGitSource`, `ExecuteGitSource`, `BindGitSource`, `PlanGitSource` | Pin and inspect a Git repository, execute only the reviewed pinned source on the deployment-manager source-build owner, optionally bind separately signed matching release content (including the matching desktop startup proof content for a desktop candidate), and hand a verified signed package to the existing shared planner by opaque handle. Repository locators and host paths are never returned. |
| `ManagedService` | `GetManagedRuntime`, `ReviewManagedRuntime`, `ConfirmManagedRuntime`, `ReviewManagedRollback`, `ConfirmManagedRollback`, `ReviewManagedRemoval`, `ConfirmManagedRemoval`, `GetCompanionChoice`, `ReviewCompanionChoice`, `ConfirmCompanionChoice` | The optional current-account Windows connection. Review returns one immutable fixed signed release, or the retained previous release, without changing installation state; source detail names the compiled release publisher fingerprint and the plan states the included Vrooli CLI, matching Bridge CLI and agent, version, identity and storage. The same API backs the guided Connect this computer choice on invitation join, where installation stays separate from enrollment and only rechecks the invitation. Confirmation requires the person at this computer, the exact review digest and a server-trusted release source, and installs, repairs or recovers through the releaseinstall owner. `ReviewManagedRemoval` verifies the managed runtime, retained predecessor and in-use guards, returning only exact removable generation directories and the receipt while stating retained app data. `ConfirmManagedRemoval` requires separate explicit irreversible approval, removes only those verified paths and the receipt through the releaseinstall owner, keeps app data, updates the ownership record, and independently observes the effect. `GetCompanionChoice` reports the separate, off-by-default per-account desktop availability choice; `ReviewCompanionChoice` returns its immutable review; `ConfirmCompanionChoice` requires a verified human with onboarding write capability and the exact digest, stores the per-account policy and reconciles only an existing user-scoped Bridge agent service when a matching verified companion and the existing permission model allow it (the minimal look-only managed connection is explicitly blocked). It never launches capture, opens a prompt, elevates or grants access. Other computers are refused. |
| `ReleaseService` | `CheckRelease` | The single explicit, human-initiated metadata check shared by the managed runtime and full setup flows. It accepts only a server-configured source id, the local target, the canonical setup profile (`minimal` for managed, `development` or `production` for full setup) and an optional exact stable tag pin; it never accepts a browser URL, path, key or argument. It resolves one signed exact stable release through the releaseinstall owner without installing, elevating, changing trust or granting permission. The answer is advice only: `found` returns only validated exact identity (with `advice_only=true`), while unknown, unsupported, no stable release, offline, stale and refused outcomes fail closed with a short UI-safe detail and no release. Ordinary status calls never fetch. Follow it with the existing exact `ReviewManagedRuntime` or `ReviewFullSetup` contract, which re-verifies and owns review, confirmation and rollback. Classified as an externally fetching metadata action, so it requires a verified human who may change this computer; remote targets and agents are refused. |
| `FullSetupService` | `GetFullSetup`, `ReviewFullSetup`, `ConfirmFullSetup`, `VerifyFullSetup`, `ReviewFullSetupUpgrade`, `ConfirmFullSetupUpgrade`, `ReviewFullSetupRollback`, `ConfirmFullSetupRollback` | The signed full/default/developer local installation for this account. `GetFullSetup` reports readiness, server-trusted source ids/profiles and a lightweight read-only `recovery` projection (pending transition operation and whether a readable retained owned generation exists for rollback review, with an explicit `problem` state/code for unreadable evidence and never implying availability without a retained predecessor); `ReviewFullSetup` returns one immutable plan for a server-configured source id and closed selection (never a browser path, URL, key or free-form flag) with acquisition, footprint, dependencies, approval boundaries and blockers, changing no account state. `ConfirmFullSetup` requires a verified human with onboarding write capability at this computer and the exact review digest, re-plans under the account lock, rejects stale approvals/blockers and installs through the releaseinstall owner with the compiled release anchor only (no fallback). `VerifyFullSetup` independently reports files, readiness, missing dependencies, removal compatibility and unapproved OS/service/elevation boundaries. `ReviewFullSetupUpgrade` and `ConfirmFullSetupUpgrade` review and confirm one explicit upgrade from a ready verified current-account full setup to a newer exact clean signed release, retaining the previous known-good generation; changed selection, stale digest, active services/pending work, unhealthy installs and scope changes are refused. `ReviewFullSetupRollback` and `ConfirmFullSetupRollback` review and restore only the retained owned signed generation from private evidence (including recovery after an interrupted upgrade) with exact fresh consent; no path or version is accepted from the client. Remote targets, other computers, CLI automation and agents are refused. UI-only; no CLI automation mapping. |
| `KeysService` | `ListKeys`, `CheckKey` | The keys a person brings, who wants them, and whether they are here. `CheckKey` uses a stored key once at its own provider, with a question that costs nothing. No message can carry a value. |
| `SupportService` | `GetSupport`, `RefreshSupport`, `SetInvitation` | Read supporter access, refresh it from the website, and manage the invitation. |
| `AccountService` | `GetAccount`, `StartSignIn`, `GetSignIn`, `SignOut` | Connect the website account used for supporter benefits. This grants no access to the computer. |
| `PermissionRegistryService` | `ListPermissions`, `ReadPermission`, `WritePermission` | List the available permissions, inspect a decision or update it. |
| `HouseService` | `GetHouse`, `SetWorld` | The rooms, the chosen world, and the product's name. |
| `SetupService` | `GetSetup`, `ListWants`, `PlanSetup`, `ExportSetup`, `GetRecovery`, `StartPracticeRestore`, `MakeRecoverySheet`, `GetLeaving`, `PlanLeaving`, `ConfirmLeaving`, `ExecuteLeaving`, `VerifyLeaving` | A plan for this computer. `LibraryService.ApplyChange` applies it. `PlanLeaving` freezes one removal plan from recorded ownership and `ConfirmLeaving` rechecks the reviewed version read-only. Neither removes anything or mints a credential. `ExecuteLeaving` is the separate, explicitly approved irreversible action: it requires a verified human with write capability, refuses remote targets and stale approval, removes only the frozen ownership entries through the cliinstall owner, and then independently observes what remains. `VerifyLeaving` is read-only effect observation for partial or interrupted plans. Retained work stays by default, and terminal lines are fallback only when an entry class cannot be managed or checked here. |
| `HeldCopyService` | `DescribeCopy`, `ListCopy`, `StartRecovery`, `GetRecovery` | Owner-only relay to Data Backup Manager. Inspect a mounted backup, select items, restore into new folders and check each result. Even preview and status require write authorization. |
| `WorkBackupService` | `GetWorkBackup`, `PlanWorkBackup`, `StartWorkBackup`, `GetWorkBackupRun`, `GetWorkBackupCheck`, `StartWorkBackupCheck` | Saves the app data in the repository contract's apps folder through Data Backup Manager's existing targets, plans and runs. Local only, no caller path or archive format. Preview returns one exact digest; the same idempotency key returns the same run, and partial results name each item. `GetWorkBackupRun` reads only runs this service started: foreign or unknown ids are refused as not found without asking Data Backup Manager, and a missing backup app is a typed unavailable answer with no raw upstream error. `GetWorkBackupCheck` reports freshness and successful verify restores; `StartWorkBackupCheck` asks Data Backup Manager's scratch-only practice restore to verify the newest saved copy after an exact reviewed digest without restoring over live data. |
| `FirstJobService` | `GetJobForm`, `StartJob`, `GetJobRun`, `DecideJob`, `StopJob`, `ListRepeats`, `SaveRepeat`, `RemoveRepeat` | A ready-made job on a copy of a project, and its repeats. |
| `ComputersService` | `ListComputers`, `CreateInvite`, `ListKnocks`, `AnswerKnock`, `ListWaiting`, `QueueChange`, `CancelWaiting`, `PlanMove`, `StartMove`, `GetMove`, `GiveBack`, `ListNearby`, `AskToJoin`, `GetAsk`, `ReviewJoin`, `StartJoin`, `GetJoin`, `CancelJoin`, `SetLevel`, `AskForMore`, `RestartComputer`, `ForgetComputer`, `PlanBring`, `StartBring`, `GetBring`, `StopBring`, `ContinueBring` | Manage trusted computers, permissions, pending changes and transfers. Check `can_discover` before asking for nearby computers. Invitations work without discovery. |
| `MovingService` | `HandOver`, `TakeIn`, `KeptSizes`, `PackKeys` | One computer's side of a move, asked by the computer where the person said yes. |
| `ChangeFeedService` | `WatchChanges` | Watch the computers roster for committed changes. The long-poll returns the next opaque cursor or the same cursor after the hold window, forwarding once through this computer's Bridge owner channel. It is the shared generated Connect procedure for the onboarding UI only; there is no REST alias, CLI mapping, target selection, or fallback for an unknown caller. |
| `OperatorInputsService` | `ListOperatorInputs`, `ResolveOperatorInputs` | Read pending questions and submit typed answers. |
| `ReadinessService` | `GetReadiness` | Everything that the chosen apps need, and what is missing or not known. |
| `ApplyService` | `GetApplyPlan`, `ReviewApply`, `StartApply`, `GetApplyRun`, `CancelApply` | A yes to a selection that is already in the settings. Web Console uses it. Same engine as the library. |
| `SelectionService` | `CreateHandoff`, `GetHandoff` | The choices for another computer: scenario-to-cloud leaves them, Bridge reads them. |
| `CredentialsService` | `ProvisionCredential`, `DiagnoseCredentials`, `RevealCredential` | Relay a write-only value, diagnose the authority, and reveal exactly one value to a verified human with the onboarding write capability after explicit confirmation. `RevealCredential` is the single value-returning procedure; it is audited without the value. |
| `HostService` | `ListHostRequirements`, `ListHostCatalog`, `PlanPortableMedia`, `ApplyPortableMedia`, `RecheckPortableMedia`, `PlanAccountTool`, `ApplyAccountTool`, `PatchHostSafeguardConfig`, `SetNotificationRecipient` | Read host requirements, the searchable optional Advanced setup catalog, and the typed reviewed portable FFmpeg + FFprobe plan/apply/recheck flow; delegate safeguard settings and the notification recipient to their existing owners. `ListHostCatalog` reads embedded tool and safeguard owners plus catalog shared parts and lists only supported operations per row. Portable plans bind the exact source or local archive path and digest; apply requires explicit approval and a fresh matching digest, never changes PATH/registry/system installs, and never returns the private archive path. The same two RPCs accept explicit `operation=REMOVE` (default install): removal has its own removal-only digest, requires a fresh recheck plus local verified-human approval, returns `action=remove` and `status=removed`, preserves extra/unrelated/system files, and reports the honest post-removal state and zero cost bytes. `PlanAccountTool` and `ApplyAccountTool` are the separate local-only optional account-tool flow: the catalog advertises `ACCOUNT_TOOL` only for exact embedded names supported by the shared account-tool owner, a path-free plan reports version, action, digest, reason and byte costs, and apply requires explicit approval, a fresh matching review digest, a verified local human and returns the verified `keep` readback without changing PATH, registry or system software. The Advanced setup catalog (`ListHostCatalog`) and portable-media plan/apply/recheck are UI surfaces; the CLI host surface remains `host list` (`ListHostRequirements`) and `host set-recipient` (`SetNotificationRecipient`). |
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
