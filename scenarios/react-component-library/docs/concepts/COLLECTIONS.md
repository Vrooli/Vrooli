# Collections

For a queue or history list, start with the [working RunQueue example](../../ui/src/contracts/collection-queue.contract.tsx). Supply the original records, their visible fields and the operation that opens a record.

```tsx
<CollectionList
  label="Test runs"
  appearance="rows"
  items={runs}
  fields={{ key: "id", title: "scenario", description: "reason", meta: "project", status: "outcome" }}
  query={query}
  searchFields={["scenario", "project", "reason"]}
  onOpen={open}
  empty={query ? "No matching runs" : "No runs yet"}
/>
```

- Use a stable string or numeric key, even when two records have the same title. The callback receives the original record.
- Without a mapping, the list reads `id`, `title` and optional `description`. Field names are literal top-level keys. Prepare display strings for dates, counts and translated labels.
- Use `currentKey` for the open detail. Keyboard focus and bulk selection can move independently.
- `searchFields` searches the supplied items. Query the backend first for a paged dataset. Virtualization limits rendered rows and needs a bounded viewport.
- Preserve an existing specialized row with `renderItem` when the fields cannot express its interactions. Use `getKey` for a derived identity. Each replaces only its own part of the mapping.

Run `pnpm exec vitest run src/contracts/collection-queue.test.tsx` from the RCL UI directory to check the public import, field mapping, search, opening and empty state.

## Grouped records in the CollectionList draft

The `1.3.13-draft.1` story **Grouped by project** shows the field-based form
`groupBy="project"`. This option is unavailable in published 1.3.12. Pass the original
rows in recency order. The list groups them by first appearance, counts matching rows
and keeps headings out of keyboard navigation.

When names can collide, give each group a stable key and a longer label for the
ambiguous names. Two folders named `app` then show their full paths while a unique
folder named `tools` keeps its short label.

```tsx
groupBy={row => ({
  key: row.projectId,
  label: row.projectName,
  qualifiedLabel: row.projectPath,
})}
```

## One action declaration

For secondary operations, supply one `RowAction<T>[]`. The same resolved declaration drives context menu, long-press menu, overflow, swipe actions, bulk actions, keyboard shortcuts, and command registration. A surface-specific action must become a row action or a container action; callers must not provide parallel menu, swipe, and bulk arrays.

The action fields are:

| Field | Meaning |
|---|---|
| `id` | Stable action identity. |
| `label` | Visible and accessible action name. |
| `icon` | Optional visual affordance. |
| `tone` | `neutral`, `primary`, or `destructive`. |
| `shortcut` | Optional keyboard shortcut displayed by action surfaces. |
| `swipe` | Optional `leading` or `trailing` mobile accelerator. |
| `bulk` | Whether the action is available for the current selection. |
| `hidden(row)` | Omits the action for a row. |
| `disabled(row)` | Returns the reason the action is unavailable, or `false`. |
| `onSelect(rows)` | Executes for one row or an array of selected rows. |

## Row state

`RowSelection` carries `selectionMode`, `selected`, optional `disabled`, optional `disabledReason`, and `onToggleSelect`. Selection policy remains with the scenario; row chrome only renders the computed state. Disabled rows remain keyboard reachable so their reason is discoverable.

## Keyboard table

| Input | Result |
|---|---|
| Arrow Up/Down | Move the focus cursor |
| Shift + Arrow | Extend selection from the anchor |
| Space | Toggle the cursor row |
| Shift + click | Select the inclusive cursor-to-row range |
| Mod + click | Toggle one row |
| Mod + A | Select all visible rows |
| Escape | Leave selection mode and clear selection |
| Enter | Open the cursor row when outside selection mode |
| Printable character | Typeahead to the first matching row |

## Accessibility floor

Collections expose an accessible label, honest list/listbox roles, roving keyboard focus, visible focus indication, `aria-selected` and `aria-disabled` where applicable, an alternative to every pointer gesture, status announcements for selection and bulk outcomes, content reflow without horizontal overflow, and a reason for every disabled action.

## Choosing a collection family

Use `CollectionList` for scenario-owned cards, row actions, selection, swipe
accelerators, and responsive list/card presentations. Use `DataTable` or
`ResourceCollection` when columns, headers, cell alignment, sorting, and table
semantics are the product. Both families may coexist; a card list should not
pretend to be a table merely to reuse a renderer.
