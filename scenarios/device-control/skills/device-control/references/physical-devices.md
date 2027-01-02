# Physical devices, TVs and fleet

Read this after choosing a physical device, TV, Cast receiver or another host's
device. Discovery never grants control.

## Start from inventory, not guesses

```bash
device-control device list --all --json
```

`--all` reads inventory without scanning. Inventory order, a remembered IP or a
matching model alone cannot identify a target; resolve the durable ID before
acting.

| Owner intent | Next step |
|---|---|
| Browse nearby TVs and Cast receivers without enrollment | `device-control device discover --scope nearby --json` |
| Save the chosen receiver | `device-control device discover --scope google-tv --device-id <exact-service-id> --json` |
| Refresh Android and retry enrolled wireless routes | `device-control device discover --scope android --json` |
| Connect another supported device | Read `docs/guides/connecting-a-device.md` for platform, prerequisites and consent |

## Choose the transport, then follow its guidance

Device Control separates device identity from transport: the same TV can be
reachable through ADB (screen + semantic input) and Android TV Remote
(directional/media input, no frame), or Google Cast (state/volume/launch). A
device may declare several transports with different capabilities.

Always run the surface read first:

```bash
device-control device surface "<exact-id-or-unique-name>" --json
```

It returns executable flow steps, observation modalities, live follow commands,
gaps with fixes, measured capture profiles, and transport `guidance`/`references`.
Read only the guide for the transport you choose.

If a call ends in `capability_gap`, run the command in its `next_actions`. A TV
known only over Cast has no frame; the usual step is `device relations`, then
`device relation-confirm <candidate>` to fold its ADB endpoint in as another
transport of the same TV, or `device onboard-network --endpoint <tv-ip>:5555
--attach-to <tv-id>` when no ADB identity exists yet (the TV needs Developer
options, Network debugging, and the first connection needs an "Allow USB
debugging" tap on the TV).

## Selection and safety

| Situation | Step |
|---|---|
| Multiple devices match | Ask the operator to identify the target; never select the first row |
| Saved wireless endpoint is stale | `device-control device reconnect <id>` verifies hardware identity |
| Need to stop a leased operation | `device-control session kill <id>` |
| Device is locked | Use declared authentication profiles and the auth unlock operation; record a verified unlock outcome |
| Transport cannot observe frames | Use its typed state capabilities or select an authorized frame-bearing transport |
| AI loop reaches a bound | Retain its run and choose a narrower next attempt; no silent budget increase |
| Need one live state snapshot | `device-control device state <id>` |
| Need to wait for live state changes | `device-control device watch <id>`; do not poll `device list` or `device state` in a loop |

For volume: `by 50 percent` means a relative reduction
(`fraction_of_current=-0.5`), while `set to 50%` means an absolute normalized
setpoint (`0.5`). Android TV Remote accepts relative volume keys, not numeric
absolute values. When live state identifies an ARC/eARC amplifier route, the
planner uses a writable Cast `MASTER` setter and verifies the resulting Remote
readback; directional Remote keys remain the plain-speaker fallback.

Same-host transport candidates are diagnostic evidence until confirmed with
`device relation-confirm`; a confirmed merge retains both transport profiles
across restart and makes the ADB route reusable by screenshot, record and open.

For property-capable adapters, use a terminal `property-assert` step with
`arguments: {"name":"volume","equals":20}` for an exact observed state check. It
reads through the device adapter and needs no screenshot; an unsupported
property remains a capability gap.

## Fleet and placement

Device Control resolves execution substrates so an adapter can run locally, on
a trusted node or on rented compute. Read `docs/concepts/PLACEMENT.md` for the
model. `device-control fleet nodes` / `fleet devices` / `fleet dispatch` and the
substrate endpoints answer where an operation can run; never select a
different account, node or provider implicitly when the intended target is
unreachable. Remote actuation still requires the device lease contract owned by
Device Control and Bridge.
