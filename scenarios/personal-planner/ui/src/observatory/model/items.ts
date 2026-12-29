import type { IsoDate } from "./time";

/**
 * View models shared by every page. Data adapters build these from the API;
 * components render only these, never protos.
 */

/** A calendar or app source, with its user-chosen colour and kind. */
export type SourceRef = {
  id: string;
  name: string;
  /** CSS colour value, e.g. `var(--src-work)`. */
  color: string;
  kind: "me" | "fyi";
};

export type WorkKind = "deep" | "admin" | "errand" | "other";

/** One piece of work as a row anywhere (Today, Inbox tray, Calendar tray, goal detail). */
export type WorkRow = {
  id: string;
  title: string;
  done: boolean;
  estimateMinutes: number;
  /** Scheduled day, if any. */
  date?: IsoDate;
  /** Start minute on that day; undefined = any time that day. */
  start?: number;
  /** For slipped work: the day it was planned for. */
  slippedFrom?: IsoDate;
  /** For slipped work that was moved: where its work now sits, if known. */
  slippedTo?: { date: IsoDate; start?: number };
  /** Where it came from when not captured in Planner, plus the app's own line ("SEO: vrooli.com"). */
  source?: SourceRef;
  sourceLine?: string;
  goal?: { id: string; title: string };
  promiseTo?: string;
  due?: IsoDate;
  kind?: WorkKind;
  readOnly?: boolean;
  allocationId?: string;
};
