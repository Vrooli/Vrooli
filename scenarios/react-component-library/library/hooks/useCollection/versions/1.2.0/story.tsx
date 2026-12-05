import { useState, type ReactNode } from "react";
import { useCollection, type UseCollectionOptions } from "./useCollection";

interface Item {
  id: string;
  label: string;
}
const items: Item[] = [
  { id: "alpha", label: "Alpha" },
  { id: "beta", label: "Beta" },
];
const getKey = (item: Item) => item.id;

type RowRenderer = (item: Item, selected: boolean, toggle?: () => void) => ReactNode;

// The hook plus the markup its accessibility model asks of a consumer: only
// rows inside the container, a named selection control inside each row.
function Collection({
  options,
  row,
  rows = items,
}: {
  options: Omit<UseCollectionOptions<Item>, "getKey">;
  row: RowRenderer;
  rows?: Item[];
}) {
  const collection = useCollection(rows, { ...options, getKey });
  return (
    <div {...collection.getContainerProps({ label: "Items" })}>
      {collection.rows.map((item) => {
        const { selection } = collection.rowStateFor(item);
        return (
          <div key={item.id} {...collection.getRowProps(item)} data-testid={`row-${item.id}`}>
            {row(item, selection.selected, selection.onToggleSelect)}
          </div>
        );
      })}
    </div>
  );
}

const withCheckbox: RowRenderer = (item, selected, toggle) => (
  <>
    <input
      type="checkbox"
      aria-label={`Select ${item.label}`}
      checked={selected}
      onChange={toggle}
      onClick={(event) => event.stopPropagation()}
    />
    <span>{item.label}</span>
  </>
);

export function SelectableList() {
  return <Collection options={{ selection: { mode: "multi" } }} row={withCheckbox} />;
}

export function KeyboardList() {
  const [opened, setOpened] = useState("nothing");
  return (
    <>
      <Collection
        options={{ onOpen: (item) => setOpened(item.label) }}
        row={(item) => <span>{item.label}</span>}
      />
      <p>Opened {opened}</p>
    </>
  );
}

export function HostedList() {
  const collection = useCollection(items, { getKey, structure: "hosted" });
  return (
    <div {...collection.getContainerProps({ label: "Items" })}>
      <ul aria-label="Items">
        {collection.rows.map((item) => (
          <li key={item.id}>
            <div {...collection.getRowProps(item)} data-testid={`row-${item.id}`}>
              {item.label}
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}

export function EmptyList() {
  return (
    <>
      <Collection options={{}} row={() => null} rows={[]} />
      <p role="status">Nothing here yet.</p>
    </>
  );
}
