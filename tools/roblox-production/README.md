# Roblox Studio production

This toolkit supports the game-world workstream in AI video production and funnels.
It follows the Minecraft production pattern of scripting engine behavior and recording
a selected viewport with FFmpeg. Keep editable project sources here and retain takes
in the research run that produced them.

## Start a Studio session

On the enrolled Linux desktop, use the [managed Roblox Studio resource](../../resources/roblox-studio/README.md). Install its current CLI with `vrooli resource install roblox-studio` and check the existing installation with `resource-roblox-studio status`. Open an editable local place using `resource-roblox-studio open path/to/place.rbxlx`. The resource resolves the managed Wine installation and drive mappings. If Studio is already running, use File → Open in the existing window. The managed resource successfully opened and played the complete local short and a slate canary.

In an open place, enable Studio as MCP server under Assistant Settings. Use `resource-roblox-studio mcp` as the local stdio command. Studio discovery and read-only Luau inspection of a Play client worked. On the current Wine desktop the built-in video recording action returns `NoDeviceSupport`, so use the X11 viewport recorder below.

### Other installations

On Linux with Flatpak available, run `./studio install`, `./studio status`, and
`./studio launch` from this directory. Vinegar bootstraps the Roblox Studio build
and compatibility runtime. `./studio update` updates the user Flatpak and
`./studio manage` opens Vinegar settings. Native Vinegar installations can use
the launch and manage commands and update through their package manager.
[Upstream installation](https://vinegarhq.org/Vinegar/Installation.html)

Windows and macOS support the native Studio installer. Enable Studio's built-in
MCP server through Assistant → Manage MCP Servers and connect with the official
Codex quick connect or stdio configuration. Call `list_roblox_studios` to select
the session before editing scripts, running Luau, or controlling play mode.
[Studio setup](https://create.roblox.com/docs/studio/setup)
[Studio MCP](https://create.roblox.com/docs/studio/mcp)

## Produce the proof take

Use Rojo 7.7.1 to build the editable local place from the source project. Run `rokit install` in this directory if Rokit manages your tools. The [pinned release](https://github.com/rojo-rbx/rojo/releases/tag/v7.7.1) also provides standalone binaries.

```sh
rojo build default.project.json --output /tmp/footstep-town.rbxlx
```

Open the place in Studio and start Play mode. The scene runs for 24 seconds
and holds its final frame. The script defines the town, named actors, door and
light cues, camera cuts, and captions. Edit the Luau file and rebuild into a
fresh path. For a live editing loop, run `rojo serve default.project.json`
and connect from the Rojo Studio plugin on the same machine. The sync server
defaults to loopback. The pilot verified the build, source mapping, and local
sync endpoint with Rojo 7.7.1.
[Rojo release](https://github.com/rojo-rbx/rojo/releases/tag/v7.7.1)

For a take, use the Studio viewport at a portrait aspect ratio. On X11, select the intended
window ID with `xwininfo`, start the capture shortly before Play, and trim
the setup frames from the take.

```sh
./record --check --portrait 0xWINDOW
./record --portrait 0xWINDOW 30 /tmp/footstep-town-raw.mp4
```

Replace `0xWINDOW` with the hexadecimal ID. If the selected window includes
Studio chrome, pass `--viewport WIDTHxHEIGHT+X+Y` to both commands with the
viewport's size and top-left offset in window-relative pixels. The check
prints the final capture rectangle. Portrait mode center-crops to exact 9:16
at native pixel density, so preview framing with the same viewport geometry.
Keep that window mapped and its size fixed during the take. The capture
requires `xwininfo`, an accessible X11 display, and FFmpeg with x11grab and
libx264. It writes a silent 30 fps H.264 MP4 and preserves existing output files.

Use `--recoverable` for long or experimental takes. It writes a fragmented MP4
so completed fragments can be decoded if the recorder is killed before it
closes the file. Check the recovered duration and decode it before editing.
An interrupted file may end early. To make a standard editing copy, run
`ffmpeg -n -i interrupted.mp4 -c copy -movflags +faststart editing-copy.mp4`.

On hosts with NVIDIA NVENC, `--encoder nvenc` moves H.264 compression onto
the GPU. The default is `--encoder x264`. Use FFmpeg's final duplicate and
drop counters and inspect a moving take before qualifying a viewport size.

### Align a take to a visual slate

For a new episode, use the [scripted camera and slate module](CINEMATIC-TAKE.md).

In the **captured rectangle**, place an opaque slate at (2% of width, 2% of
height). It spans 12% of width and 6% of height. Paint its left half RGB
(255, 0, 255) and its right half RGB (0, 255, 255). Use a screen-space overlay
above the shot and align it to the final crop. When recording begins, hold the
slate on screen for at least half a second. Hide the entire slate on the render
frame that starts the scene clock.

```sh
start=$(./slate-trim /tmp/footstep-town-raw.mp4) || exit 1
ffmpeg -n -ss "$start" -i /tmp/footstep-town-raw.mp4 -c:v libx264 -crf 18 /tmp/footstep-town-aligned.mp4
```

For a narrated cut, use the [shared narration and scene mix](../media-production/README.md#align-a-dry-take-and-mix-its-scene)
with the aligned, cropped picture. Import the WAV stems into your editor or use
the mix receipt in the [vertical editor](../minecraft-production/README.md#direct-a-take-and-add-on-screen-cues)
to conform the final mix and aligned captions together.

The detector uses the decoded video timestamps and returns the first clear
frame after at least three consecutive slate frames. A second clear frame
confirms the transition. It scans the first 15 seconds by default and exits
with an error when the slate is missing or incomplete. Use `--scan-seconds N`
for a longer lead-in. Run `python3 test_slate_trim.py` to verify the protocol
with synthetic takes.

The original story follows the trend's odd town rule and reversal. Milo runs
to power the streetlights until a neighbor takes a step and the town joins in.
[Reference Roblox short](https://www.youtube.com/watch?v=KeUM98Q_JKk)

### Finish a capture session

Replay takes in the same Studio window. File → Open can launch another
window. When switching places, close the previous production window after
the new place loads. Wait for the recorder to exit and verify the take before
releasing the viewport. If capture is cancelled, send
the recorder an interrupt and wait for it so it can close the file.

Stop Play mode before closing the production place. When the shoot opened
Studio, run `resource-roblox-studio stop` and check that
`resource-roblox-studio status` reports it closed. If Studio asks to save,
handle the prompt before continuing. When the shoot borrowed an existing
Studio session, close only the production place. Editing and cover export
from saved footage can run after the session ends.

## Earlier isolated Linux pilot

The official Windows installer under Wine 11.0 deployed Roblox Studio
0.748.0.7481526 into an isolated prefix. A direct launch displayed Studio's
sign-in screen and offered browser login when the embedded login failed.
Signed-in access is required to validate place loading and record the film.
The Vinegar lifecycle commands still need an end-to-end run on a host with Flatpak.

For an existing Wine deployment, run `./studio-wine PREFIX INSTALL_DIRECTORY status`
from the intended desktop. Then run
`./studio-wine PREFIX INSTALL_DIRECTORY launch /tmp/footstep-town.rbxlx`.
This resolves the place through Wine's drive mappings. The isolated Linux pilot
verified that the launch opens Studio with a local place argument.

The vendor's `StudioMCP.exe` answered MCP initialization under Wine. For an
isolated Wine installation, use `studio-mcp-wine PREFIX INSTALL_DIRECTORY`
as the MCP transport command in the same desktop session. The install directory
must contain the vendor executable. Place control requires Studio's MCP toggle
and a discoverable instance. The signed-out pilot returned an empty Studios list. Luau 0.748 compiled the scene script, and a selected X11 test window yielded a
30-frame H.264 canary.

The host's physical X11 desktop crashed during the default Wine launch.
Relaunching with `LIBGL_ALWAYS_SOFTWARE=1` produced a visible Studio window
on that desktop. Use this environment option if the same graphics failure
recurs. The signed-in viewport still needs a performance check.
