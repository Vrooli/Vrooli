import { create } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import {
  ReminderDeliveryState as ReminderDeliveryStatePb, ReminderGroup as ReminderGroupPb, ReminderTiming as ReminderTimingPb,
  ReviewService, type ReminderSettingsView,
} from "@vrooli/proto-types/personal-planner/v1/review/review_pb";
import {
  AvailabilityExceptionSchema, AvailabilityWindowSchema, type AvailabilityWindow, type PlanningProfile,
} from "@vrooli/proto-types/personal-planner/v1/workspace/workspace_pb";

import { transport } from "../../api/client";
import { fetchAvailability, fetchPlanningProfile, replaceAvailability, updatePlanningProfile } from "../../api/workspace";
import { changedDays, dayAt, weekFromSpans, type DaySpan, type WeekHours } from "../model/hours";
import type {
  DeliveryState, ReminderCategory, ReminderChoice, ReminderGroup, ReminderSettings, RemindersView, ReminderTiming,
} from "../model/reminders";
import type { WorkKind } from "../model/items";
import type { IsoDate } from "../model/time";
import { isUnimplemented } from "./rpcErrors";
import { WORK_KINDS } from "./work";
import { refetchSharedOnMount, reviewKeys } from "./queryKeys";

/**
 * Workspace preferences: the planning profile, working hours, estimate
 * padding and reminders. ISO weekdays (Monday = 1) become the editor's
 * Monday = 0 here and nowhere else. Today and Calendar reuse the profile
 * and hours hooks; calendar connections, sharing, your data and
 * service health live in their own modules so the first page does not load
 * them.
 */

export const settingsKeys = {
  profile: ["workspace", "profile"],
  availability: ["workspace", "availability"],
  reminders: reviewKeys.reminderSettings,
  padding: ["review", "estimate-padding"],
} as const;

const reviewClient = createClient(ReviewService, transport);

/** Profile and hours share one workspace revision; a conflict refreshes both. */
function refreshWorkspace(client: QueryClient) {
  return Promise.all([
    client.invalidateQueries({ queryKey: settingsKeys.profile }),
    client.invalidateQueries({ queryKey: settingsKeys.availability }),
  ]);
}

// ---------------------------------------------------------------- profile

export type WeekStart = "monday" | "sunday";
export type PlanningSettings = { timezone: string; weekStart: WeekStart; bufferMinutes: number; focusMinutes: number; revision: bigint };

function planningOf(p: PlanningProfile): PlanningSettings {
  return { timezone: p.timezone, weekStart: p.weekStart === "sunday" ? "sunday" : "monday", bufferMinutes: p.reserveMinutes, focusMinutes: p.focusSessionMinutes, revision: p.revision };
}

export function useWorkspaceProfile() {
  return useQuery({ queryKey: settingsKeys.profile, queryFn: fetchPlanningProfile, select: planningOf, refetchOnMount: refetchSharedOnMount });
}

/**
 * A personal planner should follow the device it is opened on. Until the owner
 * has ever saved the profile (revision 1) and while it still carries the
 * server's unset "UTC", adopt the browser's zone once. After that the owner's
 * explicit choice (Settings > Planning) always wins.
 */
export function useAdoptDeviceTimezone() {
  const { data } = useWorkspaceProfile();
  const update = useUpdatePlanning();
  const { mutate, isPending } = update;
  useEffect(() => {
    if (!data || isPending) return;
    const device = browserZone();
    if (data.revision === 1n && data.timezone === "UTC" && device !== "UTC") mutate({ timezone: device });
  }, [data, isPending, mutate]);
}

/** The device's IANA zone, or "UTC" when the browser will not say. */
function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

export function useUpdatePlanning() {
  const client = useQueryClient();
  return useMutation({
    scope: { id: "workspace-profile" },
    mutationFn: async (patch: Partial<PlanningSettings>) => {
      const current = client.getQueryData<PlanningProfile>(settingsKeys.profile) ?? await fetchPlanningProfile();
      const next = { ...planningOf(current), ...patch };
      return updatePlanningProfile(current, {
        timezone: next.timezone, weekStart: next.weekStart, dailyCapacityMinutes: current.dailyCapacityMinutes,
        reserveMinutes: next.bufferMinutes, focusSessionMinutes: next.focusMinutes,
      });
    },
    onSuccess: (profile) => client.setQueryData(settingsKeys.profile, profile),
    onError: () => refreshWorkspace(client),
  });
}

