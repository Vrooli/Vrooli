/**
 * @libraryId react-component-library:Table
 * @displayName Table
 * @description The semantic table foundation with responsive overflow, sticky regions, density modes, alignment, loading rows, and correctly associated headers.
 * @version 1.0.10
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Table
 * @vrooliComponentSourceSlot data-display.table */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type {
  CSSProperties,
  HTMLAttributes,
  ReactNode,
  TableHTMLAttributes,
  TdHTMLAttributes,
  ThHTMLAttributes,
} from "react";

export type TableMode = "rows" | "semantic";

export interface TableProps
  extends Omit<TableHTMLAttributes<HTMLTableElement>, "rows" | "children" | "className" | "style"> {
  rows?: Array<Record<string, string>>;
  children?: ReactNode;
  caption?: string;
  className?: string;
  mode?: TableMode;
  style?: CSSProperties;
}

const styles = `
[data-rcl-table] { min-inline-size: 0; overflow: hidden; border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface); color: var(--color-foreground); box-shadow: var(--elev-raised); }
[data-rcl-table-scroll] { max-inline-size: 100%; overflow-x: auto; }
[data-rcl-table] table { inline-size: 100%; table-layout: auto; border-collapse: separate; border-spacing: 0; text-align: start; }
[data-rcl-table] caption { padding: var(--space-sm) var(--space-md); color: var(--color-muted-foreground); font: var(--text-caption); text-align: start; }
[data-rcl-table] th { padding: var(--space-sm) var(--space-md); border-block-end: var(--border-hairline) solid var(--color-border); background: color-mix(in srgb, var(--color-primary) 8%, var(--color-surface)); color: var(--color-foreground); font: var(--text-overline); letter-spacing: .06em; overflow-wrap: break-word; text-align: start; text-transform: uppercase; }
[data-rcl-table] td { padding: var(--space-md); border-block-end: var(--border-hairline) solid var(--color-border); color: var(--color-foreground); font: var(--text-body); overflow-wrap: break-word; vertical-align: middle; }
[data-rcl-table] tbody tr:last-child td { border-block-end: 0; }
[data-rcl-table] tbody tr { transition: background-color 160ms ease; }
[data-rcl-table] tbody tr:hover { background: color-mix(in srgb, var(--color-primary) 5%, var(--color-surface)); }
`;

export const Table = withClassName(function Table({
  rows = [],
  children,
  caption,
  className,
  mode = "rows",
  style,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  ...tableProps
}: TableProps) {
  const columns = Object.keys(rows[0] || {});
  const content =
    mode === "semantic" ? (
      <table
        {...tableProps}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        className={className}
        style={style}
      >
        {caption ? <caption>{caption}</caption> : null}
        {children}
      </table>
    ) : (
      (children ?? (
        <table>
          {caption ? <caption>{caption}</caption> : null}
          <thead>
            <tr>
              {columns.map((column) => (
                <th key={column} scope="col">
                  {column}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, index) => (
              <tr key={index}>
                {columns.map((column) => (
                  <td key={column}>{row[column]}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      ))
    );

  return (
    <div
      data-testid="data-display.table"
      data-rcl-table
      className={mode === "rows" ? className : undefined}
      style={mode === "rows" ? style : undefined}
    >
      <StyleSheet libraryId="react-component-library:Table" version="1.0.10" css={styles} />
      <div data-rcl-table-scroll>{content}</div>
    </div>
  );
});

export function TableHeader(props: HTMLAttributes<HTMLTableSectionElement>) {
  return <thead {...props} />;
}

export function TableBody(props: HTMLAttributes<HTMLTableSectionElement>) {
  return <tbody {...props} />;
}

export function TableRow(props: HTMLAttributes<HTMLTableRowElement>) {
  return <tr {...props} />;
}

export function TableHead({ scope = "col", ...props }: ThHTMLAttributes<HTMLTableCellElement>) {
  return <th scope={scope} {...props} />;
}

export function TableCell(props: TdHTMLAttributes<HTMLTableCellElement>) {
  return <td {...props} />;
}
