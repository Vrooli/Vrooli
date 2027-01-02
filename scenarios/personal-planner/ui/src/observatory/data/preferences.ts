import { create } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  CalendarDensity, CalendarHours, CalendarLens, CalendarViewMode, FyiDisplay, InboxTab, ReviewMode, Scenery, SettingsPane as WireSettingsPane, SkyMode,
  WorkspacePreferencesSchema, WorkspaceService, type SavedCalendarView, type WorkspacePreferences,
} from "@vrooli/proto-types/personal-planner/v1/workspace/workspace_pb";

import { transport } from "../../api/client";
import type { SkyMode as LocalSkyMode } from "../sky/sun";
import {
  DEFAULT_PREFERENCES, usePreferences, type CalendarLens as LocalLens, type CalendarPrefs, type CalendarView, type FyiDisplay as LocalFyi,
  type Preferences, type SavedView, type SettingsPane,
} from "../state/preferences";
import { isConflict, isUnimplemented } from "./rpcErrors";

/**
 * View preferences belong to the workspace, so phone and desktop match. The
 * device keeps a cached copy that paints the first frame; the workspace copy
 * replaces it once read and every later change is written back by section.
 * Before the workspace answers (or while its server has no preferences
 * service) nothing is written, so a device copy never overwrites the saved one.
 */

export const preferencesKey = ["workspace", "preferences"] as const;

/** Independently replaceable parts of the document, and the fields each one owns. */
export const PREFERENCE_SECTIONS = {
  appearance: ["sky", "skyPlace", "scenery", "ambient", "calm"],
  navigation: ["railMini", "inboxTab", "inboxOneAtATime", "settingsPane"],
  calendar: ["calendar"],
  planning: ["planning"],
} as const satisfies Record<string, readonly (keyof Preferences)[]>;
export type PreferenceSection = keyof typeof PREFERENCE_SECTIONS;
const SECTIONS = Object.keys(PREFERENCE_SECTIONS) as PreferenceSection[];

/** Local word ↔ wire enum, both ways, for one vocabulary. The first pair is the default. */
type Pair<L, W> = readonly [L, W];
function vocabulary<L extends string, W extends number>(pairs: readonly [Pair<L, W>, ...Pair<L, W>[]]) {
  const [fallback] = pairs;
  return {
    wire: (local: L): W => (pairs.find(([l]) => l === local) ?? fallback)[1],
    local: (wire: W): L => (pairs.find(([, w]) => w === wire) ?? fallback)[0],
  };
}

const sky = vocabulary<LocalSkyMode, SkyMode>([["auto", SkyMode.AUTO], ["day", SkyMode.DAY], ["night", SkyMode.NIGHT]]);
const scenery = vocabulary<Preferences["scenery"], Scenery>([["full", Scenery.FULL], ["reduced", Scenery.REDUCED], ["off", Scenery.OFF]]);
const inboxTab = vocabulary<Preferences["inboxTab"], InboxTab>([["all", InboxTab.ALL], ["mine", InboxTab.MINE], ["apps", InboxTab.APPS]]);
const panes = vocabulary<SettingsPane, WireSettingsPane>([
  ["appearance", WireSettingsPane.APPEARANCE], ["hours", WireSettingsPane.HOURS], ["planning", WireSettingsPane.PLANNING],
  ["reminders", WireSettingsPane.REMINDERS], ["calendars", WireSettingsPane.CALENDARS], ["sharing", WireSettingsPane.SHARING],
  ["data", WireSettingsPane.DATA], ["about", WireSettingsPane.ABOUT],
]);
const views = vocabulary<CalendarView, CalendarViewMode>([["week", CalendarViewMode.WEEK], ["day", CalendarViewMode.DAY], ["month", CalendarViewMode.MONTH]]);
const lenses = vocabulary<LocalLens, CalendarLens>([["all", CalendarLens.EVERYTHING], ["me", CalendarLens.NEEDS_ME], ["fyi", CalendarLens.JUST_SO_I_KNOW]]);
const density = vocabulary<CalendarPrefs["density"], CalendarDensity>([["comfy", CalendarDensity.COMFORTABLE], ["compact", CalendarDensity.COMPACT]]);
const hours = vocabulary<CalendarPrefs["hours"], CalendarHours>([["yours", CalendarHours.YOURS], ["full", CalendarHours.FULL_DAY]]);
const fyi = vocabulary<LocalFyi, FyiDisplay>([["lane", FyiDisplay.LANE], ["blocks", FyiDisplay.BLOCKS], ["hidden", FyiDisplay.HIDDEN]]);

