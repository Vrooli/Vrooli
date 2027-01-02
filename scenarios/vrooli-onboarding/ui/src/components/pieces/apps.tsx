import type { App, KeptApp, Memory } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { CSSProperties, ReactNode } from "react";
import { useChange } from "../../hooks/useChange";
import { t } from "../../i18n";
import { lightOf, pathOf, statusOf } from "../../lib/apps";
import { size } from "../../lib/words";
import { RoomPicture } from "../house/Pictures";
import { Go } from "./controls";
import { Words } from "./words";

/** The same retained work opens the same read-only review from Home and Apps. */
export function KeptAppRow({ app, action }: { app: KeptApp; action: string }) {
  const note = [
    app.retainedBytes !== undefined && t("apps.retained", { size: size(app.retainedBytes) }),
    app.copies > 0 && t("apps.left", { count: app.copies, size: size(app.bytes) }),
  ].filter(Boolean).join(" ");
  return (
    <li>
      <Go to={pathOf(app.id)} className="row">
        <Words name={app.name} note={note} />
        <span className="side">{action}</span>
      </Go>
    </li>
  );
}

/** One app, all of it to press. */
export const AppRow = ({ app, asleep }: { app: App; /** Its whole computer sleeps. */ asleep?: boolean }) => (
  <li>
    <Go to={pathOf(app.id)} className="row">
      <RoomPicture app={app} />
      <Words name={app.name} note={asleep ? t("state.withComputer") : statusOf(app)} />
      {app.eligibility ? null : <i className="dot" data-state={asleep ? "asleep" : lightOf(app.state)} aria-hidden="true" />}
    </Go>
  </li>
);

/** One app with something to do at the end of the row. */
export function AppLine({ app, note, onLook, children }: { app: App; note?: string; onLook?: (looking: boolean) => void; children?: ReactNode }) {
  const { working } = useChange();
  return (
    <li className="arow" onPointerEnter={() => { onLook?.(true); }} onPointerLeave={() => { onLook?.(false); }}>
      <Go to={pathOf(app.id)} className="who">
        <RoomPicture app={app} />
        <Words name={app.name} note={working(app.id) ? t("state.working") : note ?? statusOf(app)} />
      </Go>
      {children}
    </li>
  );
}

const TABS = [["/apps", "tabs.yours"], ["/apps/more", "tabs.more"], ["/apps/parts", "tabs.parts"]] as const;

export const AppTabs = ({ at }: { at: (typeof TABS)[number][0] }) => (
  <nav className="chips" aria-label={t("tabs.label")}>
    {TABS.map(([path, label]) => <Go key={path} to={path} aria-current={path === at ? "page" : undefined}>{t(label)}</Go>)}
  </nav>
);

const meterColor = (hue: string): CSSProperties & { "--hue": string } => ({ "--hue": "var(" + hue + ")" });

/** Where the memory goes. Nothing is drawn when nobody measured. */
export function Gauge({ memory }: { memory?: Memory }) {
  if (!memory?.totalBytes) return null;
  const { totalBytes, yoursBytes, partsBytes, appsBytes, freeBytes } = memory;
  const shares = ([["memory.other", yoursBytes, "--color-yours"], ["memory.parts", partsBytes, "--color-parts"], ["memory.apps", appsBytes, "--color-apps"]] as const).filter(([, bytes]) => bytes > 0n);
  return (
    <div className="gauge">
      <div aria-hidden="true">
        {shares.map(([label, bytes, hue]) => <i key={label} style={{ width: `${(Number(bytes) / Number(totalBytes)) * 100}%`, ...meterColor(hue) }} />)}
      </div>
      <ul aria-label={t("memory.label", { total: size(totalBytes) })}>
        {shares.map(([label, bytes, hue]) => <li key={label} style={meterColor(hue)}>{t(label, { size: size(bytes) })}</li>)}
        <li>{t("memory.free", { size: size(freeBytes) })}</li>
      </ul>
    </div>
  );
}
