import { useState, useCallback } from 'react';
import { AlertCircle, XCircle, CheckCircle, AlertTriangle, X, RefreshCw } from 'lucide-react';
import { Button } from './button';
import { cn } from '../lib/utils';

/**
 * Alert severity levels for styling and icon selection.
 * [REQ:FAILURE-TOPOGRAPHY] Graceful degradation with clear user feedback
 */
export type AlertSeverity = 'error' | 'warning' | 'success' | 'info';

interface InlineAlertProps {
  /** The message to display */
  message: string;
  /** Severity level - affects styling and icon */
  severity?: AlertSeverity;
  /** Optional title for the alert */
  title?: string;
  /** Whether the alert can be dismissed */
  dismissible?: boolean;
  /** Callback when dismissed */
  onDismiss?: () => void;
  /** If true, shows a retry button */
  retryable?: boolean;
  /** Callback when retry is clicked */
  onRetry?: () => void | Promise<void>;
  /** Extra class names */
  className?: string;
  /** Test ID for automation */
  'data-testid'?: string;
}

const severityConfig: Record<
  AlertSeverity,
  { icon: typeof AlertCircle; bg: string; border: string; text: string; iconColor: string }
> = {
  error: {
    icon: XCircle,
    bg: 'bg-app-danger/10',
    border: 'border-app-danger/20',
    text: 'text-app-danger',
    iconColor: 'text-app-danger',
  },
  warning: {
    icon: AlertTriangle,
    bg: 'bg-app-warning/10',
    border: 'border-app-warning/20',
    text: 'text-app-warning',
    iconColor: 'text-app-warning',
  },
  success: {
    icon: CheckCircle,
    bg: 'bg-app-success/10',
    border: 'border-app-success/20',
    text: 'text-app-success',
    iconColor: 'text-app-success',
  },
  info: {
    icon: AlertCircle,
    bg: 'bg-app-primary/10',
    border: 'border-app-primary/20',
    text: 'text-app-primary',
    iconColor: 'text-app-primary',
  },
};

/**
 * InlineAlert - A dismissible inline alert component for displaying errors, warnings, and info.
 * Displays inline feedback and optional retry capability instead of native alerts.
 *
 * [REQ:FAILURE-TOPOGRAPHY] Graceful degradation pattern
 */
export function InlineAlert({
  message,
  severity = 'error',
  title,
  dismissible = true,
  onDismiss,
  retryable = false,
  onRetry,
  className,
  'data-testid': testId,
}: InlineAlertProps) {
  const [retrying, setRetrying] = useState(false);
  const config = severityConfig[severity];
  const Icon = config.icon;

  const handleRetry = useCallback(async () => {
    if (!onRetry || retrying) return;
    setRetrying(true);
    try {
      await onRetry();
    } finally {
      setRetrying(false);
    }
  }, [onRetry, retrying]);

  return (
    <div
      role="alert"
      aria-live="polite"
      className={cn(
        'rounded-xl border px-4 py-3 flex items-start gap-3',
        config.bg,
        config.border,
        className
      )}
      data-testid={testId}
    >
      <Icon className={cn('h-5 w-5 flex-shrink-0 mt-0.5', config.iconColor)} aria-hidden="true" />

      <div className="flex-1 min-w-0">
        {title && (
          <p className={cn('font-medium mb-1', config.text)}>{title}</p>
        )}
        <p className={cn('text-sm', config.text)}>{message}</p>
      </div>

      <div className="flex items-center gap-2 flex-shrink-0">
        {retryable && onRetry && (
          <Button
            variant="outline"
            size="sm"
            onClick={() => { void handleRetry(); }}
            disabled={retrying}
            className="gap-1"
            data-testid={testId ? `${testId}-retry` : undefined}
          >
            <RefreshCw className={cn('h-3 w-3', retrying && 'animate-spin')} />
            {retrying ? 'Retrying...' : 'Retry'}
          </Button>
        )}

        {dismissible && onDismiss && (
          <button
            type="button"
            onClick={onDismiss}
            className={cn(
              'p-1 rounded hover:bg-app-foreground/10 transition-colors',
              config.text
            )}
            aria-label="Dismiss alert"
            data-testid={testId ? `${testId}-dismiss` : undefined}
          >
            <X className="h-4 w-4" />
          </button>
        )}
      </div>
    </div>
  );
}
