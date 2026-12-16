// Recording grants use a same-origin cookie scoped to this exact path.
export function buildRecordingWebSocketUrl(sessionId: string): string {
  if (typeof window === 'undefined') return '';
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${protocol}//${window.location.host}/ws/sessions/${encodeURIComponent(sessionId)}`;
}
