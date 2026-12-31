# Start Channel Manager locally

## Prerequisites

Use a configured Vrooli checkout with Go, Node and pnpm. Run the commands below from `scenarios/channel-manager`. Local planning uses embedded SQLite. Start without platform credentials.

## 1 — Setup

```sh
make setup
```

## 2 — Start

```sh
make start
vrooli scenario wait channel-manager
```

If the wait fails, inspect `make logs` and the [troubleshooting guide](guides/troubleshooting.md).

## 3 — Open

```sh
printf 'http://localhost:%s/\n' "$(vrooli scenario port channel-manager UI_PORT)"
```

Open the printed URL and [prepare a first campaign](START-HERE.md). Reload after saving to check persistence. If an existing workspace fails to load, recover the read before creating new work.

## 4 — Inspect account operations

```sh
channel-manager status
channel-manager channel overview
```

The CLI reports the identity and action service. Use the [workspace API](reference/api-endpoints.md) for the campaign document.

## 5 — Run the tests

```sh
test-genie execute channel-manager --preset comprehensive
```

Use the wait command returned by Test Genie and review phase results against the [verification matrix](internal/TESTING.md). Stop a local instance you started with `make stop`.
