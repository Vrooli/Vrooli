import * as React from "react";
import { cn } from "../lib/utils";
import { selectors } from "../consts/selectors";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Table as RclTable } from "@vrooli/react-component-library/Table/1";

export interface DataTableColumn<TRow> {
  /** Stable column key — appears in the dynamic selector. */
  key: string;
  /** Pre-translated header label. */
  header: string;
  /** Cell renderer. Returns a React node — primitive scalars get wrapped. */
  cell: (row: TRow) => React.ReactNode;
  /** Optional className applied to <td> and <th>. */
  className?: string;
}

export interface DataTableProps<TRow> {
  rows: ReadonlyArray<TRow>;
  /** Stable id extractor; used for keys + selectors. */
  getRowId: (row: TRow) => string;
  columns: ReadonlyArray<DataTableColumn<TRow>>;
  /** Pre-translated message shown when rows is empty. */
  emptyMessage: string;
  /** Optional caption for SR users; renders as a visually-hidden <caption>. */
  caption?: string;
  /** Click handler when a row is selected. */
  onRowClick?: (row: TRow) => void;
  className?: string;
}

export function DataTable<TRow>({
  rows,
  getRowId,
  columns,
  emptyMessage,
  caption,
  onRowClick,
  className,
}: DataTableProps<TRow>) {
  if (rows.length === 0) {
    return (
      <div data-testid={selectors.shared.dataTable.empty}>
        <EmptyState title={emptyMessage} />
      </div>
    );
  }
  return (
    <div data-testid={selectors.shared.dataTable.root} className={className}>
      <RclTable mode="semantic">
        {caption ? <caption className="sr-only">{caption}</caption> : null}
        <thead>
          <tr>
            {columns.map((col) => (
              <th key={col.key} scope="col" className={col.className}>
                {col.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const id = getRowId(row);
            return (
              <tr
                key={id}
                data-testid={selectors.shared.dataTable.row({ id })}
                onClick={onRowClick ? () => onRowClick(row) : undefined}
                className={cn(
                  onRowClick && "cursor-pointer",
                )}
              >
                {columns.map((col) => (
                  <td
                    key={col.key}
                    data-testid={selectors.shared.dataTable.cell({ id, column: col.key })}
                    className={col.className}
                  >
                    {col.cell(row)}
                  </td>
                ))}
              </tr>
            );
          })}
        </tbody>
      </RclTable>
    </div>
  );
}
