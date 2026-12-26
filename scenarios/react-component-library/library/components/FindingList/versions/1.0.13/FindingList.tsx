/**
 * @libraryId react-component-library:FindingList
 * @displayName FindingList
 * @description An actionable list of gate findings with severity, identity, and remediation.
 * @version 1.0.13
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:FindingList */
export interface Finding {
  id: string;
  assetId?: string;
  severity?: string;
  message: string;
  remediation?: string;
}
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { Surface } from "@vrooli/react-component-library/Surface/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { SURFACE_ELEVATIONS } from "@vrooli/react-component-library/VisualRecipes/1";
export const FindingList = withClassName(function FindingList({
  findings = [],
}: {
  findings?: Finding[];
}) {
  const strings = useStrings();
  // The wrapper owns the surface and the test id; the list holds only list
  // items. The empty message is a status beside the (absent) list, never a
  // list item with a status role.
  return (
    <div
      className={SURFACE_ELEVATIONS.raised}
      data-rcl-asset="data-display.finding-list"
      data-testid="data-display-finding-list"
      style={{
        boxShadow: "var(--elev-raised)",
        minInlineSize: "min(16rem, 100%)",
        overflowWrap: "break-word",
      }}
    >
      {findings.length ? (
        <ul
          aria-label={strings("data-display.finding-list.gate-findings", "Gate findings")}
          style={{
            display: "grid",
            gridTemplateColumns: "minmax(0, 1fr)",
            gap: "var(--space-xs)",
            margin: 0,
            padding: 0,
            listStyle: "none",
          }}
        >
          {findings.map((finding) => (
            <li key={finding.id} data-severity={finding.severity ?? "info"}>
              <Surface
                elevation="raised"
                className={SURFACE_ELEVATIONS.raised}
                style={{
                  border: "1px solid var(--color-border)",
                  borderRadius: "var(--radius-control)",
                  padding: "var(--space-xs)",
                }}
              >
                <Stack gap="2xs">
                  <strong>{finding.assetId ?? "Catalog"}</strong>
                  <span> · {finding.severity ?? "info"}</span>
                  <p>{finding.message}</p>
                  {finding.remediation ? <small>{finding.remediation}</small> : null}
                </Stack>
              </Surface>
            </li>
          ))}
        </ul>
      ) : (
        <p role="status">{strings("data-display.finding-list.no-findings", "No findings.")}</p>
      )}
    </div>
  );
});
