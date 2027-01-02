// Picks the run ID out of a browser-run deep link. It lives apart from the
// review component so the component module exports only components, which the
// fast-refresh lint rule requires.
export function browserRunId(search: string) {
  const ids = new URLSearchParams(search).getAll("browserRun");
  return ids.length === 1 && ids[0] && /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(ids[0]) ? ids[0].toLowerCase() : "";
}
