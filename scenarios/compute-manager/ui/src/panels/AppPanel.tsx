import type { PanelRequest } from "@vrooli/compute-ui";
import { lazy } from "react";

const AccountPanel = lazy(() => import("./AccountPanel"));
const WatcherPanel = lazy(() => import("./WatcherPanel"));
const RenamePanel = lazy(() => import("./RenamePanel"));
const AskPanel = lazy(() => import("./AskPanel"));

type Request = Extract<PanelRequest, { kind: "app" }>;

/** The panels only this app has. */
export function AppPanel({ panel }: { panel: Request }) {
  switch (panel.name) {
    case "account": return <AccountPanel startAt={panel.id ?? ""} asked={panel.option} />;
    case "watcher": return <WatcherPanel />;
    case "rename": return <RenamePanel computerId={panel.id ?? ""} />;
    case "ask": return <AskPanel operationId={panel.id ?? ""} />;
    default: return null;
  }
}
