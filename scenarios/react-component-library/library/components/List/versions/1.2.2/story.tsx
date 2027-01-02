import { ListItemRow } from "./List";

/** A list row is only valid inside a list element, so the fixture supplies that and nothing else. */
export function ComposedRow() {
  return (
    <ul style={{ margin: 0, padding: 0, listStyle: "none" }}>
      <ListItemRow
        primary={<a href="#commission">Commission title</a>}
        aside={<span>Running</span>}
        content={<p>Last write 5 minutes ago · allowance ends tomorrow</p>}
        footer={<button type="button">Open packet</button>}
      />
    </ul>
  );
}
