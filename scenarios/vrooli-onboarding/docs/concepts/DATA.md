# Data

This page describes what Onboarding stores and which services own the
records it displays.

## Account boundaries on desktop

The desktop package store binds each app to the current account, release
authority and resolved storage locations. Review checks those locations
without creating them. After approval the store creates private folders,
records the publisher and keeps that record with retained data.

Windows can assign ownership of an account's profile to SYSTEM.
`config.OperatorHomePrincipal` verifies that directory against the
profile in the active Windows token, checks its identity and rejects
other ordinary accounts that can change it. A capability with only
traverse and synchronize rights can coexist with the profile. The
verified user owns the private operator state.

App installation, full platform updates and rollback all use
`config.VerifyAccountHome` at the profile boundary. Every directory
under that boundary that holds a managed installation must still
belong to the account. The apps directory, locks and app data must
also be private, including after an all-users desktop installation.
Review leaves existing permissions alone.

See [desktop storage checks](../../../../internal/appdata/desktop.go)
and the [Windows profile tests](../../../../internal/config/account_home_windows_test.go).

## Storage overview

The control plane owns `operator-state.json`. Onboarding patches named
fields through its operator-state service. The [installation](../../api/internal/installation/settings.go)
resolves the writable state directory for the current account. Check
`LibraryService.GetOverview` for the selected location and its source.

Onboarding also maintains local state for the following purposes.

- `house.json`: where each room stands, which world was chosen, and which new
  version of an app its owner said no to. Losing or damaging it costs the look
  and a question that is asked once more. The next answer starts a new one.
- `first-jobs/`: one file per first job, with its lines of work, the tests before and
  after, and the changed files. Only this user can read it. Losing it loses the
  history and the undo button, never the project.
- `apply-runs/` holds the journal, log and runner lock for each change.
  The journal supports progress updates, history and recovery after a restart.
