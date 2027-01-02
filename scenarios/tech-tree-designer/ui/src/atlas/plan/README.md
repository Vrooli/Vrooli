# Atlas Plan

A plan answers which applications belong together, where a new responsibility belongs and how much evidence supports it. Start in **Learning systems** to try the sample market assumptions. Fork the world before experimenting with edits if you want an independent history. **Scale study** contains 200,000 generated applications and is read-only.

## Explore a branch

1. Select **Education → Remote labs → Seat handoff**. On a narrow screen, the ellipsis opens the full ancestry and **Inspect selection** opens a sheet. The list under **View** provides a keyboard and screen reader alternative to the canvas.
2. Switch the metric from **Market size** to **Provider links**. Color and readings change while the sibling order stays fixed. A name or slug match is a lead to investigate. Only accepted reuse, composition or merge decisions count toward mapped share. Several providers for one application count once.
3. Select **Turn Queue** and open **Providers** to inspect a connection, or **Simulation** to test a contract. Save a few branches with the bookmark and use **Compare saved branches** to inspect planned share. Parent and child rows each count their own scope, so overlapping rows cannot be summed.

| Intent | Interaction |
| --- | --- |
| Move closer or farther | Wheel, pinch, plus or minus. Zooming reveals the next level when it has room. |
| Pan | Drag the map or the minimap. Shift and an arrow key also pan. |
| Fit the world | Select the zoom percentage, or press Home or 0 on the canvas. |
| Inspect without pointing | Focus the canvas and use arrow keys. Enter selects. Backspace goes to the parent. |
| Fold or expand in place | Shift-click a branch or use Shift and Enter. |
| Edit or open actions | F2 edits the highlighted item. Right-click or use Shift and F10 for actions. |
| Change perspective | **Tiles** shows nested areas, **Overview** summarizes sectors, **Branches** shows ancestry around a center and **List** filters one level by name, alias or ID. |

Tile area follows application count. Very small or empty siblings retain a minimum area so they remain selectable. If there are no applications, equal-sized siblings keep imported sectors and domains visible. The inspector shows the actual child counts. Changing the layout or minimum size never creates applications.

## Edit a placement

**Arrange** lets you drag a tile to preview a new parent or a new sibling position. **Edit → Placement** provides the same operation by searching for a parent and selecting an order. Saving keeps the original ID, including links, markets and commitments that refer to it. Active siblings need distinct names in the editor. An archive hides the branch and retains its records. Restore its parent first if needed. A restored item can be renamed when its old name has been reused.

A save sends a single revision-checked batch. If the world changes, reopen the editor against the current revision. Ctrl or Cmd and Z undoes a change in the current session. Include Shift to redo it. A generation lock applies to the whole subtree and saves independently of a preview.

## Review generation

Open **Tools → Generate branch** on **Seat handoff**. The default offline pass offers a lease timer and a standby queue. **Show diff** allows editing the generated text and proposed names. Uncheck a parent to exclude its descendants. Only checked rows are saved, together as one undoable edit. Changing the settings rebuilds the preview.

- **Offline patterns** run in the browser. The small authored library and general templates produce a starting point for review. Fill visits empty descriptions. Rewrite protects human text unless explicitly enabled for that pass. A manual edit resets generated authorship. Each rewrite stops at 24 eligible descriptions.
- **Local model** exports one to eight proposals for Program Runtime and AI Gateway. Keep the dialog open. Download both the request and the Python runner, then run the command below from the download folder. Load the reply in the same preview. The bundled Seat handoff recording is offered only for the matching sample input.
- **Hosted API** estimates cost from the entered rates, one input token per three serialized characters and the maximum output tokens. Export requires a model and a sufficient positive budget. Atlas makes no hosted request and cannot enforce billing outside Atlas. Inspect the exported scope, context and child names before sharing.

```sh
python3 grow-local.py atlas-request.json > atlas-reply.json
```

The runner requires Python 3, the Vrooli Program Runtime CLI and a configured local writer. It creates a temporary session, requests confidential local-only inference with one provider call and at most 1,024 output tokens, then reclaims the session. The recording in [seat-handoff.json](seat-handoff.json) came from one Ollama gemma4:12b call on December 31, 2026. Its two suggestions need human judgment. For instance, compare Peer Relay Handshake with the existing Instructor Desk before adding a second path to hand over control.

Manual JSON import accepts an object with an `items` array. Each entry has a name and a description. For additions, `parent` is -1 for a direct child of the current scope, or the zero-based index of an earlier entry. Rewrites must preserve names and order. The importer checks structure and limits, then Atlas assigns IDs and computes the placement. Imported files carry no proof of authorship.

## Implementation and regression checks

- [hierarchy.ts](hierarchy.ts) indexes an immutable snapshot. The map, inspector and other views share the same ancestry, active state and accepted-link counts.
- [layout.ts](layout.ts) partitions contiguous sibling ranges by cumulative weight. Clipped ranges are skipped. A navigation measures the destination ancestry and flies over at most 1.25 seconds. Reduced motion jumps directly. [Map.tsx](Map.tsx) owns pointer capture and cancellation.
- [generation.ts](generation.ts) separates proposal construction, import, validation and batch creation. [Editor.tsx](Editor.tsx) previews placement locally and persists the resulting batch through the shared workspace.
- Run `pnpm exec vitest run src/atlas/plan` from the UI directory for the focused tests. The camera cases exercise 100 dispersed destinations at three sizes, automatic detail, minimap geometry and long jumps. The panel and generation cases cover dialog routing, duplicate names, restore, stale revisions, protected text, budget checks and selective acceptance.

For browser verification, try the same Seat handoff flow at desktop and phone widths. Check that **Inspect selection → Tools → Generate branch** remains open after history settles. In Scale study navigate to the last application, press and drag inside the minimap and confirm that the view moves before release. In a fork, arrange a tile, confirm its original ID and undo the change.
