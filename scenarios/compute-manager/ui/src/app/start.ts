import type { ComputeClients, PanelRequest } from "@vrooli/compute-ui";

/** What the app is given to begin with. */
export interface Start {
  clients: ComputeClients;
  /** Set for an invented world, which has its own time and place. */
  clock?: () => Date;
  timeZone?: string;
  panels?: readonly PanelRequest[];
}