// ---------------------------------------------------------------- hours

export type TimeOffKind = "protected" | "extra";
export type TimeOff = { id: string; date: IsoDate; start: number; end: number; kind: TimeOffKind; reason: string };
export type WorkingHours = { week: WeekHours; timeOff: TimeOff[] };
type Availability = Awaited<ReturnType<typeof fetchAvailability>>;

/** Windows bounded by dates belong to a season; the weekly editor leaves them alone. */
const isWeekly = (w: AvailabilityWindow) => !w.effectiveStartDate && !w.effectiveEndDate;
const dayOf = (isoWeekday: number) => isoWeekday - 1;
const isoWeekdayOf = (day: number) => day + 1;

function spansOf(a: Availability): DaySpan[] {
  return a.windows.filter(isWeekly).map((w) => ({ day: dayOf(w.weekday), start: w.startMinute, end: w.endMinute }));
}

function workingHoursOf(a: Availability): WorkingHours {
  return {
    week: weekFromSpans(spansOf(a)),
    timeOff: a.exceptions
      .map((e) => ({ id: e.id, date: e.date, start: e.startMinute, end: e.endMinute, kind: e.kind === "extra" ? "extra" as const : "protected" as const, reason: e.reason }))
      .sort((x, y) => x.date.localeCompare(y.date) || x.start - y.start),
  };
}

export function useWorkingHours() {
  return useQuery({ queryKey: settingsKeys.availability, queryFn: fetchAvailability, select: workingHoursOf });
}

