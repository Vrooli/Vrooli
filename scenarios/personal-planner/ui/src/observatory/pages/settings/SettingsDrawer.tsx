import { useEffect, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Drawer } from "../../ui/Drawer";
import { Presence } from "../../ui/Presence";

/** The longer Settings tasks (share, restore, archive…) open in a drawer over the page. */
export type SettingsFlow = "timeOff" | "share" | "shared" | "calendarExport" | "restore" | "archive" | "diagnostics";

/**
 * Mounts one flow's drawer over the app frame, with a scrim that closes it
 * and Escape. Content stays mounted while the exit animation plays.
 */
export function SettingsDrawer({ flow, title, onClose, render }: {
  flow: SettingsFlow | null;
  title: (flow: SettingsFlow) => string;
  onClose: () => void;
  render: (flow: SettingsFlow) => ReactNode;
}) {
  useEffect(() => {
    if (!flow) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [flow, onClose]);
  const host = document.getElementById("app");
  if (!host) return null;
  return createPortal(
    <Presence
      value={flow}
      render={(shown, closing) => (
        <>
          {closing ? null : <div className="drawer-scrim" onClick={onClose} aria-hidden="true" />}
          <Drawer closing={closing} onClose={onClose} label={title(shown)}>
            <div className="dt" role="heading" aria-level={2}>{title(shown)}</div>
            {render(shown)}
          </Drawer>
        </>
      )}
    />,
    host,
  );
}
