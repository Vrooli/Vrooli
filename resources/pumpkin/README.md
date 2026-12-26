# Pumpkin

Pumpkin is a private Minecraft Java server written in Rust. This resource
pins its official Linux x86-64 binary and verifies the release SHA-256.
The client runs separately and must be compatible with Java Edition 26.3
(protocol 777 for the pinned release).

```sh
vrooli resource install pumpkin
vrooli resource start pumpkin
vrooli resource status pumpkin
vrooli resource logs pumpkin
vrooli resource stop pumpkin
```

The server listens on loopback port 25575 with Minecraft account authentication
enabled. Bedrock, telemetry, update checks, and remote management are disabled
by default. The generated config lives in the resource config directory.
The server's world lives under the resource data directory. Pumpkin resolves
plugins from its runtime working directory. The production experiment
tracks command automation and client capture separately.

## Direct the world

```sh
resource-pumpkin command 'list'
resource-pumpkin command 'summon minecraft:chicken 0.5 121 0.5 {Tags:["actor"]}'
resource-pumpkin command 'execute if entity @e[type=minecraft:chicken,tag=actor]'
vrooli resource logs pumpkin
```

Pass one native Minecraft command per invocation. The command is queued
through a private Linux FIFO attached to Pumpkin's console at startup.
Queue success confirms submission. Read the service log for the server's
result. Block edits require a loaded chunk. Keep a camera client nearby,
and let it settle after login before issuing its first scripted teleport.

## Extend the server

Use Minecraft datapacks for portable command functions and game content.
Copy a pack into the managed world's `datapacks/` directory, then run
`datapack list` and `datapack enable "file/<pack-directory>"` through the
console. Use `reload` for live datapack changes. The repository's
[production canary](../../tools/minecraft-production/datapacks/production-canary)
contains a small spawn, check, and cleanup function.

Use [Pumpkin Package Manager](https://github.com/Pumpkin-MC/ppm) for
compatible WASM plugins.

```sh
plugins_dir=$(resource-pumpkin plugins-dir)
ppm --plugins-dir "$plugins_dir" installed
ppm --plugins-dir "$plugins_dir" install <plugin-id>
vrooli resource restart pumpkin
resource-pumpkin command 'plugins'
```

The server checks WASM signatures. For a component you built and trust,
place its exact metadata name on its own line in
`trusted-local-plugins.txt` next to the `plugins/` directory. Keep that
file writable only by you. Then install the component in `plugins/` and
restart the resource. The trust entry applies only to that name. Pumpkin's
native plugin permissions still apply. The repository includes a
[no-permission Rust canary](../../tools/minecraft-production/plugins/production-canary/README.md).
Marketplace downloads may require an account even when listed as free.

Match the component to the pinned server's exact plugin ABI. In the
isolated load test, CustomSkins 2.0.0 passed the file checksum but Pumpkin
rejected its `handle-event` export as incompatible. The native console
exposes `plugin load`, `plugin unload`, `plugin list` and
`plugin hotreload` for compatible components.

For production, `resource-pumpkin capture-executable` returns the last
supervised executable after checking its recorded checksum. The
[capture workflow](../../tools/minecraft-production/README.md) uses it
to run an isolated shoot with its own world and camera.

The managed server loaded, unloaded and hot-reloaded the no-permission
Rust canary built against its pinned SDK. The pinned watcher responds
to file creation and writes. A rename over an existing component did
not trigger it in the canary. Restart after atomically replacing plugin
files for an ordinary deployment.
