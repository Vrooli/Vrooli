import type { Route } from "../api/routes";
import type { Exposure, Lease } from "../api/exposure";
export interface RemoteApp {
  id: string;
  name: string;
  localPort?: number;
  category?: string;
  icon: string;
  route?: Route;
  exposure?: Exposure;
  lease?: Lease;
  active: boolean;
}
export const paths = {
  Overview: "",
  "Your apps": "apps",
  Devices: "devices",
  Activity: "activity",
  Connections: "connections",
  Diagnostics: "diagnostics",
  Settings: "settings",
};
export type Page = keyof typeof paths;
export type Action =
  "begin" | "manage" | "handoff" | "end" | "endAll" | "local";
export interface SharedProps {
  apps: RemoteApp[];
  go: (page: Page) => void;
  refresh: () => Promise<void>;
  start: (action: Action, app?: RemoteApp) => void;
  add: () => void;
}
export interface FlowProps extends SharedProps {
  action: Action;
  app?: RemoteApp;
  close: () => void;
}
export interface OperationsProps extends SharedProps {
  /** A failed or pending inventory must never be presented as zero active links. */
  inventoryNotice: string | null;
  page: Page;
}