function defaultTimeZone(client: QueryClient): string {
  const profile = client.getQueryData<PlanningProfile>(settingsKeys.profile);
  if (profile?.timezone) return profile.timezone;
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/**
 * Windows for a new week. Days the editor did not change keep their stored
 * windows (ids, revisions, split spans); a changed day becomes one window.
 */
export function windowsFor(current: Availability, week: WeekHours, timezone: string): AvailabilityWindow[] {
  const changed = new Set(changedDays(weekFromSpans(spansOf(current), week), week));
  const kept = current.windows.filter((w) => !isWeekly(w) || !changed.has(dayOf(w.weekday)));
  const added = [...changed].flatMap((day) => {
    const h = dayAt(week, day);
    if (!h.on) return [];
    const zone = current.windows.find((w) => isWeekly(w) && dayOf(w.weekday) === day)?.timezone || timezone;
    return [create(AvailabilityWindowSchema, { weekday: isoWeekdayOf(day), startMinute: h.start, endMinute: h.end, timezone: zone })];
  });
  return [...kept, ...added].sort((a, b) => a.weekday - b.weekday || a.startMinute - b.startMinute);
}

function useReplaceAvailability<V>(build: (current: Availability, input: V, timezone: string) => Pick<Availability, "windows" | "exceptions">) {
  const client = useQueryClient();
  return useMutation({
    // Saves run one at a time so each carries the revision the last one returned.
    scope: { id: "workspace-availability" },
    mutationFn: async (input: V) => {
      const current = client.getQueryData<Availability>(settingsKeys.availability) ?? await fetchAvailability();
      const next = build(current, input, defaultTimeZone(client));
      return replaceAvailability({ ...next, expectedRevision: current.revision });
    },
    onSuccess: (saved) => {
      client.setQueryData(settingsKeys.availability, saved);
      // The profile's derived capacity follows the hours.
      void client.invalidateQueries({ queryKey: settingsKeys.profile });
    },
    onError: () => refreshWorkspace(client),
  });
}

export function useSaveWeek() {
  return useReplaceAvailability<WeekHours>((current, week, zone) => ({ windows: windowsFor(current, week, zone), exceptions: current.exceptions }));
}

export type TimeOffChange = { add: Omit<TimeOff, "id"> } | { remove: string };

export function useChangeTimeOff() {
  return useReplaceAvailability<TimeOffChange>((current, change) => ({
    windows: current.windows,
    exceptions: "add" in change
      ? [...current.exceptions, create(AvailabilityExceptionSchema, { date: change.add.date, startMinute: change.add.start, endMinute: change.add.end, kind: change.add.kind, reason: change.add.reason })]
      : current.exceptions.filter((e) => e.id !== change.remove),
  }));
}

// ---------------------------------------------------------------- estimate padding

/** One kind of work's padding: whether it is on and the history-derived multiplier, when there is enough history. */
export type KindPadding = { kind: WorkKind; enabled: boolean; multiplier: number | null };
/** "Pad estimates using my history": on while any kind is padded. Capture reads the same server setting. */
export type Padding = { on: boolean; kinds: KindPadding[]; revision: bigint };

const isWorkKind = (k: string): k is WorkKind => (WORK_KINDS as readonly string[]).includes(k);

async function readPadding(): Promise<Padding> {
  const { padding } = await reviewClient.getEstimatePadding({});
  const kinds = (padding?.kinds ?? []).flatMap((k): KindPadding[] => isWorkKind(k.kind)
    ? [{ kind: k.kind, enabled: k.enabled, multiplier: k.enoughEvidence && k.multiplierBasisPoints > 0n ? Number(k.multiplierBasisPoints) / 10_000 : null }]
    : []);
  return { on: kinds.some((k) => k.enabled), kinds, revision: padding?.revision ?? 0n };
}

export function useEstimatePaddingSetting() {
  return useQuery({ queryKey: settingsKeys.padding, queryFn: readPadding, retry: (count, error) => !isUnimplemented(error) && count < 2 });
}

/** Turns padding on or off for every kind of work at once, against the saved revision. */
export function useSetEstimatePadding() {
  const client = useQueryClient();
  return useMutation({
    scope: { id: "estimate-padding" },
    mutationFn: async (on: boolean) => {
      const current = client.getQueryData<Padding>(settingsKeys.padding) ?? await readPadding();
      await reviewClient.setEstimatePadding({ choices: WORK_KINDS.map((kind) => ({ kind, enabled: on })), expectedRevision: current.revision });
      return readPadding();
    },
    onMutate: async (on) => {
      await client.cancelQueries({ queryKey: settingsKeys.padding });
      client.setQueryData<Padding>(settingsKeys.padding, (p) => p && { ...p, on, kinds: p.kinds.map((k) => ({ ...k, enabled: on })) });
    },
    onSuccess: (saved) => client.setQueryData(settingsKeys.padding, saved),
    onError: () => client.invalidateQueries({ queryKey: settingsKeys.padding }),
    // Capture's padded estimates and Review's offer read the same setting.
    onSettled: () => client.invalidateQueries({ predicate: (q) => (q.queryKey[0] === "review" && q.queryKey[1] !== "estimate-padding") || (q.queryKey[0] === "work" && q.queryKey[1] === "padding") }),
  });
}

// ---------------------------------------------------------------- reminders

const GROUP_OF: Record<ReminderGroupPb, ReminderGroup | undefined> = {
  [ReminderGroupPb.UNSPECIFIED]: undefined, [ReminderGroupPb.CALENDAR]: "calendar", [ReminderGroupPb.WORK]: "work",
  [ReminderGroupPb.APPS]: "apps", [ReminderGroupPb.GOALS]: "goals", [ReminderGroupPb.REVIEWS]: "reviews",
  [ReminderGroupPb.FOCUS]: "focus", [ReminderGroupPb.MACHINE]: "machine",
};
const TIMING_OF: Record<ReminderTimingPb, ReminderTiming | undefined> = {
  [ReminderTimingPb.UNSPECIFIED]: undefined, [ReminderTimingPb.EVENT]: "event", [ReminderTimingPb.LEAD]: "lead",
  [ReminderTimingPb.DAY]: "day", [ReminderTimingPb.DAILY]: "daily", [ReminderTimingPb.WEEKLY]: "weekly",
};
const DELIVERY_OF: Record<ReminderDeliveryStatePb, DeliveryState> = {
  [ReminderDeliveryStatePb.UNSPECIFIED]: "notConfigured", [ReminderDeliveryStatePb.READY]: "ready",
  [ReminderDeliveryStatePb.FAILING]: "failing", [ReminderDeliveryStatePb.SENDER_NOT_AUTHORIZED]: "senderNotAuthorized",
  [ReminderDeliveryStatePb.NOT_CONFIGURED]: "notConfigured", [ReminderDeliveryStatePb.NOT_LINKED]: "notLinked",
  [ReminderDeliveryStatePb.AUTHORITY_UNAVAILABLE]: "authorityUnavailable",
};

/** The wire's ISO weekday (Monday = 1) becomes Monday = 0 here and only here. */
function remindersOf(view: ReminderSettingsView): RemindersView {
  const s = view.settings;
  const categories: ReminderCategory[] = [];
  for (const c of view.categories) {
    const group = GROUP_OF[c.group];
    const timing = TIMING_OF[c.timing];
    if (group && timing) categories.push({ key: c.key, group, timing, name: c.displayName, summary: c.description, workingHours: c.workingHours, leadChoices: [...c.leadChoices] });
  }
  const choices: Record<string, ReminderChoice> = {};
  for (const c of s?.choices ?? []) {
    choices[c.category] = { on: c.on, phone: c.phone, leadMinutes: c.leadMinutes, minute: c.minute, weekday: c.weekday ? c.weekday - 1 : 0 };
  }
  const accepted = view.delivery?.lastAcceptedAt ? new Date(view.delivery.lastAcceptedAt) : undefined;
  return {
    settings: { enabled: s?.enabled ?? true, quietStartMinute: s?.quietStartMinute ?? 0, quietEndMinute: s?.quietEndMinute ?? 0, choices, mutedApps: [...(s?.mutedAppIds ?? [])] },
    categories,
    apps: view.apps.map((a) => ({ id: a.appId, name: a.displayName, on: a.on })),
    delivery: { state: DELIVERY_OF[view.delivery?.state ?? ReminderDeliveryStatePb.UNSPECIFIED], lastAcceptedAt: accepted && !Number.isNaN(accepted.getTime()) ? accepted : undefined, phoneAllowed: view.delivery?.phoneAllowed ?? false },
    revision: view.revision,
  };
}

function wireSettings(settings: ReminderSettings, categories: readonly ReminderCategory[]) {
  return {
    enabled: settings.enabled, quietStartMinute: settings.quietStartMinute, quietEndMinute: settings.quietEndMinute, mutedAppIds: settings.mutedApps,
    choices: categories.flatMap(({ key, timing }) => {
      const c = settings.choices[key];
      if (!c) return [];
      return [{
        category: key, on: c.on, phone: c.phone,
        leadMinutes: timing === "lead" ? c.leadMinutes : 0,
        minute: timing === "daily" || timing === "weekly" ? c.minute : 0,
        weekday: timing === "weekly" ? c.weekday + 1 : 0,
      }];
    }),
  };
}

async function readReminders(): Promise<RemindersView> {
  const { view } = await reviewClient.getReminderSettings({});
  if (!view) throw new Error("The server returned no reminder settings");
  return remindersOf(view);
}

export function useReminders() {
  return useQuery({ queryKey: settingsKeys.reminders, queryFn: readReminders });
}

/** Saves the whole settings at the cached revision; a refusal reloads the server's copy. */
export function useSaveReminders() {
  const client = useQueryClient();
  return useMutation({
    scope: { id: "reminder-settings" },
    mutationFn: async (edit: (settings: ReminderSettings) => ReminderSettings) => {
      const current = client.getQueryData<RemindersView>(settingsKeys.reminders) ?? await readReminders();
      const { view } = await reviewClient.setReminderSettings({ settings: wireSettings(edit(current.settings), current.categories), expectedRevision: current.revision });
      if (!view) throw new Error("The server returned no reminder settings");
      return remindersOf(view);
    },
    onSuccess: (saved) => client.setQueryData(settingsKeys.reminders, saved),
    onError: () => client.invalidateQueries({ queryKey: settingsKeys.reminders }),
  });
}
