# Architecture

## Trust topology

A request crosses the HTTP or Connect boundary before reaching the vault. Strict mode verifies the owner, machine or agent. A signed tool and project identify a returning worker. A run still has its own lifetime. Open mode deliberately treats every reachable caller as an owner and supplies no proof of identity. An audit label in this mode is a claim from the caller.

| Decision | Owner |
|---|---|
| May this principal enter this route? | `api/main.go` and the authorization policy |
| Is the requested action within the current item and grant scope? | The vault, job decision and grant checks |
| May this browser document receive a field? | Native host and protected browser adapters |
| Which authority owns a project field? | The declaring manifest and Vrooli credential client |
| Can a restored grant still be used? | Recovery activation and the current recovery epoch |

A browser fill delivers a field to a document. A broker forwards a credential to the intended service. A raw environment injection exposes its value to the receiving process. Each has different consequences. A self-hosted administrator may observe memory. The normal launcher account also owns the host store. Read [the account guide](../operations/VAULT-ACCOUNT.md) before assessing isolation.

## Storage ownership

The normal service uses PostgreSQL. The desktop and dedicated service paths use private SQLite. Encrypted item fields, revisions and access history belong to the vault. Vrooli's credential authority owns project keys. The ordinary service resolves the vault encryption key from the declared binding. The dedicated account owns its separate custody file. See [Data](DATA.md) for recovery implications.

## Authorization model

A job contains a reason, an ordered set of places and a deadline. The API binds a decision to its digest. In Strict, fresh passphrase proof is scoped to the requested action. Permission to use a credential does not confer permission to read it. Changing an item or revoking access can invalidate a use even after a successful decision. Every adapter must check its target again.

The browser, CLI and Connect clients share the same request and decision records. An interrupted waiter resumes by request ID. [Flows](FLOWS.md) describes the terminal states.

## UI and lifecycle

The normal scenario serves the web client and API through Vrooli's lifecycle. The browser extension uses a native host. The web client can open before owner sign-in. While locked it displays counts and an emergency stop. [Integrations](INTEGRATIONS.md) lists the services needed for protected actions.
