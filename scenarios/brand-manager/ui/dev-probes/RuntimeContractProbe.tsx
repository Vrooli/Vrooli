import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import type { OverlayActionList } from "@vrooli/react-component-library/OverlayActionBar/1";

// Deliberately unsafe data drives the real shared drawer contract. The
// component is reached only through Brand Manager's DEV-only query probe.
const actions = [
  {
    id: "primary",
    label: "Vollständige Wiederherstellung der archivierten Sitzung starten",
    primary: true,
    onSelect: () => undefined,
  },
  { id: "two", label: "Aktion zwei", onSelect: () => undefined },
  { id: "three", label: "Aktion drei", onSelect: () => undefined },
  {
    id: "four",
    label: "Dauerhaften Kontinuitätsbeleg mit allen Details anzeigen",
    onSelect: () => undefined,
  },
  {
    id: "five",
    label: "Vollständigen Gesprächsverlauf sicher exportieren",
    onSelect: () => undefined,
  },
] as unknown as OverlayActionList;

export function RuntimeContractProbe() {
  return (
    <FullPageDrawer
      open
      title={actions[0].label}
      closeLabel={actions[1]?.label ?? ""}
      onClose={() => undefined}
      actions={actions}
    >
      <p>{actions[2]?.label}</p>
    </FullPageDrawer>
  );
}
