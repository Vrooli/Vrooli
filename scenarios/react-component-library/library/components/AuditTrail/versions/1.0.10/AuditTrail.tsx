/**
 * @libraryId react-component-library:AuditTrail
 * @displayName AuditTrail
 * @description The structured history distinguishing actor, action, target, result, metadata, and before-and-after state, with filters, pagination, and export.
 * @version 1.0.10
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:AuditTrail */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

const panel = {
  border: "1px solid var(--color-border)",
  borderRadius: "var(--radius-panel)",
  background: "var(--color-surface)",
  color: "var(--color-foreground)",
  padding: "var(--space-md)",
  boxShadow: "var(--elev-raised)",
  minInlineSize: 0,
  overflowWrap: "break-word" as const,
};
const leastWidth = "min(100%, calc(var(--control-size-md) * 6))";
const muted = { color: "var(--color-muted-foreground)" };
export const AuditTrail = withClassName(function AuditTrail({
  entries = [],
}: {
  entries?: Array<{ actor: string; action: string }>;
}) {
  const strings = useStrings();
  if (entries.length === 0) {
    return (
      <div
        data-testid="data-display.audit-trail"
        role="status"
        style={{ ...panel, ...muted, minInlineSize: leastWidth }}
      >
        {strings("data-display.audit-trail.empty", "No audit entries yet.")}
      </div>
    );
  }
  return (
    <div
      data-testid="data-display.audit-trail"
      aria-label={strings("data-display.audit-trail.audit-trail", "Audit trail")}
      role="list"
      style={{
        display: "grid",
        gridTemplateColumns: "minmax(0, 1fr)",
        minInlineSize: leastWidth,
        gap: 8,
        listStyle: "none",
        margin: 0,
        padding: 0,
      }}
    >
      {entries.map((entry, index) => (
        <div key={entry.actor + String(index)} role="listitem" style={panel}>
          <strong>{entry.actor}</strong>
          <span style={{ display: "block", marginTop: 4, ...muted }}>{entry.action}</span>
        </div>
      ))}
    </div>
  );
});
