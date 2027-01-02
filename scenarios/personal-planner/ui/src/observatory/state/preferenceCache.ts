import type { Preferences, PreferencesStore } from "./preferences";

const KEY = "planner.preferences.v1";

/**
 * This device's copy of the workspace preferences. It paints the right sky
 * before the workspace answers; the workspace document stays the source of
 * truth and overwrites it on load.
 */
export const preferenceCache: PreferencesStore = {
  load() {
    try {
      const raw = window.localStorage.getItem(KEY);
      return raw ? (JSON.parse(raw) as Partial<Preferences>) : null;
    } catch {
      return null;
    }
  },
  save(p) {
    try {
      window.localStorage.setItem(KEY, JSON.stringify(p));
    } catch {
      // Private windows and blocked storage: the workspace copy still persists.
    }
  },
};
