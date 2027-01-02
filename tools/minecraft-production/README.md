# Minecraft production experiment

This experiment advances the game-world film track (AV8) of the AI video
production research topic. The [Horizon repository named in AV8](https://github.com/horizon-rust/horizon)
returned HTTP 404. The candidate tested here is the upstream Rust server
[Pumpkin 0.2.2+26.3-26.60](https://github.com/Pumpkin-MC/Pumpkin/releases/tag/0.2.2%2B26.3-26.60).
The official Linux x64 binary was checked against GitHub's published SHA-256
`3755df414cdece664223388a93421c5c674682f5b9264387416b8a9074cd8d59`.
It advertised Java protocol 777 on startup. A separate Java 26.3 client
was installed and used for capture.

The [Pumpkin resource](../../resources/pumpkin/README.md) uses `vrooli resource`
for acquisition, private lifecycle, and readiness. Its configured working
directory keeps runtime files out of the verified binary directory. A live
Linux x86-64 canary installed the resource, observed the loopback listener
at port 25575, stopped it with a completed save, restarted with the same
world, and stopped it again.

Use Pumpkin's native command and plugin surfaces for world control, with a
separate production job for directing and recording a client. The official
26.3 client requires Java 25.

## Chicken experiment

```bash
python3 tools/minecraft-production/chicken_ca.py --steps 24
```

Each JSON line gives ordered console commands and a hold in seconds. The track
stages an original white-tile board, then applies Langton's ant. On white the
chicken turns right. On black it turns left. It flips the tile underneath and
moves forward one square. The same rule generates every cue, including revisits.
The block assertions bracket each flip so a future runner can stop when the
observed world diverges from the planned state.

Run this track only in a dedicated production world. In the loopback console
test, Pumpkin recognized the tagged chicken and accepted teleport commands.
It acknowledged `forceload` but rejected the board fill as unloaded during the
headless replay. Block predicates failed, so the replay did not demonstrate
the automaton. The live capture used a compatible camera client to keep the board chunks
active and verify the updates.

## The chicken algorithm

A 720 × 1280 short from live Pumpkin gameplay. The camera is
the official Minecraft Java 26.3 client on an isolated Xvfb display. The
take used the existing Pumpkin release, Temurin Java 25.0.5.1, and a
synthetic local camera identity. The capture runner starts its own
loopback-only world on port 25576 with online login disabled. It uses
neither an account token nor the managed server's saved world.

The game writes one block directly underneath the chicken before filling
the rest of its 3 × 3 display tile. The runner verifies the old and new
center blocks for all 24 moves. At step five the chicken returns to its
starting black tile, turns left and changes it back to white. The actor
moves via small server-command teleports. The camera opens with an in-world chicken close-up. It follows the first
five steps from an angled spectator view, switches overhead when the whole
pattern matters, and returns to the chicken for the close.

```bash
python3 tools/minecraft-production/stage_client.py /tmp/vrooli-minecraft-client-26.3
python3 tools/minecraft-production/record_chicken.py \
  --client /tmp/vrooli-minecraft-client-26.3 \
  --take /tmp/chicken-algorithm-new-take
python3 tools/minecraft-production/edit_chicken_short.py \
  /tmp/chicken-algorithm-new-take /tmp/the-chicken-algorithm.mp4
```

Install and start the Vrooli Pumpkin resource once to make its verified
executable available to the capture command.

The staging command verifies the pinned Mojang version manifest, launcher
libraries, asset hashes, and Temurin Java runtime. It copies hash-matching
files from the existing client cache when available. Staging and capture
reserve disk through Vrooli. Capture needs Xvfb, xdotool, FFmpeg and the
staged client. The editor uses FFmpeg with libass and libflite plus DejaVu
Sans fonts. The generated videos, bundled client assets, and runtime
files belong in local storage.

The research copy and checksum manifest are in
`~/.vrooli/research/topics/ai-video-production-and-funnels/runs/programme-three-20261111/av8-worlds/chicken-algorithm/`.
Source footage, cue timings, the Pumpkin transcript, and caption
source are alongside the final. The film contains synthetic narration
and original in-game staging. It is retained for local research.

The managed resource also accepts native commands through
`resource-pumpkin command`. Its datapack canary was enabled, executed,
reloaded, and executed again. The recording runner keeps using a separate
production instance so the synthetic camera and shoot world stay isolated.
An original [Rust WASM canary](plugins/production-canary/README.md)
exercises the managed plugin lifecycle.

A second take from a fresh world reproduced all 24 cell coordinates and
color decisions, with 24 block changes and 49 passing server predicates.

## Village shoot

`record_village.py` runs an isolated vanilla Java 26.3 server and records
silent H.264 clips from a spectator client. The vanilla world generator
supplies the village and surrounding terrain. The runner stages the boards,
chicken and farmer witness in that world.

Use the staged 26.3 client and
[official 26.3 server JAR](https://piston-data.mojang.com/v1/objects/33680f5f2ac32864d6d7cf5e56a705fdb3e05f4c/server.jar).
The runner checks the server JAR against the Mojang manifest's pinned SHA-1,
starts it on loopback and creates a fresh world per take. Xvfb, xdotool,
FFmpeg, ffprobe and the Vrooli disk reservation CLI are required.

```bash
python3 tools/minecraft-production/record_village.py \
  --client /tmp/vrooli-minecraft-client-reproducible-26.3 \
  --server /tmp/vrooli-village-production/runtime/server.jar \
  --take /tmp/vrooli-village-production/takes/example \
  --seed 20261127 --origin 0 80 0 --structure minecraft:village_plains \
  --board-offset -20 -13 --board-raise 3 --render-distance 14 --size 720 1280
```

Use `--scout` for an aerial check before staging. The origin is the starting
point for both `--biome` and `--structure`. Each search runs independently
from that origin. When both flags are set, the located structure anchors
the shoot and the biome result remains in `location.json`. Pass
`--structure ''` to anchor at the located biome or the origin. `--board-offset DX DZ`, `--board-raise`, and
`--highway-offset DX DZ` control placements relative to sampled terrain
and the anchor in `location.json`. `--render-distance` sets both server and
client chunk view distance.

For a modded client, add `--profile DIR --launcher DIR/launcher.json`.
The launcher JSON contains `classpath`, `main_class` and optional `jvm_args`.
The runner copies the profile's mods, config, resource packs, shader packs
and options into the take. Add `--shader PACK.zip` to select an Iris pack and
require confirmation in the client log. On the production NVIDIA host, Xvfb
uses Zink with `MESA_LOADER_DRIVER_OVERRIDE=zink LIBGL_KOPPER_DRI2=1
__GLX_VENDOR_LIBRARY_NAME=mesa`. The runner writes those settings and
`glxinfo -B` output to `graphics.log` when glxinfo is present.

`timing.json` contains the ordered narration beats, clip durations, in-world
camera keyframes and clip-local turn, flip and arrival times. Event times use
the recording clock and can lead the first visible frame by a server tick
plus client rendering time. To reuse or adjust a path, pass `--camera-plan`
with a JSON object keyed by clip stem. Each value is a list of
`[seconds, [eyeX, eyeY, eyeZ, aimX, aimY, aimZ]]` pairs. Times start at zero
and increase strictly. The interpolator eases between poses and accounts for
the spectator eye height. Keep action shots long enough for their hard-coded
move cues.

The highway starts from the full state **after** `--late-step` (default
10,400). The runner merges contiguous dark tiles into row fills and checks
all staged dark cells in-world. It then records two consecutive 104-move
periods and checks the ending state of the cells touched in each period.
`highway-checkpoint.json` records the exact staged tiles, world origin and
period displacement. The steps preceding the checkpoint are computed.
Use `--highway-overview-only` to stage the same checkpoint and record the
aerial alone. For Complementary Reimagined, a profile can include
`shaderpacks/ComplementaryReimagined_r5.10.zip.txt` with
`CLOUD_STYLE_DEFINE=0` for a clear aerial plate.

## Village shoot and portrait edit

The village route uses a checksum-verified Minecraft Java 26.3 server to
generate and locate vanilla structures. The managed Pumpkin route above
remains available for Rust server and native control experiments. The village
capture starts a fresh, loopback-only world for each take.

```bash
tools=tools/minecraft-production
client=/tmp/vrooli-minecraft-client-reproducible-26.3
profile=/tmp/vrooli-village-shader-profile
python3 "$tools/stage_client.py" "$client" --with-server
python3 "$tools/stage_render_profile.py" --client "$client" \
  --output "$profile" --feature shader
python3 "$tools/record_village.py" --client "$client" --profile "$profile" \
  --zink --take /tmp/vrooli-village-fresh-take
```

The defaults frame a 720 × 1280 shoot at 30 fps, with 14 chunks of view
distance and the nearest plains village to world origin. Set `--origin X Y Z`
to use coordinates or to change the search origin. `--biome` and
`--structure` resolve independently from that origin. When both are supplied,
the structure anchors the shoot and both results appear in `location.json`.
Use `--scout` to generate a short establishing pass before staging the action.
The offset and raise flags position the test field relative to that anchor.
Stage audio and an edit from the retained research run's script and cut plan.

`stage_render_profile.py` pins the contents and hashes of a Fabric profile.
Choose `--feature shader` for Iris, Sodium, and either Complementary Reimagined
or `--shader-pack bliss`. Choose `--feature horizons` for Distant Horizons.
Iris with Complementary rendered the portrait take on NVIDIA through Zink.
Distant Horizons separately captured a scout and built a client-only LOD
cache. The joint Iris and Distant Horizons profiles crashed on the tested
graphics stack. Use the separate profiles to reproduce the working results.

### Camera and edit handoff

Define each shot by its subject, the information it reveals, and the
camera action that explains it. The village sequence uses an eye-level
push, a moving establishing wide, a three-quarter action shot, a true
overhead for the pattern, and a reaction cut. Film actions and camera
moves on separate clocks. Keep enough head and tail for the cut and
inspect portrait framing before recording the full sequence.

`--camera-plan` accepts a JSON object keyed by clip stem, with values like
`[[0,[eyeX,eyeY,eyeZ,aimX,aimY,aimZ]],[7,[...]]]`. Times are seconds from
the start of the clip and coordinates are world positions. The runner
interpolates the eye and aim paths and records the resolved keyframes,
clip durations, and actor cues in `timing.json`. A different game or
live-action shoot can use the same eye/target and source-range planning
without executing Minecraft console commands.

`short_narration.py` accepts `[[beat_id, spoken_text], ...]`. Use pipes for
optional phrase breaks. Vrooli Audio Tools synthesizes the narration and
the managed Whisper endpoint aligns the approved text to the audio.
`vertical_edit.py` accepts an edit manifest with source ranges, a voice
directory, a sound bed, and timed narration placements. It overlays
dialogue, emphasis, or quiet captions in the picture and also exports
SRT. The publication title and description are separate metadata. The
editor accepts ordinary footage from other capture routes.

### Direct a take and add on-screen cues

Use the [shared narration and scene mix](../media-production/README.md#align-a-dry-take-and-mix-its-scene) to choose alternates line by line, align captions, and export separate stems. In a vertical cut recipe, set `scene_audio` to the path of the mix receipt. The editor takes caption timing and final audio from that receipt.

Retain `narration` entries for lines with authored `style` or `caption_y`.
Identify the line with `beat`. If an entry also supplies `at`, its start
must match the scene audio.

The edit manifest accepts optional `callouts` with `start`, `end`, `text` and `y` in 1920-pixel vertical coordinates. Use them for picture-synchronized action cues. The ASS export renders these above the image independently of the dialogue. The SRT contains spoken captions.

A cut can also declare `graphics` to draw visual cues over the footage.
Each cue specifies `start`, `end`, `kind` (`arrow` or `tile`), a list
of 1080 × 1920 picture-space `points`, and optional `color` and `width`.
Use an arrow's points as an ordered spine and a tile's points as its
projected corners. The renderer emits vectors beneath dialogue, preserving
the same cut timing in the retained ASS. Position, orientation and source
ranges should be checked against the finished edit after any reframing.

For a follow-up with actors alternating on the same board, run
`python3 board_rehearsal.py EXPERIMENT.json`. Supply `starts` as ordered
`[x, z, heading]` triples (0 north, then clockwise), a total `turns` count,
and a list of `checkpoints`. The result records the first time an actor
reads a tile last changed by a different actor, and snapshots the actors
and dark tiles. It previews rule behavior before booking game capture.

For board-tile graphics on actual footage, check the outline against the
whole visible tile at the first and last cue frames and at the flip. The
server's acknowledgment time can precede the visible pixel change. A
locked overhead gives a stable grid for registration. The underlying
color change can carry the teaching beat if geometry cannot be confirmed.

### Check a single speaker before summing narration

Record final start seconds and measured duration after trimming and speed changes, in timeline order. For example, save the following as placements.json.

```json
[{"id":"wait","at":13.55,"duration":2.12},{"id":"left","at":15.58,"duration":1.14}]
```

Run `python3 tools/minecraft-production/check_voice_joins.py placements.json`. The example exits 1 because “left” starts 90 ms before “wait” ends. Move the reaction to 15.74 s and rerun to see 70 ms of separation. Run separately for each speaker. Keep intentional interruptions documented. Check internal silence on the assembled dry stem with `python3 tools/media-production/game_rehearsal.py pauses dialogue.wav`. A summed stem can conceal overlap, and a clean join can still sound hesitant.

## Pumpkin two-actor capture

`record_pumpkin_exchange.py` records a resettable private scene in the managed
Pumpkin Rust release and connects an offline synthetic Minecraft Java 26.3
camera client. The Pumpkin release is the resource's pinned
`0.2.2+26.3-26.60` artifact from `Pumpkin-MC/Pumpkin`; its metadata pins the
binary SHA-256 but does not pin a source commit. The client version is pinned
separately by `stage_client.py` and is used as the renderer/camera only.

The runner creates an isolated world per take, disables online authentication,
uses loopback only, stages two tagged villagers and records timed server cues.
Each take retains the Pumpkin config/world, logs, camera clips, scene source,
actor cues, exact hashes and timing metadata. The `full` mode records wide,
reaction and reveal shots. `selected-shot-replay` resets to a clean world,
recreates the prior false start and repeats only the final reveal sequence.
Neither mode creates audio, captions or a whole film by itself.

```sh
python3 tools/minecraft-production/stage_client.py /tmp/vrooli-minecraft-client-26.3
python3 tools/minecraft-production/private_network_check.py \
  --pumpkin "$HOME/.vrooli/artifacts/pumpkin/0.2.2+26.3-26.60/pumpkin" \
  --work /tmp/pumpkin-private-admission
python3 tools/minecraft-production/record_pumpkin_exchange.py \
  --client /tmp/vrooli-minecraft-client-26.3 --take /tmp/pumpkin-exchange-full \
  --network-receipt /tmp/pumpkin-private-admission/private-network-receipt.json
python3 tools/minecraft-production/record_pumpkin_exchange.py \
  --client /tmp/vrooli-minecraft-client-26.3 \
  --take /tmp/pumpkin-exchange-selected-replay --mode selected-shot-replay \
  --network-receipt /tmp/pumpkin-private-admission/private-network-receipt.json
```

The runner exposed a chunk-load failure on the first world fill. Pumpkin
acknowledged a `forceload add` request in v9 and v10, but the next fill still
failed. A source-only candidate moved the set into the spawn chunk and matched
the known-good seed and view distance. Under a capacity claim, v14 then passed
the floor/path fills, both actor spawns, actor existence checks and initial
camera movement. Its first timed cue hung because the runner batched the cue
command and confirmation `say` in one console write. A second try confirmed
the `say` text is not echoed by this Pumpkin console. The runner now sends each
game command separately and records Pumpkin's actual `fill`/`tp` acknowledgement
as the cue confirmation. This fix is not yet runtime verified; prior attempts
and cleanup receipts remain in the run evidence.

**Network admission is required before every camera-client run.** Run
`private_network_check.py` first. It launches Pumpkin only inside
`bwrap --unshare-net`, verifies the namespace has only loopback and no routes,
connects to the local Pumpkin listener, and checks that a numeric external
route is denied before packets can be sent. It stops Pumpkin and writes a
receipt. Pass that receipt with `--network-receipt` to the exchange runner;
the runner checks its timestamp, Pumpkin binary hash, loopback proof, egress
denial, exact local peer port, and clean server exit before creating a client process. The admission
receipt proves only the server-only sandbox and TCP loopback; a Java client
must remain stopped if either proof fails. This route also needs a separate
preflight proving the client can reach the local endpoint while egress remains
denied.

For AV8's 2026-12-22 run, the server-only receipt passed for artifact SHA
`3755df414cdece664223388a93421c5c674682f5b9264387416b8a9074cd8d59`; see
`runs/steward-class-fix-engine-o7-20261222/evidence/private-network-admission/`.
The port-25589 receipt matches the exchange runner's default exactly and its
guard rejects a mismatched port or a planted successful external-connect
result. The client run remained inside the namespace and failed at the first
world fill with `That position is not loaded`; Pumpkin acknowledged a
four-chunk force-load request. Client Realms and Bedrock discovery requests
failed because the sandbox has no route. They remain sanitized local log
evidence, with no external packets sent by the admission probe. Earlier direct
synthetic-client attempts were outside this network guard and are not examples
to repeat. The next run still needs the same admission receipt and namespace
guard.
