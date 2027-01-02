# Device capability packs

A device capability pack is local, reviewed data that teaches Device Control
what a device type can do and how to do it. Packs exist so the long tail of
devices — a pixel speaker, a photo frame, an ESP32 board, a drone — does not
need a bespoke Go adapter for every model. One generic `pack` strategy projects
an activated pack onto Device Control's ordinary capability and route contract.

## Where a pack lives

```
<data-dir>/packs/<id>/pack.json
<data-dir>/packs/<id>/tools/…
<data-dir>/packs/<id>/fixtures/…
<data-dir>/packs/<id>/EVIDENCE.md     # written by a recorded verification
<data-dir>/packs/state.json           # operator activation state
```

`DEVICE_CONTROL_PACKS_DIR` overrides the directory. The default is
`<scenario data directory>/packs`. A pack folder is named with its id
(`^[a-z][a-z0-9-]{1,63}$`). It is never activated automatically.

## Pack document

```jsonc
{
  "schema": "device-control.pack/v1",
  "id": "example-light",
  "title": "Example light",
  "description": "A small fixture pack showing every supported modality.",
  "device_class": "appliance",       // strategy device class; default "custom"
  "transports": ["network"],
  "version": "1.0.0",
  "physical_policy": "ask",          // default safety for physical capabilities
  "capabilities": [
    {
      "id": "light.power",
      "name": "Power",
      "kind": "property",
      "modality": "property",
      "safety": "free",
      "actions": [
        { "name": "get", "tool": "read-state", "args": { "property": "${name}" } },
        { "name": "set", "tool": "write-state", "args": { "property": "${name}", "value": "${value}" } }
      ],
      "properties": [
        { "name": "power", "value_type": "boolean", "writable": true, "state_class": "state-bearing" }
      ]
    }
  ],
  "tools": [
    {
      "id": "read-state",
      "command": ["python3", "tools/read_state.py"],
      "args_schema": {
        "type": "object",
        "properties": { "property": { "type": "string" } },
        "required": ["property"]
      },
      "output": "json",
      "timeout_ms": 5000
    },
    {
      "id": "write-state",
      "command": ["python3", "tools/write_state.py"],
      "args_schema": { "type": "object" },
      "output": "json"
    }
  ],
  "fixtures": [
    { "id": "power-on", "tool": "read-state", "args": { "property": "power" },
      "expect_stdout_contains": "\"value\": true" }
  ],
  "provenance": { "sources": ["local fixture"], "notes": "hand-built" }
}
```

### Tool execution contract

- `command` is an argv array, never a shell string. It must stay inside the
  pack folder: no absolute paths and no `..`.
- Arguments are rendered from the action's `args` template. `${name}` is
  replaced by the invocation variable; a whole-string placeholder preserves
  type (`"${value}"` can be a number or object). Values are passed to the tool
  as one JSON object on **stdin**.
- The working directory is the pack folder. `DEVICE_CONTROL_PACK_ID` is set.
- Output is captured up to 1 MiB. `output: "json"` parses stdout as JSON into
  `result.output`; a malformed document fails the invocation.
- `timeout_ms` defaults to 5000 and is capped at 30000. Non-zero exit is a
  failed invocation that reports bounded stderr.
- A tool used by no capability cannot be invoked through an action.

### Modalities and action names

| `modality` | Strategy capability | Required actions | Output / invocation contract |
| --- | --- | --- | --- |
| `property` | `property` (+ `StateReader`) | `get`; `set` when any descriptor is writable | `get` receives `{"name": …}` and returns `{"value": …}` (or the value itself). `set` receives `{"name": …, "value": …}`. |
| `sensor` | `sensor` | exactly one `read` | Returns `{"readings":[{name, value, unit?, state_class?}]}` or one reading object. |
| `media` | `media` | any of `play`, `pause`, `stop`, `next`, `previous`, `volume-up`, `volume-down`, `volume` | `volume` receives `{"value": …}`. |
| `screenshot` | `screenshot` | exactly one `observe` | Returns `{"media_type": "image/png", "data": "<base64>"}`. |

### Safety and activation

- `safety` is `free`, `ask` or `never`. A missing capability safety defaults to
  the pack's `physical_policy` when `physical` is true and to `free` otherwise.
  The most restrictive of capability, action and tool safety wins. A `never`
  physical policy always refuses a physical capability that tries to be `free`.
- `free` actions run; `ask` actions require an explicit `allow_physical: true`
  grant (the API body field; the CLI `--allow-physical` flag); `never` actions
  refuse.
- Activating a pack validates its declaration first and records the exact
  capability ids the operator enabled. Deactivation never touches hardware.
- The generic strategy advertises only enabled capabilities. Disabled
  capabilities appear in the device declaration as unavailable with the reason.

## Query, verify, activate, invoke

```bash
device-control pack list --json
device-control pack show example-light --json
device-control pack verify example-light --json
device-control pack verify example-light --replay-fixtures --record --json
device-control pack activate example-light --capability light.power --json
device-control pack invoke example-light light.power get --argument name=power --json
device-control pack deactivate example-light --json
```

The matching API is `/api/v1/packs`:

| Method | Path | Effect |
| --- | --- | --- |
| GET | `/api/v1/packs` | List packs with valid/active/enabled state |
| GET | `/api/v1/packs/{id}` | Read the pack and activation |
| POST | `/api/v1/packs/{id}/verify` | Verify declaration; `replay_fixtures` and `record` are opt-in |
| POST | `/api/v1/packs/{id}/activate` | Activate and select capabilities (empty = all declared) |
| POST | `/api/v1/packs/{id}/deactivate` | Remove from the active set |
| POST | `/api/v1/packs/{id}/capabilities/{capability}/actions/{action}` | Invoke one bounded action |

Verification is declarative by default. `replay_fixtures` executes only the
declared fixture calls; `record` writes `EVIDENCE.md` in the pack folder. Static
verification never executes a tool.

Once activated, a pack appears in device discovery as a `pack:<id>` device over
the `pack` transport. Its capabilities follow the ordinary route, lease and
flow rules — nothing in the generic strategy bypasses them.

## Design rules

- Declare capabilities, not device classes. A "speaker" pack may expose pixel
  art, animations and an equalizer; the generic strategy reads declarations.
- Search for an existing integration before reverse engineering. Build tools
  behind saved fixtures so verification can run without hardware.
- Packs stay local. Do not redistribute vendor firmware or assets, and do not
  store credentials in a pack, a fixture or `EVIDENCE.md`.
- Device-provided content is untrusted data. It can never change the pack
  grant, the safety policy or the active capability set.
- Physical actions default to `ask`. A drone or other high-risk device must
  never be exercised without an explicit per-test permission.
