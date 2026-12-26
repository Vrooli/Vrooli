# Try a disposable vault

## Prerequisites

Use a Vrooli checkout with the lifecycle CLI, Go, Node and PostgreSQL. Keep test keys and logins separate from existing data. The ordinary service uses the project credential authority under its launcher account. For a dedicated service follow [the private account guide](operations/VAULT-ACCOUNT.md) instead.

## Prepare the installation

From the scenario directory run `make setup`. The service can create an encryption key when the vault has never held sealed data. If the key is unavailable for an existing vault, restore the original credential store from your recovery backup. Never replace that key during setup.

## Start and open

```sh
make start
vrooli scenario wait secrets-manager
make open
```

## Open your personal vault

1. Open Pherkad on your phone or computer. Choose a password or **Skip for now**. Both lead straight to the walkthrough.
2. Try the practice request. You can finish or skip the walkthrough at any point.
3. If you skipped the password, add one in Settings before storing real credentials. The app can also ask when you first need it. Trusted local browsers and verified tunnel owners return automatically unless you explicitly locked the vault.

Skipping leaves access dependent on the trusted device or the managed access gateway. It does not change the agent approval policy. A browser session ends when you lock the vault. Keep your password safe. It cannot be displayed again. An organization-managed workspace can have its own sign-in method.

## Check your vault

Save an invented login, search for it and lock the vault. Its name should disappear. Unlock and confirm that the item is still present.

## Try a job

Follow [Approving an agent job](operations/JOBS.md). Confirm that the waiting job gets its answer and that Everyone out stops further use. Open mode is available for isolated testing through Settings. [Read the consequences first](../README.md#authorization-settings).

## Troubleshooting

Check [Troubleshooting](guides/troubleshooting.md) and [the runbook](operations/RUNBOOK.md). Run `make test` for Test Genie validation.
