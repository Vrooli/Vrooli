import { useCallback, useEffect, useRef, useState } from 'react';
import { usePolling } from '../../../shared/hooks/usePolling';
import type { Alert } from '../../../types';
import { fetchServerAlerts, toAlertFeed, type AlertFeed } from '../serverAlerts';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import { extractErrorMessage } from '../../../shared/api/apiFetch';

/** The evaluator runs on the threshold-check interval (20 s by default). */
export const SERVER_ALERT_POLL_MS = 15_000;

export interface ServerAlertsState {
  alerts: Alert[];
  feed: AlertFeed;
  refresh?: () => Promise<void>;
}

const initialState: ServerAlertsState = { alerts: [], feed: { status: 'loading', ruleIssues: [] } };

/**
 * Polls the server-owned alert state. A failed read keeps the last alerts
 * on screen but marks the feed as errored, so a lost API is never rendered
 * as "no active alerts".
 */
export function useServerAlerts(enabled: boolean, subjectKey = 'local'): ServerAlertsState {
  const [state, setState] = useState<ServerAlertsState>(initialState);
  const inFlight = useRef<AbortController | null>(null);

  const load = useCallback(async () => {
    inFlight.current?.abort();
    const controller = new AbortController();
    inFlight.current = controller;
    const outcome = await settleRequestWithDeadline(controller, fetchServerAlerts);
    if (inFlight.current !== controller || outcome.status === 'aborted') return;
    if (outcome.status === 'fulfilled') {
      setState(toAlertFeed(outcome.value));
      return;
    }
    const message = extractErrorMessage(outcome.reason, 'Alert state is unavailable');
    setState(previous => ({ alerts: previous.alerts, feed: { ...previous.feed, status: 'error', error: message } }));
    throw outcome.reason;
  }, []);

  useEffect(() => {
    setState(initialState);
  }, [subjectKey]);

  useEffect(() => {
    if (!enabled) return undefined;
    void load().catch(() => undefined);
    return () => {
      inFlight.current?.abort();
      inFlight.current = null;
    };
  }, [enabled, load, subjectKey]);

  usePolling(load, SERVER_ALERT_POLL_MS, enabled, { enabled: true, maxIntervalMs: 120_000 }, subjectKey);

  const refresh = useCallback(async () => { await load().catch(() => undefined); }, [load]);
  return { ...state, refresh };
}
