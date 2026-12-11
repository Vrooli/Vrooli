/**
 * Keeps a browser preference usable when Web Storage is unavailable (for
 * example, in a restricted browser profile). The in-memory value is the
 * current-tab source of truth until the browser store accepts a write.
 */
export type PreferenceStorage = Pick<Storage, "getItem" | "setItem">;

export function createBrowserPreference(
  key: string,
  storage: () => PreferenceStorage = () => window.localStorage,
) {
  let memoryValue: string | null = null;

  return {
    read(): string | null {
      if (memoryValue !== null) return memoryValue;
      try {
        memoryValue = storage().getItem(key);
      } catch {
        // Storage is optional; callers still have their normal fallback.
      }
      return memoryValue;
    },

    write(value: string): boolean {
      memoryValue = value;
      try {
        storage().setItem(key, value);
        return true;
      } catch {
        // Keep the user's selection for this page and retry persistence on a
        // later selection after browser storage becomes available.
        return false;
      }
    },
  };
}
