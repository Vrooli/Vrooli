# Roblox Studio

Roblox Studio is a user-session resource for creating and controlling editable
Roblox projects. Roblox distributes Studio for Windows and macOS. This resource
runs the Windows build on Linux x86-64 through a dedicated, version-pinned
Kombucha Wine installation.

Run lifecycle commands from the logged-in X11 desktop. The host needs
`xdpyinfo`, `xdotool`, `xdg-mime`, and the dependencies of the Kombucha Wine
runtime. A clean Studio install also needs a WoW64-capable Wine for the vendor
installer's 32-bit WebView2 bootstrap. Set `ROBLOX_STUDIO_INSTALL_WINE` to its
executable if it is separate from Wine on `PATH`. The adopted installation
already contains WebView2. The installer retry retains an incomplete marker
until the vendor process succeeds and the Studio executable is present.
The resource is registered with automatic startup disabled.

```sh
vrooli resource install roblox-studio
vrooli resource start roblox-studio
vrooli resource status roblox-studio
vrooli resource logs roblox-studio --tail 100
vrooli resource stop roblox-studio
```

The installed `resource-roblox-studio` adapter also exposes the interactive
lifecycle commands and `status --json`. It can be used on hosts whose
installed Vrooli control plane predates interactive desktop lifecycle support.
Closing Studio respects the application's save prompts. The adapter uses
`wmctrl` when available and otherwise sends the same window-manager request
using Python 3 and `libX11.so.6`. Save your project before restarting.

Open a local place from the logged-in desktop using the managed installation.
Relative paths resolve from your current directory.

```sh
resource-roblox-studio open "./places/The Third Knock.rbxlx"
```

The command accepts `.rbxl` and `.rbxlx` files and uses the configured Wine
drive mappings. If Studio is already running, use **File > Open** in that
window or save and close it before running `open` again. Check the Studio
window for the place after launch and use `resource-roblox-studio logs` for
launch diagnostics.

The Linux user systemd manager launches Studio and its Wine processes in a
separate resource scope. The scope allows 10 GiB of memory and 2 GiB of swap,
with reclamation starting at 8 GiB.

The adopted Wine prefix lives at `~/.local/share/vrooli/roblox-studio/prefix`.
It contains the local installation, settings, and session state.
Treat the prefix as sensitive. Update Studio through the vendor's own update
flow, then run `resource-roblox-studio version` and check that the updated
build opens on the desktop. Keep project sources in their own workspace,
outside Wine.

Kombucha Wine 11.22 build `20261129140919` contains an X11 fix for the
100 × 100 black square that can appear over Studio. The square comes from
D3D helper windows becoming visible. The verified launch uses hardware
rendering with that fix.

The install command also adds a Roblox Studio launcher to the desktop menu
and registers the browser callback when there is no existing default for
`roblox-studio-auth:`. Uninstall removes the Vrooli desktop entries and
retains the Wine prefix and runtime.

The `resource-roblox-studio mcp` stdio command uses the vendor server in the
same prefix. Enable the MCP server in Studio before trying to discover the
session. The operator completes any Roblox sign-in through the Studio UI.
The [production toolkit](../../tools/roblox-production/) supplies the
editable Rojo project and recording workflow.

- [Roblox Studio setup](https://create.roblox.com/docs/studio/setup)
- [Roblox Studio MCP reference](https://create.roblox.com/docs/studio/mcp)
- [Wine black-square report](https://github.com/vinegarhq/vinegar/issues/973)
- [Kombucha fix](https://github.com/vinegarhq/kombucha/commit/da2ddf27f88352cb2978cbcf0f8539c44fd5fee7)
