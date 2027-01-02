import { createContext, useContext } from 'react';
import type { ComputeClients } from './clients.js';
import type { Session } from './door.js';
import type { Format } from './format.js';
import type { Words } from './words/index.js';

/** Somewhere outside a panel. The app decides what each one is: a route or another app. */
export type Place =
  | { to: 'home' | 'more' | 'costs' | 'accounts' }
  | { to: 'computer'; id: string }
  /** Connect a provider, or change what may be done there. */
  | { to: 'account'; providerId: string; permission: 'look' | 'rent' }
  /** Choose what keeps watch over the rentals. */
  | { to: 'watcher' }
  /** Answer an agent that wants to spend. */
  | { to: 'ask'; operationId: string }
  | { to: 'url'; href: string };

/** Something to see, something to change, or money to spend. */
export type SignInReason = 'see' | 'change' | 'spend';

export type PanelRequest =
  | {
    kind: 'plan';
    /** Prefer this computer. */
    computerId?: string;
    /** Find a computer for this task, or move it. */
    taskId?: string;
    /** Its computer is going, so another one is chosen first. */
    away?: boolean;
    /** Ask for the next size up, because it ran out. */
    bigger?: boolean;
    kindId?: string;
    needs?: { cores: number; memoryGb: number; graphicsGb: number; minutes: number };
    /** Start with a rented one chosen. */
    rent?: boolean;
    /** Start with this offer chosen. */
    offerId?: string;
  }
  /** With startAt, opens on that new time, to be agreed to. */
  /** With goOn, asks whether a task that rents each time goes on next month. */
  | { kind: 'task'; id: string; startAt?: Date; goOn?: boolean }
  | { kind: 'end'; computerId: string; park?: boolean }
  | { kind: 'receipt'; rentalId: string }
  | { kind: 'rescue'; computerId: string }
  | { kind: 'stuck'; computerId: string }
  | { kind: 'peek'; computerId: string }
  | { kind: 'connect' }
  | { kind: 'activity' }
  /** Proves it's the owner. What for decides the words, and it is for spending when left out. */
  | { kind: 'sign-in'; reason?: SignInReason }
  /** A panel only this app has. */
  | { kind: 'app'; name: string; id?: string; option?: string };

export interface ToastUndo {
  undo: () => Promise<unknown>;
}

export interface Compute {
  clients: ComputeClients;
  f: Format;
  w: Words;
  /** Who is asking, once something needed to know. */
  session: Session | undefined;
  /** Now, to the nearest third of a minute. */
  now: Date;
  /** Now, exactly. */
  clock: () => Date;
  go: (place: Place) => void;
  /** Shows one panel in place of any other. */
  open: (panel: PanelRequest) => void;
  /** Shows a panel over the current one, which keeps what was typed in it. */
  openOver: (panel: PanelRequest) => void;
  /** Closes the top panel. */
  close: () => void;
  closeAll: () => void;
  say: (text: string, undo?: ToastUndo) => void;
}

export const ComputeContext = createContext<Compute | null>(null);

export function useCompute(): Compute {
  const value = useContext(ComputeContext);
  if (!value) throw new Error('useCompute needs a ComputeProvider above it.');
  return value;
}
