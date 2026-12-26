# `@vrooli/compute-ui`

Shareable machine, trust-link and compute purchase/management surface. Vega
renders it in its Machines drawer; Web Console and other consumers can mount
the same views with their own `ComputeClient` and `MachineConnectClient`
adapters. The package owns presentation, local view state, confirmation and
receipt recovery; it never owns provider credentials, ports, owners or
authorization.

## Adopt

Install through the governed dependency gateway:

```sh
scenario-dependency-analyzer deps install npm/@vrooli/compute-ui \
  --scenario <consumer> --surface ui \
  --version 'file:../../../packages/compute-ui' --apply --json
```

Mount the drawer once in the consumer shell:

```tsx
import { MachinesDrawer } from '@vrooli/compute-ui';
import '@vrooli/compute-ui/styles.css';

<MachinesDrawer
  open={open}
  onClose={close}
  initialView="list"
  machines={machineEntries}
  selectedMachineId={selectedId}
  onSelectMachine={selectMachine}
  connect={machineConnectClient}
  compute={computeClient}
  pendingConnectRequests={waiting}
  pendingOrderStorageKey="vega.compute.pending-order"
  externalLinks={[
    { label: 'Open in Web Console', url: resolvedWebConsoleUrl },
    { label: 'Open Compute Manager', url: resolvedComputeManagerUrl },
  ]}
  bridgeLink={{ label: 'Open in Bridge', url: resolvedBridgeUrl }}
/>;
```

Resolve external scenario URLs on the server (for Vega, `/api/v1/scenario-links`)
and pass them in. The component never builds a host, port or `/apps/<scenario>/proxy`
path.

## Adapter contract

- `ComputeClient` exposes providers/readiness, quote preview, explicit order,
  instance list/detail, release, receipts and optional renewal. The Vega adapter
  is `scenarios/system-monitor/ui/src/features/machines/compute.ts`.
- `MachineConnectClient` exposes Bridge state, pairing code issue, approval or
  rejection, read-scope repair, rename, preset application and forget. The Vega
  adapter wraps the existing Vega machine routes in
  `scenarios/system-monitor/ui/src/features/machines/connectClient.ts`.
- `MachineEntry` carries display-only machine rows (local, linked, rental) plus
  the fields the link-management view needs for linked entries. Consumers derive
  it from their own inventory.

## Behavior and boundaries

- **List**: local, linked and rental rows, the rent call to action, link an
  existing machine, compare start times and consumer-supplied scenario links.
- **Link**: one-time pairing code with expiry, waiting join requests requiring
  the matching three words and server presets, this-computer monitor-access
  repair, and linked-machine rename/permission/forget controls. Elevated presets
  require an explicit confirmation; the server re-checks it.
- **Rent**: provider-account quote and order flow with live quote expiry, cap
  checks, undersized-job blocking, idempotency key persistence and receipt
  recovery after a lost reply or reload. The API owner remains authoritative for
  pricing, admission, provider eligibility and spend.
- **Rental**: live state and monthly reference, monitoring link, confirmed
  destructive action with typed name and same-key receipt reconciliation, and
  unresolved-billing warnings until deletion is verified.
- **No managed checkout fiction**: this package currently renders the provider
  account route. Managed Vrooli.com acquisition is omitted until the owning
  commercial API is approved and exposed; consumers should not label a direct
  provider purchase as managed capacity. Extension appears only when the adapter
  advertises `renewalAvailable`.
- **No direct authority**: the package never receives provider keys, never
  derives owners from browser input, and treats every browser value as
  untrusted. The consumer API exchanges the verified caller proof with Compute
  Manager and Bridge.

## Styling and accessibility

`styles.css` ships with the package and uses scoped `cu-*` classes with
consumer theme tokens (`--color-primary`, `--color-surface`, ...) and dark
fallbacks so Vega and Web Console can both theme it. The drawer is a labelled
modal dialog, restores focus on close, closes on Escape/backdrop, traps Tab,
locks background scroll and adapts to a full-height sheet below 40 rem with a
320 px layout.

## Tests

```sh
pnpm test
pnpm typecheck
pnpm build
```

The suite covers list/rent/detail navigation, quote and order recovery,
destructive confirmation, unsettled deletion receipts, pairing-word approval,
linked-machine lifecycle and job-size blocking.