/** Built-in view ids that are spelled differently on the wire. */
const VIEW_ID_WIRE: Readonly<Record<string, string>> = { mytime: "my_time" };
const viewIdWire = (id: string) => VIEW_ID_WIRE[id] ?? id;
const viewIdLocal = (id: string) => Object.entries(VIEW_ID_WIRE).find(([, w]) => w === id)?.[0] ?? id;

const savedViewOf = (v: SavedCalendarView): SavedView => ({ id: viewIdLocal(v.id), name: v.name, lens: lenses.local(v.lens), hidden: [...v.hiddenSourceIds], fyi: fyi.local(v.fyiDisplay) });

/** The workspace document as this app's preferences. */
export function preferencesOf(doc: WorkspacePreferences): Preferences {
  const a = doc.appearance;
  const n = doc.navigation;
  const c = doc.calendar;
  const p = doc.planning;
  const d = DEFAULT_PREFERENCES;
  return {
    sky: a ? sky.local(a.skyMode) : d.sky,
    skyPlace: a?.skyPlace ? { name: a.skyPlace.name, lat: a.skyPlace.latitude, lon: a.skyPlace.longitude, source: a.skyPlace.fromDevice ? "device" : "settings" } : null,
    scenery: a ? scenery.local(a.scenery) : d.scenery,
    ambient: a ? a.ambientLife : d.ambient,
    calm: a ? a.calm : d.calm,
    railMini: n?.railCollapsed ?? null,
    inboxTab: n ? inboxTab.local(n.inboxTab) : d.inboxTab,
    inboxOneAtATime: n?.inboxOneAtATime ?? d.inboxOneAtATime,
    settingsPane: n ? panes.local(n.settingsPane) : d.settingsPane,
    calendar: c ? {
      view: views.local(c.view), lens: lenses.local(c.lens), hidden: [...c.hiddenSourceIds], density: density.local(c.density), hours: hours.local(c.hours),
      weekends: c.showWeekends, fullness: c.showFullness, fyi: fyi.local(c.fyiDisplay),
      savedView: c.activeViewId ? viewIdLocal(c.activeViewId) : null,
      views: c.savedViews.filter((v) => !v.builtIn).map(savedViewOf),
    } : d.calendar,
    planning: p ? { focusCountsDown: p.focusCountsDown, askActualOnFinish: p.askActualOnFinish } : d.planning,
  };
}

/**
 * These preferences as a workspace document. Fields this app does not show
 * (built-in views, review mode) keep their saved values.
 */
