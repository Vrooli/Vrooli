export interface DeliveryStats {
  /** Total events received by the binding */
  eventsReceived: number;
  /** Events successfully processed (handler called) */
  eventsProcessed: number;
  /** Events dropped because no handler was set */
  eventsDroppedNoHandler: number;
  /** Events that caused handler errors */
  eventsWithErrors: number;
  /** Timestamp of last event received */
  lastEventAt: string | null;
  /** Type of last event received */
  lastEventType: string | null;
}

/**
 * Creates initial binding stats object.
 */
export function createDeliveryStats(): DeliveryStats {
  return {
    eventsReceived: 0,
    eventsProcessed: 0,
    eventsDroppedNoHandler: 0,
    eventsWithErrors: 0,
    lastEventAt: null,
    lastEventType: null,
  };
}

export interface InjectionStats {
  /** Number of injection attempts */
  attempted: number;
  /** Number of successful injections */
  successful: number;
  /** Number of failed injections */
  failed: number;
  /** Average injection time in milliseconds */
  avgInjectionTimeMs: number;
  /** ISO timestamp of last injection, or null if none */
  lastInjectionAt: string | null;
}

export function createInjectionStats(): InjectionStats {
  return {
    attempted: 0,
    successful: 0,
    failed: 0,
    avgInjectionTimeMs: 0,
    lastInjectionAt: null,
  };
}

export function recordInjection(stats: InjectionStats, success: boolean, durationMs: number): void {
  stats.attempted++;
  if (success) {
    stats.successful++;
  } else {
    stats.failed++;
  }

  // Update rolling average
  const totalAttempts = stats.successful + stats.failed;
  stats.avgInjectionTimeMs =
    (stats.avgInjectionTimeMs * (totalAttempts - 1) + durationMs) / totalAttempts;

  stats.lastInjectionAt = new Date().toISOString();
}
