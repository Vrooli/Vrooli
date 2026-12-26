# Seams: Compute Manager

A seam is an interface where a test puts something else in place of the real thing. The app
wires the real ones once, in `api/internal/app`. This lists the ones worth knowing. The
interface in the code says exactly what it promises.

## Current seams

| What is behind it | Interface | Real | In tests |
|---|---|---|---|
| A provider | `provider.Provider` in `api/internal/provider/provider.go`, and the optional parts in `capabilities.go` | One folder for each provider, listed in `api/internal/provider/rentable/rentable.go` | `provider.Fake`, or the real adapter against `api/internal/pretend` |
| Everything a rental needs from others | `Watch`, `Tasks`, `Copier`, `Accounts`, `Allowance`, `Bridge`, `Credits` and `Effects` in `api/internal/rental/ports.go` | `api/internal/integration`, `api/internal/watch`, `api/internal/accounts`, `api/internal/meter` | `world_test.go` in the engine, `rentaltest` for handlers |
| The watcher's computer | `Reach`, `Programs` and `Rentals` in `api/internal/watch/service.go` | Bridge, and the programs in `watchers/` | `service_test.go` there |
| Moving and keeping files | `Carrier` in `api/internal/integration/files.go` | Bridge's folders and Data Backup Manager | `files_test.go` there |
| Provider keys | `Keys` in `api/internal/accounts/service.go` | The credential authority, read at each use | `service_test.go` there |
| Setting a computer up | `Installer` in `api/internal/computers/setup.go` | Bridge | `setup_test.go` there |
| Exchange rates | `Rates` in `api/internal/limit/limit.go` and `api/internal/costs/service.go` | `api/internal/rates` | The tests beside them |
| Notices | `Sender` in `api/internal/activity/notices.go` | Notification Hub | `activity_test.go` there |
| Time | A `Now func() time.Time` on each service | The system's clock | A clock the test moves. No test sleeps |

Two rules hold these together:

- **A provider's name decides nothing outside its folder.** `api/internal/provider/rentable/names_test.go` checks it for every provider in the catalogue. An ability that only some have is an optional interface, and the engine asks whether a provider has it.
- **A key is read when it is used**, never kept in a database, a setting, an argument or a log. See [SECURITY.md](SECURITY.md#secrets).

## Adding a new seam

Add one when a test would otherwise reach the network, a provider, the clock or another app.

1. Put a small interface beside the code that uses it, with only what that code calls.
2. Wire the real one in `api/internal/app`.
3. Let its test double fail halfway, not only succeed.
4. Add a row above.

## UI-side seams

The pages take their clients, clock and time zone from one start object. `openApp` in
`ui/src/test-utils/openApp.tsx` gives them the invented world of
`@vrooli/compute-ui/fixtures` in place of `ui/src/api/client.ts`. Tests that don't open the
whole app see translation keys instead of words, set in `ui/src/test-setup.ts`.

## What is NOT a seam

- **Contracts.** They are in `packages/proto/schemas/compute-manager/v1`, and tests use the generated types.
- **The states of a rental.** Tests run the same engine as the app: [FLOWS.md](../concepts/FLOWS.md).
- **A provider's billing facts.** They are data in `api/internal/accounts/catalogue.go`.
- **The database.** Tests open a real one in a temporary folder.

## Cross-references

- [TESTING.md](TESTING.md): how to use these in a test
- [ERROR-HANDLING.md](ERROR-HANDLING.md): what each failure turns into
- [Shared seams of api-core](../../../../packages/api-core/docs/internal/SEAMS.md)
