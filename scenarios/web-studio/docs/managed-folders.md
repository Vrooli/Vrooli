# Managed proposal folders

Run these commands on the machine hosting Web Studio. The API reads the source directory there.

```sh
web-studio init "Planner redesign" --project Planner --template review-shell --json
# Edit index.html and add your files at the returned path.
web-studio works sync planner-redesign --dry-run --json
web-studio works sync planner-redesign
web-studio works sync planner-redesign --watch --interval 5
```

Omit folder names to scan the whole inbox. Use the same `--root` on init and sync for a custom inbox. Use `works submit ./export --work planner-redesign` to copy an export into an empty managed folder and sync it immediately. A single enclosing directory is unwrapped. Use `--force` only to merge files, as it overwrites matching names and retains unrelated files.

## Resume an existing proposal

`web-studio works resume <work-id> --json` returns the managed folder ID, path and entry label. Use the default inbox on the host. When a legacy work has no editable source, Studio restores the current presentation and its assets into the inbox. It leaves published history in the snapshot store. The restored manifest disables automatic version discovery so existing asset directories cannot create duplicate review items. Resume preserves unsynced edits. Read work.json before editing.

Run `web-studio compare <work-id>` to see the presentation against its parent, or specify both labels. When there is no parent the comparison can show an alternative from the same work. This does not transfer findings.

## Choose the surface to review

- Use `presentation` for a guided options page, `before-after` for two states, `gallery` for several stills or components, `review-shell` for a prototype with live navigation and commentary, `ux-decision` for a today-vs-proposal choice, `option-compare` for two or three directions against fixed criteria, and `section-review` to approve/change/drop each section with a note.
- Every entry template shares one house design language (the `studio-base` block: Inter, the blue/cyan operational palette, 8px radii, light and dark). The template is the quality floor, not a neutral scaffold — match or exceed its craft. `cli/init_test.go` keeps the block identical across templates.
- Keep an interactive prototype in one HTML entry when all states belong to the same review. The root snapshot includes all its linked assets.
- Add a self-contained `versions/v1/index.html` or `versions/v2/index.html` for each independently reviewable version. Each subdirectory of `versions/` becomes a label. Link those files from the presentation.
- For independent page histories, map labels to existing paths. A file uses its containing directory as the asset root. A directory uses its own index, first HTML or first image. Files sharing a directory share its changes. Keep CSS, fonts and scripts inside that root.

## Optional work.json

All properties in the [schema](work.schema.json) are optional. This example uses an existing work ID. Omit it for new work.

```json
{
  "workId": "planner",
  "title": "Planner redesign",
  "project": "Planner",
  "target": "personal-planner",
  "scope": "page set",
  "entry": "tour.html",
  "label": "tour-v2",
  "revises": "tour-v1",
  "notes": "Reworked the calendar and first visit",
  "versions": {
    "calendar-v2": "calendar/second",
    "onboarding-v1": "first-visit/start.html"
  }
}
```

An explicit versions map replaces automatic discovery. Use `{}` to disable it. Use `"sync": false` to leave a retired source folder in place. Omit entry to select index.html, then the first HTML, then the first image. Keep sources self-contained without symlinks. Use `.studio/inputs/<label>.json` for generation inputs outside the served snapshot.

## Edits and history

Init sets the presentation label to `presentation`. A multi-version folder also defaults to this label. Sync pins the presentation as primary when publishing a named entry. Changes to any included files amend that snapshot and any changed named versions. A reviewed snapshot stays frozen. Give the presentation a fresh label and set revises to its predecessor. Keep reviewed subfolders intact and add the new revision in another directory. An unlabeled single snapshot retains automatic version numbering on each change.

The inbox index stores successful snapshots individually. Retry sync after fixing errors. Removing a mapping preserves its published history. The index associates a folder with one work. Use workId when joining an existing work to avoid ambiguous title matches. Existing unindexed labels are protected against silent replacement. Use `versions update <work> <label> <path> --entry index.html` for deliberate direct amendments. Project, target and title supply creation metadata. Editing these alone does not publish another snapshot.

A generated label can have its own parent. For example, compose inputs for cart-b with `--from shop--cart-a` to include the earlier review and link cart-b to cart-a on first sync. Web Studio infers that relationship only within the same work. An explicit presentation `revises` takes precedence. For independent directions, use separate labels and omit --from. Changing a prompt does not rewrite a published parent relationship.

### Present one interactive proposal

Use the `review-shell` command above and edit the generated index.html. Keep preview state controls on one horizontally scrollable line. Skip titles, round labels and duplicate navigation. Put notes in the sidebar and the proposed interface in the stage. Use the Studio theme variables for legible notes in either theme. Sync detects quoted `data-ws-region` attributes in the entry file. Leave product controls in `stage`. Use `topbar` for presentation choices and `sidebar` for contextual notes. Plain HTML needs no markers.

The version workspace shows the top bar above Preview and opens **Guide** for a marked sidebar unless a decision takes priority. Studio mirrors each review region in a sandbox and forwards clicks and form changes to the original document. The document owns state and event handlers. Preserve the template’s `html[data-ws-docked]` rules to reclaim both rows and columns for the proposal. Check narrow layouts with `html[data-ws-mirror]` styles. Open the file standalone to verify that the switcher and notes also work together outside Studio.
