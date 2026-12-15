export interface IncidentLogRange {
  seconds: number;
  since: string;
  until: string;
}

export function incidentInterval(eventAt: string | null, seconds: number) {
  const at = eventAt ? Date.parse(eventAt) : Number.NaN;
  const half = Math.max(1, seconds) * 500;
  return Number.isFinite(at) ? { start: at - half, end: at + half, alertAt: at } : undefined;
}

/** Adds the selected dashboard event's time neighborhood to a Logs deep link. */
export function incidentLogsSearch(search: string, eventAt: string | null, range: IncidentLogRange): string {
  const params = new URLSearchParams(search);
  const interval = incidentInterval(eventAt, range.seconds);
  if (interval) {
    params.set('since', new Date(interval.start).toISOString());
    params.set('until', new Date(interval.end).toISOString());
  } else {
    params.set('since', range.since);
    params.set('until', range.until);
  }
  const query = params.toString();
  return query ? `?${query}` : '';
}
