# Vrooli Ascension Node Index

The palette is defined by `WORKFLOW_NODE_DEFINITIONS` and `NODE_CATEGORIES` in `ui/src/constants/nodeCategories.ts`. This table is generated from those UI registries; API/compiler support is enforced by its own scenario checks. Each detail link points to the node's maintained documentation.

<!-- BEGIN GENERATED NODE INDEX source=ui/src/constants/nodeCategories.ts source_sha256=faf2e533284a8c10f515102903e92f51f2f1d823924ee11920e861fad7cc630b block_sha256=17aacce2dc3e4fba39a3d153ddcc79093e733b3a581c83b599957a0f6e694310 -->
| Category | Node | Description | Reference |
| --- | --- | --- | --- |
| Navigation & Context | Navigate | Navigate to URL or scenario | [Details](./nodes/navigate.md) |
|  | Scroll | Scroll page, elements, or until visible | [Details](./nodes/scroll.md) |
|  | Tab Switch | Switch between tabs or popups | [Details](./nodes/tab-switch.md) |
|  | Frame Switch | Enter/exit iframe contexts | [Details](./nodes/frame-switch.md) |
|  | Rotate | Flip viewport orientation mid-run | [Details](./nodes/rotate.md) |
|  | Gesture | Swipe, pinch, tap, or long-press | [Details](./nodes/gesture.md) |
| Pointer & Gestures | Click | Click an element | [Details](./nodes/click.md) |
|  | Hover | Move cursor without clicking | [Details](./nodes/hover.md) |
|  | Drag & Drop | Reorder cards or move files | [Details](./nodes/drag-drop.md) |
|  | Focus | Focus fields before typing | [Details](./nodes/focus.md) |
|  | Blur | Trigger blur/onChange handlers | [Details](./nodes/blur.md) |
| Forms & Input | Type | Type text in input | [Details](./nodes/type.md) |
|  | Select | Choose option(s) in dropdowns | [Details](./nodes/select.md) |
|  | Upload File | Attach files to inputs | [Details](./nodes/upload-file.md) |
|  | Shortcut | Trigger keyboard shortcut(s) | [Details](./nodes/shortcut.md) |
|  | Keyboard | Dispatch keydown/keyup events | [Details](./nodes/keyboard.md) |
| Data & Variables | Extract | Extract data | [Details](./nodes/extract.md) |
|  | Set Variable | Store values for reuse | [Details](./nodes/set-variable.md) |
|  | Use Variable | Transform or require variables | [Details](./nodes/use-variable.md) |
|  | Script | Run custom JavaScript | [Details](./nodes/script.md) |
| Assertions & Observability | Assert | Verify page conditions | [Details](./nodes/assert.md) |
|  | Wait | Wait for condition | [Details](./nodes/wait.md) |
|  | Screenshot | Capture screenshot | [Details](./nodes/screenshot.md) |
| Workflow Logic | Conditional | Branch workflow on true/false | [Details](./nodes/conditional.md) |
|  | Loop | Repeat a body with datasets or conditions | [Details](./nodes/loop.md) |
|  | Subflow | Execute another workflow | [Details](./nodes/workflow-call.md) |
| Storage & Network | Set Cookie | Create or update browser cookies | [Details](./nodes/cookie-storage.md) |
|  | Get Cookie | Read cookies into variables | [Details](./nodes/cookie-storage.md) |
|  | Clear Cookie | Delete individual cookies or flush all | [Details](./nodes/cookie-storage.md) |
|  | Set Storage | Write to local/session storage | [Details](./nodes/cookie-storage.md) |
|  | Get Storage | Read local/session storage values | [Details](./nodes/cookie-storage.md) |
|  | Clear Storage | Remove keys or wipe storage | [Details](./nodes/cookie-storage.md) |
|  | Network Mock | Intercept, stub, or delay HTTP calls | [Details](./nodes/network-mock.md) |
<!-- END GENERATED NODE INDEX -->

## Using This Index

- **Regenerate** - after editing `WORKFLOW_NODE_DEFINITIONS` or `NODE_CATEGORIES`, run `node scripts/generate-node-index.mjs --write`; use `--check` to validate the committed table.
- **Documentation** - every palette node must map to its maintained detail page. The generator fails when a node is uncategorized or its detail page is missing.
- **QA sweeps** - use this index to navigate to node details; use the scenario test suite for implementation coverage.
