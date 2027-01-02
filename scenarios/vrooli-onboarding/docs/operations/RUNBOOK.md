# Runbook

Commands are in [CLI commands](../reference/cli-commands.md).

## Something needs you

`vrooli-onboarding library overview` names each cause once. `readiness` gives
every check behind it, with what to do.

| You see | Do |
|---|---|
| a key is missing | `keys list` says for what. Give it: `printf '%s' "$KEY" \| vrooli-onboarding credentials provision --logical-id <id> --field <field>` |
| the key store cannot be used | `vrooli credentials doctor` says why, and what mends it |
| a tool or protection is missing | `vrooli setup --sudo-mode=ask` on that computer |
| `not known` | the check could not run. The reason is in the row |
| `unsupported` | this computer cannot have it. Put away what needs it |

## A change did not work

`library change <id>` names the step that failed and what waits for it. Clear the
cause and make the same change again: what is done already is not done twice.
`library changes` lists earlier ones. The answer of `library change <id> --json` holds the wishes that take it back.

A change runs in a process of its own. If that process ended, the change says so
after a while, and the next one can begin.

## Setup is not finished

Vrooli counts this computer as set up when somebody chose something and nothing
that is needed is missing. It looks after every change and after every key that is
given. Something optional that is missing is told, and stops nothing.

## Settings

- A change that was refused changed nothing. The answer names the field.
- Never edit `operator-state.json` by hand. `operator show` reads it, `operator
  patch` changes fields of it.
- Is something gone from it that nobody took out? That is a fault of a program that
  writes it: report it.
- "Vrooli was updated and needs one step first": finish the update. Until then the
  settings can be read, not changed.

## An empty list, or a list that cannot be found

The app cannot see the files of the apps. In a repository, `VROOLI_ROOT` points
somewhere else. In the desktop app, the files were not delivered: a fault of the
package.

## Another computer

Bridge brings the choices there and runs, on that computer:

```bash
vrooli-onboarding handoff apply --selection selection.json --json
vrooli-onboarding readiness --json
```

A readiness check exits with code 2 when a requirement is missing.

Giving a key fails there most often because nobody is signed in on a screen. Set up
its key store first: `vrooli credentials store init`.

## Who else

| About | Ask |
|---|---|
| the life of a key, copies for recovery | Secrets Manager |
| how a tool or protection is installed | the control plane |
| connections to services | Integration Hub |
