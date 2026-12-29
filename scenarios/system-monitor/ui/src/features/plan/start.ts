import type { ComputeClients, PanelRequest } from '@vrooli/compute-ui';
import { announced } from '../../shared/signIn/gate';

/** What the page is given to begin with. */
export interface Start {
  clients: ComputeClients;
  /** Set for an invented world, which has its own time and place. */
  clock?: () => Date;
  timeZone?: string;
  /** Panels already open. */
  panels?: readonly PanelRequest[];
}

let chosen: Start | undefined;

/** Gives the page other services than the real ones. Call it before the app is drawn. */
export function startWith(start: Start | undefined): void {
  chosen = start && { ...start, clients: { ...start.clients, door: announced(start.clients.door) } };
}

export const chosenStart = (): Start | undefined => chosen;
