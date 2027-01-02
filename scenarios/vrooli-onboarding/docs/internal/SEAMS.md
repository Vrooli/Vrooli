# Seams

Where this app meets something else, and what a test puts there. Who owns what is
in [Domains](../concepts/DOMAINS.md).

## Every call

Calls pass these in order. They are put together in `api/internal/server/server.go` and in the
`module.go` of each handler.

| Seam | Does | A test uses |
|---|---|---|
| `api-core/authn` | finds out who is calling | a session that the test server knows |
| `internal/authz` | a call that changes something, or shows a key, takes a person who may. Every call is listed by name; one that is not listed is refused | callers of each kind |
| `internal/targetproxy` | an empty target or `local` stays here. Another name goes to that computer through Bridge, with the same procedure and who asks | a stand-in that posts to a second server |
| `handlers/<domain>` | turns a request into a call of the domain, and a failure into a [code](ERROR-HANDLING.md) | the domain, or a fake of it |

Another computer that is not there answers `unavailable`, a missing right
`permission_denied`, and one that is slow `deadline_exceeded`. Only signing in to
the account happens at the computer itself.

## The control plane

| Seam | Production | A test uses |
|---|---|---|
| `doors.OpenControlPlane` | `internal/controlplane`: modes, engines, records, jobs, moves | `fakecomputer.Door`, which keeps modes in memory |
| `doors.Command` | the installed `vrooli`, for tools and protections | a small command |
| `engine.ExecutorHere` | the table of actions of the engine | one that writes down what it was asked |
| `engine.Spawn` | a process of its own for each change | the same runner in this process |

This app never changes the computer itself. It asks the control plane.

## State and time

| Seam | Production | A test uses |
|---|---|---|
| `installation.SettingsPath`, `StateRoots` | the storage folder of this app | a temporary folder |
| `installation.Environment` | the environment, through `internal/envx.Reader` | a map |
| `installation.Now` | the clock | a fixed time |
| `checkup.Afterwards` | work that nobody waits for | nothing, or the same work at once |

## Keys

`keystore.Authority` opens the key store. A test gives it a store in memory, and
its commands for status, diagnosis and giving a key are variables too. No test
opens a real store: [Testing](TESTING.md).

## The desktop app

The shell under `platforms/electron` shows this app and starts its server. It
decides nothing about apps. Its code names these places:

### main-process

Puts the shell together, and starts and stops it.

### splash-window-module

The window that is shown until the server answers.

### window-state-module

Where the window was, and how large.

### telemetry-module

Tells how the shell runs, when it can. Never a key.

### runtime-module

Talks to the server of this app, on this computer only.

### runtime-control-client

The part of that which knows nothing about windows.

### storage-module

Small facts about the shell. Keys go to the key store of the computer.

### ipc-module

The calls between the page and the shell, with their types.

### auth-module

Gives the page the session that proves that it runs on this computer.

### bundle-module

Finds and checks what was delivered with the shell.
