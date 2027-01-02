const key = "pher-walkthrough-v1";
export function needsWalkthrough() {
  try {
    return localStorage.getItem(key) !== "done";
  } catch {
    return true;
  }
}
export function dismissWalkthrough() {
  try {
    localStorage.setItem(key, "done");
  } catch {
    /* The app still remembers dismissal for this visit. */
  }
}