export function documentOf(prefs: Preferences, saved: WorkspacePreferences | null): WorkspacePreferences {
  const place = prefs.skyPlace;
  const builtIns = saved?.calendar?.savedViews.filter((v) => v.builtIn) ?? [];
  return create(WorkspacePreferencesSchema, {
    appearance: {
      skyMode: sky.wire(prefs.sky), scenery: scenery.wire(prefs.scenery), ambientLife: prefs.ambient, calm: prefs.calm,
      skyPlace: place ? { name: place.name, latitude: place.lat, longitude: place.lon, fromDevice: place.source === "device" } : undefined,
    },
    navigation: {
      inboxOneAtATime: prefs.inboxOneAtATime, reviewMode: saved?.navigation?.reviewMode ?? ReviewMode.CLOSE_DAY,
      railCollapsed: prefs.railMini ?? undefined, inboxTab: inboxTab.wire(prefs.inboxTab), settingsPane: panes.wire(prefs.settingsPane),
    },
    calendar: {
      view: views.wire(prefs.calendar.view), lens: lenses.wire(prefs.calendar.lens), density: density.wire(prefs.calendar.density), hours: hours.wire(prefs.calendar.hours),
      showWeekends: prefs.calendar.weekends, showFullness: prefs.calendar.fullness, fyiDisplay: fyi.wire(prefs.calendar.fyi),
      hiddenSourceIds: [...prefs.calendar.hidden], activeViewId: prefs.calendar.savedView ? viewIdWire(prefs.calendar.savedView) : "",
      savedViews: [
        ...builtIns,
        ...prefs.calendar.views.map((v) => ({ id: viewIdWire(v.id), name: v.name, lens: lenses.wire(v.lens), hiddenSourceIds: [...v.hidden], fyiDisplay: fyi.wire(v.fyi), builtIn: false })),
      ],
    },
    planning: { ...prefs.planning },
    revision: saved?.revision ?? 0n,
  });
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Sections whose fields differ between two copies. */
export function changedSections(from: Preferences, to: Preferences): PreferenceSection[] {
  return SECTIONS.filter((s) => PREFERENCE_SECTIONS[s].some((k) => !same(from[k], to[k])));
}

/** `base` with the fields of `sections` taken from `over`. */
export function withSections(base: Preferences, over: Preferences, sections: readonly PreferenceSection[]): Preferences {
  const next: Record<string, unknown> = { ...base };
  for (const s of sections) for (const k of PREFERENCE_SECTIONS[s]) next[k] = over[k];
  return next as Preferences;
}

const workspaceClient = createClient(WorkspaceService, transport);
const WRITE_DELAY_MS = 600;

async function readPreferences(): Promise<WorkspacePreferences> {
  const response = await workspaceClient.getPreferences({});
  if (!response.preferences) throw new Error("The server returned no preferences");
  return response.preferences;
}

/**
 * Keeps the preferences provider and the workspace document in step. Mount
 * once inside the query client and the signed-in session; renders nothing.
 */
export function WorkspacePreferencesSync() {
  const { prefs, hydrate } = usePreferences();
  const client = useQueryClient();
  const remote = useQuery({
    queryKey: preferencesKey,
    queryFn: readPreferences,
    // A server without the preferences service keeps this device's copy, quietly.
    retry: (count, error) => !isUnimplemented(error) && count < 2,
    staleTime: 30_000,
  });
  /** The last workspace document this device has seen, and the preferences it holds. */
  const saved = useRef<{ doc: WorkspacePreferences; prefs: Preferences } | null>(null);
  const latest = useRef(prefs);
  latest.current = prefs;
  const [settled, setSettled] = useState(0);
  /** A write that failed for a reason other than a conflict waits for the next change. */
  const failed = useRef<Preferences | null>(null);
  /** After a conflict, nothing is written until the newer copy has been read. */
  const awaitingRemote = useRef(false);

  const write = useMutation({
    scope: { id: "workspace-preferences" },
    mutationFn: async ({ next, sections, doc }: { next: Preferences; sections: PreferenceSection[]; doc: WorkspacePreferences }) => {
      const response = await workspaceClient.updatePreferences({ preferences: documentOf(next, doc), expectedRevision: doc.revision, sections });
      if (!response.preferences) throw new Error("The server returned no preferences");
      return { doc: response.preferences, sent: next, sections };
    },
    onSuccess: ({ doc, sent, sections }) => {
      const before = saved.current?.prefs ?? sent;
      saved.current = { doc, prefs: withSections(before, sent, sections) };
      client.setQueryData(preferencesKey, doc);
    },
    // Someone else saved first: read their copy; this device's pending sections go on top of it.
    onError: (error, { next }) => {
      if (!isConflict(error)) { failed.current = next; return; }
      awaitingRemote.current = true;
      void client.invalidateQueries({ queryKey: preferencesKey });
    },
    onSettled: () => setSettled((n) => n + 1),
  });

  // A newer workspace copy replaces this device's, except sections changed here and not yet saved.
  const doc = remote.data;
  useEffect(() => {
    if (!doc || (saved.current && doc.revision <= saved.current.doc.revision)) return;
    const theirs = preferencesOf(doc);
    const pending = saved.current ? changedSections(saved.current.prefs, latest.current) : [];
    saved.current = { doc, prefs: theirs };
    awaitingRemote.current = false;
    hydrate(withSections(theirs, latest.current, pending));
  }, [doc, hydrate]);

  // Local changes are written by section, a moment after the last one.
  const { mutate, isPending } = write;
  useEffect(() => {
    const base = saved.current;
    if (!base || isPending || awaitingRemote.current || failed.current === prefs) return;
    const sections = changedSections(base.prefs, prefs);
    if (!sections.length) return;
    const timer = window.setTimeout(() => mutate({ next: prefs, sections, doc: base.doc }), WRITE_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [prefs, settled, isPending, mutate]);

  return null;
}
