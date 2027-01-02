/**
 * Shared color mapping utilities for the system-monitor UI.
 *
 * Extracted from metricHelpers, expansion components, and InfrastructureMonitor
 * to eliminate duplicated ternary chains.
 */

/** Map an explicitly recognized risk level; unknown evidence stays neutral. */
export const getRiskLevelColor = (level?: string): string => {
  switch (level) {
    case 'high':
      return 'var(--color-danger-foreground)';
    case 'medium':
      return 'var(--color-warning-foreground)';
    case 'low':
      return 'var(--color-success-foreground)';
    default:
      return 'var(--color-text-muted)';
  }
};

/** Unknown health stays neutral; only an explicit false is an error. */
export const getHealthColor = (healthy?: boolean): string => {
  if (healthy === true) return 'var(--color-success)';
  if (healthy === false) return 'var(--color-danger)';
  return 'var(--color-text-muted)';
};

/** Map a recognized status string; unrecognized values never imply health. */
export const getStatusColor = (status: string): string => {
  switch (status) {
    case 'critical':
    case 'high':
    case 'unhealthy':
    case 'error':
      return 'var(--color-danger)';
    case 'medium':
    case 'degraded':
    case 'warning':
      return 'var(--color-warning)';
    case 'low':
    case 'healthy':
      return 'var(--color-success)';
    default:
      return 'var(--color-text-muted)';
  }
};
