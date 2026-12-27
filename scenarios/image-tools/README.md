# Tarazed · Image Tools

Tarazed is a local photo library with an editor. Find a picture by date, name, subject or text. Try a change, keep the version you like, then choose what leaves your computer. The original file stays intact.

The scenario, command, URL scheme and service IDs stay `image-tools`. Other applications can run the same tools without opening a browser.

## Start here

```sh
make -C scenarios/image-tools setup
vrooli scenario start image-tools
vrooli scenario wait image-tools
```

Open [Tarazed on this computer](http://127.0.0.1:20005). A home installation trusts people with access to this computer. The app listens on loopback. Use a protected tunnel to reach it from a phone. For a multi-user server, read the [access contract](docs/reference/api-endpoints.md#access-and-guest-view) before exposing any port.

Choose **A folder on this computer**, **My phone**, **A Google Photos download** or **An Immich library**. For a quick try, choose a file you own. Open it, select **Edit**, try **Fix the light**, and adjust a slider. **Done** keeps your work. **Send out** creates a separate file. Photos, ordinary edits and local exports work before you install any models.

## Pick up where you left off

- **Find a tool.** Choose **Quick actions** in Settings or press **Ctrl K** or **⌘ K** in the library. Search for a tool by what it does. Open its card to check the inputs and makers.
- **Understand a wait.** Open the activity indicator for current work. Activity keeps progress, the reason for a hold and the result when it is ready. Closing a setup sheet lets the work continue.
- **Control online costs.** Open **This computer → Spending**. See recorded charges, pending estimates and the reset time. Set a monthly limit of zero to block paid work. A limit alone never authorizes a transfer.
- **Repeat an edit.** Choose **Do this to more** in Studio and review the sample. A desktop edition with a [household license](docs/reference/license.md) can offer a purchase here. Regular Vrooli installations keep their existing capabilities.

## Build on it

| Goal | Start here |
|---|---|
| Import or move a library | [Quickstart](docs/QUICKSTART.md) · [Sources, backup and restore](docs/reference/library.md) |
| Make a picture with reusable steps | [Studio](docs/guides/studio.md) · [Revision and playback contract](docs/reference/steps.md) |
| Pick a tool or model | [Tools](docs/reference/tools.md) · [Toolkit and This computer](docs/reference/house.md) |
| Understand an export decision | [Permissions and review](docs/reference/permissions.md) |
| Call the service | [CLI](docs/reference/cli-commands.md) · [HTTP](docs/reference/api-endpoints.md) |
| Change the product | [Requirements](PRD.md) · [Design](DESIGN.md) · [Architecture](docs/concepts/ARCHITECTURE.md) |
| Reproduce the checks | [Testing](docs/internal/TESTING.md) · [Outstanding evidence](docs/internal/PROGRESS.md) |

## Query before adding a tool

```sh
image-tools tools list --json
cd scenarios/image-tools
make capability-check
python3 core/check.py
```

[The tool list](api/internal/capability/manifests.seed.json) describes inputs, settings, makers and output. The CLI, typed calls, cards and [tool reference](docs/reference/tools.md) derive from it. A caller must also check model availability and the decision for the proposed use. Being listed carries no permission to send, train, spend or sell.

## Data and recovery

Stop the service before a filesystem-level copy. An exported file by itself does not contain your editable history. Use a library backup for migration, keep it outside the working library, and restore into an empty installation to test it. Linked folders still need their original files. [Storage and recovery](docs/concepts/DATA.md) explains ownership and deletion.
