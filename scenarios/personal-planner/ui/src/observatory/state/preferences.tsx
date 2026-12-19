import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import type { SkyMode, SkyPlace } from "../sky/sun";

/**
 * View preferences: how Planner looks and which calendar view you last used.
 * They belong to the workspace, so phone and desktop match.
 */
export type CalendarView = "day" | "week" | "month";
export type CalendarLens = "all" | "me" | "fyi";
export type FyiDisplay = "lane" | "blocks" | "hidden";

export type SavedView = { id: string; name: string; lens: CalendarLens; hidden: string[]; fyi: FyiDisplay };

export type CalendarPrefs = {
  view: CalendarView;
  lens: CalendarLens;
  hidden: string[];
  density: "compact" | "comfy";
  hours: "yours" | "full";
  weekends: boolean;
  fullness: boolean;
  fyi: FyiDisplay;
  savedView: string | null;
  views: SavedView[];
};

/** Settings panes, in list order. The last one opened is remembered. */
export const SETTINGS_PANES = ["appearance", "hours", "planning", "reminders", "calendars", "sharing", "data", "about"] as const;
export type SettingsPane = (typeof SETTINGS_PANES)[number];

/** How focus and estimates behave (Settings · Planning). */
/** Estimate padding is not here: it lives on the server (ReviewService estimate padding), where capture reads it. */
export type PlanningPrefs = { focusCountsDown: boolean; askActualOnFinish: boolean };

export type Preferences = {
  sky: SkyMode;
  skyPlace: SkyPlace | null;
  calm: boolean;
  scenery: "full" | "reduced" | "off";
  ambient: boolean;
  /** null: collapse automatically below 1100 px. */
  railMini: boolean | null;
  inboxTab: "all" | "mine" | "apps";
  /** The Inbox opens as the one-at-a-time card stack. */
  inboxOneAtATime: boolean;
  settingsPane: SettingsPane;
  calendar: CalendarPrefs;
  planning: PlanningPrefs;
};

/**
 * The workspace's built-in views, as the server defines them (it always keeps
 * them). Their names are the UI's own words, keyed by id.
 */
export const BUILT_IN_VIEWS: readonly SavedView[] = [
  { id: "everything", name: "", lens: "all", hidden: [], fyi: "lane" },
  { id: "mytime", name: "", lens: "me", hidden: [], fyi: "hidden" },
  { id: "just_so_i_know", name: "", lens: "fyi", hidden: [], fyi: "blocks" },
];

export const DEFAULT_CALENDAR: CalendarPrefs = {
  view: "week", lens: "all", hidden: [], density: "comfy", hours: "yours", weekends: true, fullness: true, fyi: "lane", savedView: "everything", views: [],
};

export const DEFAULT_PLANNING: PlanningPrefs = { focusCountsDown: true, askActualOnFinish: true };

export const DEFAULT_PREFERENCES: Preferences = {
  sky: "auto", skyPlace: null, calm: false, scenery: "full", ambient: true, railMini: null, inboxTab: "all", inboxOneAtATime: false, settingsPane: "appearance", calendar: DEFAULT_CALENDAR, planning: DEFAULT_PLANNING,
};

export type PreferencesStore = { load: () => Partial<Preferences> | null; save: (p: Preferences) => void };

type PreferencesValue = {
  prefs: Preferences;
  update: (patch: Partial<Preferences>) => void;
  updateCalendar: (patch: Partial<CalendarPrefs>) => void;
  /** Replaces every preference with the workspace's saved copy; the device cache follows. */
  hydrate: (saved: Partial<Preferences>) => void;
};
const PreferencesContext = createContext<PreferencesValue | null>(null);

function merge(saved: Partial<Preferences> | null): Preferences {
  if (!saved) return DEFAULT_PREFERENCES;
  return { ...DEFAULT_PREFERENCES, ...saved, calendar: { ...DEFAULT_CALENDAR, ...saved.calendar }, planning: { ...DEFAULT_PLANNING, ...saved.planning } };
}

export function PreferencesProvider({ store, children }: { store: PreferencesStore; children: ReactNode }) {
  const [prefs, setPrefs] = useState<Preferences>(() => merge(store.load()));
  const update = useCallback((patch: Partial<Preferences>) => {
    setPrefs((p) => {
      const next = { ...p, ...patch };
      store.save(next);
      return next;
    });
  }, [store]);
  const updateCalendar = useCallback((patch: Partial<CalendarPrefs>) => {
    setPrefs((p) => {
      const next = { ...p, calendar: { ...p.calendar, ...patch } };
      store.save(next);
      return next;
    });
  }, [store]);
  const hydrate = useCallback((saved: Partial<Preferences>) => {
    const next = merge(saved);
    store.save(next);
    setPrefs(next);
  }, [store]);
  const value = useMemo(() => ({ prefs, update, updateCalendar, hydrate }), [prefs, update, updateCalendar, hydrate]);
  return <PreferencesContext.Provider value={value}>{children}</PreferencesContext.Provider>;
}

export function usePreferences(): PreferencesValue {
  const value = useContext(PreferencesContext);
  if (!value) throw new Error("usePreferences must be used inside PreferencesProvider");
  return value;
}
