// Display preferences are optional. Order references must use their own
// storage contract so a failed write can stop a submission.
export function readPreference(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function savePreference(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // Keep the in-memory choice for this visit.
  }
}
