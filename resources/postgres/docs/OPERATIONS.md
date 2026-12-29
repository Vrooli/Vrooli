# Operations

`postgres` is organized as a native `managed-service` resource. The Linux
server tree is acquired and tree-verified from a digest-pinned OCI source and
launched directly without Docker.

## Architecture Boundary

Keep responsibilities split cleanly:

- `resource.json` owns declarative runtime, lifecycle, port, export, and health metadata.
- `cli/` owns the binary entrypoint, wiring, and delegated command registration.
- `cli/internal/` owns PostgreSQL-specific Go logic that cannot be expressed through the manifest or shared control-plane packages.
- `lib/` contains retained shell behavior only until the resource is fully migrated.

Do not turn `cli/main.go` into the implementation surface. Add a focused
`cli/internal/...` package only when PostgreSQL behavior cannot be expressed
in the manifest or shared control plane. Do not pre-create empty packages.

## Operator Checklist

- Keep runtime image, ports, volumes, and health checks declared in `resource.json`.
- Keep mutable runtime state in canonical resource storage paths rather than repo-local ad hoc paths.
- Move shell workflows from `lib/` into `cli/internal/...` in focused slices instead of re-implementing them in CLI wiring.
- Prefer shared `vrooli resource ...` lifecycle behavior before adding resource-local commands.

## Saving and restoring one database

```bash
resource-postgres dump --database <name> --output <new file>
resource-postgres restore --database <name> --input <file>
```

Data Backup Manager calls both. The password comes from where the other commands
get it and never appears in the arguments.

- `dump` saves the database as it was at one moment, while its apps go on reading and
  writing. Changes to its tables' structure wait until it ends. The file is readable
  only by its owner, isn't compressed (the backup store does that), and appears under
  its name only when it is complete.
- `restore` fills a new database called `vrooli_restoring_...` and gives it the wanted
  name at the end, when it is complete. It refuses a name that is in use, even by an
  empty database, and `postgres`, `template0` and `template1`: restore under another
  name and look at it first. If something goes wrong, only the new one is removed. If
  somebody took the name meanwhile, both stay, and the message names the new one.
- After a crash of the computer, a `vrooli_restoring_...` can be left. No app uses it.
- If an owner is missing on this server, `restore` stops and names it. Bring the users
  back first (below), or give everything to the signed-in user with `--no-owner`.
- Not in the file: the database's own owner and who may connect to it, and settings
  made with `ALTER DATABASE`.
- Neither has a time limit. Ending the command ends its work.

## Saving and restoring the server's users

Users belong to the server, not to a database.

```bash
resource-postgres dump-users --output <new file> [--with-password-hashes]
resource-postgres restore-users --input <file>
```

- Without `--with-password-hashes`, the users come back without passwords, and each one
  needs a new one before its app can sign in: `ALTER ROLE <name> PASSWORD ...`.
- With it, keep the file like the passwords themselves.
- `restore-users` creates those that are missing, all or none. It changes nothing about
  users that exist, the password Vrooli signs in with included. A membership or a
  right to change server settings that one of them has lost since stays lost.

`cli/internal/content/backup_test.go` runs all of them against a server of its own.
