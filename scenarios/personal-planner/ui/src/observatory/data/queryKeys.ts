import type { QueryKey } from "@tanstack/react-query";
import type { IsoDate } from "../model/time";
import type { WhatIfChange } from "./calendar";

/**
 * Query keys that code outside their own area names (the day rollover, tests,
 * cross-area refreshes). They live apart from the hooks so naming a cache entry
 * does not load that area's clients and protos with it.
 */

export const calendarKeys = {
  root: ["calendar"] as const,
  feed: (from: IsoDate, through: IsoDate) => ["calendar", "feed", from, through] as const,
  feedAll: ["calendar", "feed"] as const,
  capacity: (from: IsoDate, through: IsoDate) => ["calendar", "capacity", from, through] as const,
  capacityAll: ["calendar", "capacity"] as const,
  slots: (workItemId: string, sessions: number) => ["calendar", "slots", workItemId, sessions] as const,
  routines: ["calendar", "routines"] as const,
  whatIf: (change: WhatIfChange | null) => ["calendar", "what-if", change] as const,
  promises: ["calendar", "what-if", "promises"] as const,
  activity: (id: string) => ["calendar", "activity", id] as const,
  nutrition: (key: string) => ["calendar", "nutrition", key] as const,
};

export const goalKeys = {
  root: ["goals"] as const,
  overview: ["goals", "overview"] as const,
  outlook: (id: string, pace: number | null) => ["goals", "outlook", id, pace] as const,
  promises: ["goals", "promises"] as const,
};

export const inboxKeys = {
  root: ["inbox"] as const,
  count: ["inbox", "count"] as const,
  list: (view: "inbox" | "someday") => ["inbox", "list", view] as const,
};

export const reviewKeys = {
  root: ["review"] as const,
  week: (start: IsoDate) => ["review", "week", start] as const,
  estimates: ["review", "estimates"] as const,
  capacity: (from: IsoDate, to: IsoDate) => ["review", "capacity", from, to] as const,
  priorities: (week: IsoDate) => ["review", "priorities", week] as const,
  focusToday: (date: IsoDate) => ["review", "focus", date] as const,
};

export const workKeys = {
  root: ["work"] as const,
  active: ["work", "active"] as const,
  finished: ["work", "finished"] as const,
  detail: (id: string) => ["work", "detail", id] as const,
  history: (id: string) => ["work", "history", id] as const,
  rules: (id: string) => ["work", "rules", id] as const,
  promises: ["work", "promises"] as const,
  padding: ["work", "padding"] as const,
};

export const captureKeys = {
  root: ["observatory", "capture"] as const,
};

/**
 * Reads whose answer depends on which day it is in the workspace zone. The
 * server works out "today" when it answers, so a reply cached before local
 * midnight is wrong after it even when its own key names no date. Add a
 * prefix here when a new read is day-scoped; nothing else needs to change.
 */
export const DAY_SCOPED_KEYS: readonly QueryKey[] = [
  calendarKeys.feedAll, // Today's blocks, slipped work, the calendar's today
  calendarKeys.capacityAll, // free time, over-by, safe spare
  inboxKeys.root, // snoozed items return, the badge count
  workKeys.root, // due and reserved dates turn overdue or slipped
  goalKeys.root, // outlooks are "as of" today
  reviewKeys.root, // past/today/future days, close-the-day, this week
  captureKeys.root, // "fits today" in the capture palette
];
