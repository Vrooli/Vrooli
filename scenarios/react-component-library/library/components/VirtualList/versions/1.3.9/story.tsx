import { useEffect, useState } from "react";
import { VirtualList, type VirtualListProps } from "./VirtualList";

interface Row {
  id: string;
  title: string;
  detail?: string;
  meta?: string;
}

type RowsArgs = Omit<VirtualListProps<Row>, "renderItem" | "getItemKey" | "controllerRef"> & {
  items: Row[];
};

const renderRow = (item: unknown) => {
  const row = item as Row;
  return (
    <div style={{ display: "grid", gap: 4, minWidth: 0 }}>
      <strong>{row.title}</strong>
      {row.detail ? <span>{row.detail}</span> : null}
      {row.meta ? <span>{row.meta}</span> : null}
    </div>
  );
};

/** VirtualList takes render callbacks, so this supplies a plain row renderer and keys rows by id. */
export function Rows({ args }: { args: RowsArgs }) {
  return (
    <VirtualList
      {...args}
      getItemKey={(item: unknown) => (item as Row).id}
      renderItem={renderRow}
    />
  );
}

/** A conversation that grows after first paint, to show a follow-the-end list keeping the latest row in view. */
export function Arriving({ args }: { args: RowsArgs }) {
  const [rows, setRows] = useState(args.items);
  useEffect(() => {
    const timer = window.setTimeout(
      () => setRows((current) => [...current, { id: "arrived", title: "New message arrived" }]),
      60,
    );
    return () => window.clearTimeout(timer);
  }, []);
  return <Rows args={{ ...args, items: rows }} />;
}
