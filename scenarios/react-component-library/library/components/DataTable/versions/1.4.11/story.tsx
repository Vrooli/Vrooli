import { DataTable, type DataTableProps } from "./DataTable";

type Row = Record<string, string>;
type TableStoryArgs = Omit<
  DataTableProps<Row>,
  "columns" | "getRowKey" | "rowActions" | "onRetry"
> & {
  columns: Array<{ id: string; header: string }>;
  rowActions?: Array<{ id: string; label: string }>;
};

const noop = () => undefined;

/**
 * Accessors and handlers are functions, which story args cannot carry. The specimen derives
 * them from the declared column ids and row ids and forwards every other arg unchanged.
 */
export function Table({ args }: { args: TableStoryArgs }) {
  const { columns, rowActions, ...props } = args;
  return (
    <DataTable<Row>
      {...props}
      columns={columns.map((column) => ({
        ...column,
        accessor: (row) => row[column.id] ?? "",
        sortValue: (row) => row[column.id] ?? "",
      }))}
      getRowKey={(row) => row.id ?? ""}
      rowActions={rowActions?.map((action) => ({ ...action, onSelect: noop }))}
      onRetry={noop}
    />
  );
}
