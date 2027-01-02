# Secrets Manager

Keep logins and keys, decide which agents may use them, and review what happened. The [product name](name.txt) can change without changing the scenario ID, API, or browser extension ID.

**Use invented credentials while testing.** The ordinary scenario runs as its launcher. A program under that account may have access to the same host credential store. For a separate account and private storage, read [Vault account setup](docs/operations/VAULT-ACCOUNT.md).

## Getting started

From this scenario directory, use the [quickstart](docs/QUICKSTART.md) to configure the vault key and owner proof. Start through the lifecycle.

```sh
make start
vrooli scenario wait secrets-manager
make open
```

On your first visit, choose a vault password or **Skip for now**. Both start the walkthrough. You can add a password later in Settings. A trusted browser opens an unlocked personal vault automatically. Protected actions and explicit unlocks can ask for your password. Skipping leaves the vault accessible to anyone with access to your trusted personal installation. Start with a login at a test address. New logins are agent-permissive by default; choose Only you on a specific login to protect it from agents.

On the first quiet Home visit after unlock, **Getting started** walks you through a practice decision. Echo is fictional. Approving or declining the practice request leaves the vault unchanged. Finish or skip to return to live data. The private service then offers vault setup, where changes are real. Each browser remembers completion. Use **Settings → Replay walkthrough** to practice again. Pending requests take priority.

Drag the sky to turn the solar system, or tap a world to inspect it. Choose **All planets** to return. The system shows at least seven worlds. Bare planets have no agent or access. Agent planets gain landmarks as jobs finish. The orange star opens Passwords. The walkthrough lets you explore without leaving the exercise. Reduced motion pauses automatic movement while keeping drag controls available.

## Approve a job

1. Choose Some agents on each login that the job needs. Give the worker the item IDs. Keep the password out of its prompt.
2. The worker submits the reason, requested places and deadline. It can wait for the answer with the returned request ID.
3. Check the worker, addresses, actions and duration before approving. An edited job needs a fresh decision. Approval issues grants for the agreed scope.
4. Use the Timeline to inspect what happened. Everyone out revokes access and ends live sessions even while locked. Revocation cannot recall a value already delivered.

See [the job walkthrough](docs/operations/JOBS.md) for CLI examples, notification delivery and retries. See [the extension guide](extension/README.md) for browser setup.

## Authorization settings

**Strict** is the default. The API verifies the caller, evaluates workspace roles and checks fresh proof for protected owner actions. The [dedicated service](docs/operations/VAULT-ACCOUNT.md#unlock-with-a-passkey) also accepts a registered platform passkey for unlocking and approving an exact job. Enrollment, removal and recovery retain separate checks.

**Open** is a service-wide testing switch. In Settings choose Open to let any reachable caller, including an agent without identity proof, act as an owner. Use an isolated instance with invented data. An agent can change settings, reveal values and modify records in this mode. Keep the service off shared networks. A locked vault can be unlocked without a passphrase. Address checks, encryption keys and input validation still apply.

For automation, inspect the current mode and counts with the CLI.

```sh
secrets-manager authorization show
secrets-manager access summary
```

The CLI also accepts `secrets-manager authorization set open` or `secrets-manager authorization set strict`. Restore Strict when testing ends. End test grants, lock the vault and discard disposable data through its owner. Switching modes does not undo earlier actions. The [configuration guide](docs/reference/configuration.md) explains persistence and fallbacks.

## Where credentials live

| Need | Owner |
|---|---|
| Personal items, encrypted history, grants and audit | This vault |
| Host and project keys | Vrooli credential authority, addressed by logical ID and field |
| Code scanning and findings | [Security Health](../security-health/README.md) |
| Deployment strategies and tier manifests | [Deployment Manager](../deployment-manager/README.md) |

Check project credentials on demand from the app. The world (the star) and the lists show the **full credential set**: your personal logins and the project credentials declared under this host account, kept as separate groups so the two are never confused. A project credential that has a value comes first; "not set" means the host store answered and has no configured value. If the check fails, investigate that account’s store before provisioning anything. The API reads project declarations from the project, scenario and resource manifests and returns identity, field, label, requirement, configured state and the informational `attention` flag (a declared status shown to the operator — nothing in the app rotates, purges or deletes a credential because of it). In Open testing mode it also returns each configured credential's value. The normal vault key resolves through the scenario's own declaration. The private account has separate custody.

## Validation

```sh
make endpoints
test-genie execute secrets-manager --wait
```

Test Genie owns the run. If observation stops, use the wait command printed with its run ID. [Testing](docs/internal/TESTING.md) covers focused checks. [Product requirements](PRD.md) and the [registry](requirements/README.md) track expected behavior. Check [outstanding validation](docs/internal/PROBLEMS.md) before using real accounts.

## Maintainer references

- [Architecture](docs/concepts/ARCHITECTURE.md) and [data ownership](docs/concepts/DATA.md)
- [HTTP API](docs/reference/api-endpoints.md), [typed runtime](docs/reference/agent-runtime-contract.md) and [CLI](docs/reference/cli-commands.md)
- [Operations](docs/operations/RUNBOOK.md) and [troubleshooting](docs/guides/troubleshooting.md)