- `apply-runner/` holds private, verified copies of the executable for
  [detached changes](ARCHITECTURE.md#one-engine-for-every-change).
- `keys-tried.json`: when a key was tried, what its provider said, and for which
  version of the key. Never a value. Losing it means that a key was not tried yet.
- `work-backup.json`: bounded retry receipts for app-data backups and checks (run
  or check id, destination id and an opaque digest). Never a path, key or file
  contents. Losing it only loses recognition of an earlier start; the backup run
  and check stay in Data Backup Manager.
- App data and its kept copies stay under the repository contract's apps folder
  and are owned by `internal/appdata`. A reset keeps a `WhyReset` copy by default;
  explicit deletion removes the app's stored places and copies through the same
  owner.
- `computers/`: the last answer of each other computer, so a silent one can still
  be shown; the changes that wait for one; every move, step by step; and rentals
  that are ending. Losing the pictures costs nothing. Losing the waiting changes
  means they are not made. While an app moves, its record says which copy runs, so
  do not delete it then.

```mermaid
flowchart LR
  subgraph OWNED["Owned elsewhere, read here"]
    M[("Manifests<br/>immutable, source-controlled")]
    C[("Credential authority<br/>native store or encrypted file")]
  end
  subgraph SHARED["Shared, patched here"]
    S[("operator-state.json")]
  end
  subgraph NONE["Held here"]
    X["house.json, first jobs, tried keys, last answers<br/>of other computers, and a journal of changes.<br/>Everything else is worked out again."]
  end
  M --> X
  C -- "configured / unconfigured only" --> X
  X -- "field-scoped patch" --> S
  S --> X

  classDef store fill:none,stroke-dasharray:4 3
  class M,C,S store
```

## Data ownership

| Data | Owner | Onboarding |
|---|---|---|
| Scenario, resource, tool, safeguard declarations | Manifests | Reads |
| Credential descriptors | Manifests | Reads |
| Credential **values** | Credential authority | Passes a new one on. Reads one only to try it at its own provider, or to show it to the person who asks. Never stores one |
| How each app runs: `always_on`, `when_needed`, `put_away` | `operator-state.apps.<id>.mode` | Asks the control plane, which stores it and makes it so |
| What runs, and what was last seen of each engine | Control plane | Reads |
| Offers and versions from vrooli.com, and added packages | `internal/appinstall` | Reads; asks it to change them |
| Rooms and world | `house.json` | Owns |
| What a provider said about a key | `keys-tried.json` | Owns |
| How keys start, and how one is tried for free | `api/internal/keys/providers.json` | Owns |
| Last answer of another computer, waiting changes, moves | `computers/` | Owns |
| The copy of an app's data that travels | `internal/appdata`, in the apps folder | Asks the control plane |
| Which computers are joined, and what they allow | Vrooli Bridge | Reads; asks it to add or forget |
| Rentals and their bills | Compute Manager | Reads; asks it to end one |
| Runs of first jobs | `first-jobs/` | Owns |
| Times on the shared clock | `operator-state.jobs.*` | Asks the control plane |
| Who gets the alerts | `operator-state.notifications.recipient` | Patches, only for a person who is signed in |
| Resource enablement | `operator-state.resources.*` | Patches — and this is the only authority for it |
| Host tool and safeguard opt-in, safeguard config | `operator-state.host_tools.*`, `host_safeguards.*` | Patches |
| Whether this computer is set up | `operator-state.completion`, and the mark in `internal/projectstate` | Writes both when something was chosen and nothing needed is missing |
| Trust posture | `operator-state.trust_posture` | Carries through; excluded from onboarding writes |
| Integration declarations | `service.json#integrations[]` | Reads; reports deferred readiness only |
| Hub connection bindings | Integration Hub connection metadata | Not read or written by Onboarding |

These rows record independent invariants. Trust posture selects token,
break-glass, node-execution, and JWKS-cache defaults across the whole
install. It is not an onboarding decision, and it lives in a document onboarding
writes — so the write path must be incapable of touching it.

An app without a mode was never set up on this computer. That is different from
put away, which a person chose.

## Schema map

| File | Schema | Written by |
|---|---|---|
| `~/.vrooli/state/vrooli/vrooli-onboarding/operator-state.json` | [`operator-state.schema.json`](../../../../.vrooli/schemas/operator-state.schema.json) | `internal/operatorstate` only |
| `scenarios/*/.vrooli/service.json` | `service.schema.json` | Scenario authors |
| `resources/*/resource.json` | `resource.schema.json` | Resource authors |
| `internal/tools/*/tool.json` | `tool.schema.json` | Tool authors |
| `internal/safeguards/*/safeguard.json` | `safeguard.schema.json` | Safeguard authors |

Read models — the library, scenarios, host requirements, readiness — are
derived views with no independent schema and no storage. The library keeps its
last look in memory for one second and parses only files that changed. The others
are recomputed per request. A newly installed scenario appears by itself.

Memory figures are measured by the control plane, at most every 20 seconds and
only while somebody looks. A figure older than five minutes is not shown.

The state schema sets `additionalProperties: false`. That makes an invalid write
unrecoverable without hand repair, which is why validation happens **before** the
write rather than at read time.

## Migrations and compatibility

The document is versioned and additive. A field a binary does not model is
preserved on write, so an older binary cannot truncate a newer document. This is
the compatibility guarantee that lets the control plane, this app, and
a bundled desktop binary of a different vintage share one file.

The retired V1 progress database is not a fallback and is not read.

## Import, export, and retention

`setup export` writes the apps and rules of a computer, and `setup plan --file`
reads them on this or another one. It leaves out helpers, which come along by
themselves, and answers about a person. It never holds a key.

Operator state is inspectable configuration and is safe to read, diff, and copy
between hosts. Deleting it resets onboarding choices and nothing else.

Credential material is never part of that copy. Recovery is an explicit
credential-authority operation through the encrypted bundle export and restore
commands, and deleting operator state does not delete a credential.

Whether the key store works is asked of the store this computer really uses: that of
the desktop, or Vrooli's own locked file. A server without a desktop can therefore be
ready. The mark "this computer is set up" asks again and never uses an older answer.

## Privacy

No credential value, token, or recovery passphrase is written to this scenario's
files, logs, API responses, CLI output, browser storage, or URLs — at any point,
in any form, on any tier.

## Cross-References

- [Architecture](ARCHITECTURE.md) · [Flows](FLOWS.md) · [Domains](DOMAINS.md)
- [Configuration reference](../reference/configuration.md)
- [Security](../internal/SECURITY.md)
