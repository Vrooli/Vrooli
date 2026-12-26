/**
 * @libraryId react-component-library:CaptureGrid
 * @displayName CaptureGrid
 * @description A responsive matrix of declared viewport and theme evidence captures.
 * @version 1.0.8
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:CaptureGrid */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

export interface CaptureCell {
  id: string;
  viewport: string;
  theme: "light" | "dark";
  status: "pass" | "missing" | "stale";
  captureRef?: string;
}
export const CaptureGrid = withClassName(function CaptureGrid({
  cells = [],
}: {
  cells?: CaptureCell[];
}) {
  const strings = useStrings();
  // A gallery of status cells: a list, not a data grid. Nothing in it is
  // interactive, so there is no row/column structure for a grid role to own.
  // The wrapper owns the test id; with no cells it shows a status instead of
  // an empty list, so the component never renders at zero size.
  return (
    <div
      data-testid="visualization.capture-grid"
      style={{ minInlineSize: "min(12rem, 100%)", overflowWrap: "break-word" }}
    >
      {cells.length ? (
        <ul
          aria-label={strings("visualization.capture-grid.evidence-captures", "Evidence captures")}
          style={{
            display: "grid",
            gridTemplateColumns: "repeat(auto-fit, minmax(min(12rem, 100%), 1fr))",
            gap: "var(--space-xs)",
            margin: 0,
            padding: 0,
            listStyle: "none",
          }}
        >
          {cells.map((cell) => (
            <li
              key={cell.id}
              data-status={cell.status}
              style={{
                minInlineSize: 0,
                border: "1px solid var(--color-border)",
                borderRadius: "var(--radius-control)",
                padding: "var(--space-xs)",
              }}
            >
              <strong>{cell.viewport}</strong>
              <span> · {cell.theme}</span>
              <p>{cell.status}</p>
              {cell.captureRef ? <small>{cell.captureRef}</small> : null}
            </li>
          ))}
        </ul>
      ) : (
        <p role="status">{strings("visualization.capture-grid.no-captures", "No captures.")}</p>
      )}
    </div>
  );
});
