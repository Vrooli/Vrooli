import { useState } from 'react';
import { Activity, Loader2, Play } from 'lucide-react';
import type { SystemHealthStatus } from '../../features/monitoring/model';
import { healthPresentation } from '../../features/monitoring/healthPresentation';
import { ActionButton } from './ActionButton';
import { IconButton } from '@vrooli/react-component-library/IconButton/3';
import { Popover, PopoverContent, PopoverTrigger } from '@vrooli/react-component-library/Popover/1';
import './StatusIndicator.css';

interface StatusIndicatorProps {
  healthStatus: SystemHealthStatus | null;
  healthStale?: boolean;
  healthError: string | null;
  onToggleMonitoring: () => Promise<void>;
  onRefreshHealth: () => Promise<void>;
  isLoading: boolean;
}

export const StatusIndicator = ({
  healthStatus,
  healthStale = false,
  healthError,
  onToggleMonitoring,
  onRefreshHealth,
  isLoading
}: StatusIndicatorProps) => {
  const [isToggling, setIsToggling] = useState(false);
  const [isRefreshing, setIsRefreshing] = useState(false);

  const currentHealth = healthStale ? null : healthStatus;
  const isActive = currentHealth?.processor_active ?? (
    currentHealth?.maintenance_state === 'active' ? true
      : currentHealth?.maintenance_state === 'inactive' ? false
        : undefined
  );

  const presentation = healthPresentation(currentHealth?.status, Boolean(healthError), isLoading && !currentHealth, healthStale);

  /*
   * The dot carries system health in COLOUR ALONE and is `aria-hidden`, so the
   * state reached neither assistive technology nor a reader who cannot
   * separate the hues. The button's name was the static string "View status
   * details", which says what the control does but never what it is
   * reporting. Naming the current state here is the text alternative.
   */
  const statusWord = presentation.label;

  const statusLabel = `System status: ${statusWord}. View status details`;

  const timestamp = currentHealth?.timestamp;
  const formattedTimestamp = typeof timestamp === 'number'
    ? new Date(timestamp * 1000).toLocaleString()
    : timestamp
      ? new Date(timestamp).toLocaleString()
      : undefined;

  const handleToggle = async () => {
    setIsToggling(true);
    try {
      await onToggleMonitoring();
    } finally {
      setIsToggling(false);
    }
  };

  const handleRefresh = async () => {
    setIsRefreshing(true);
    try {
      await onRefreshHealth();
    } finally {
      setIsRefreshing(false);
    }
  };

  return (
    <div className="status-control-group">
      <Popover placement="bottom-end">
        <PopoverTrigger asChild>
          <IconButton
            className="status-dot-button"
            size="sm"
            shape="rounded"
            surface="ghost"
            type="button"
            title={statusLabel}
            aria-label={statusLabel}
            disabled={isLoading && !currentHealth}
          >
            {isLoading && !currentHealth ? (
              <Loader2 size={16} className="animate-spin" />
            ) : (
              <span className={`status-dot status-dot--${presentation.tone}`} aria-hidden="true" />
            )}
          </IconButton>
        </PopoverTrigger>
        <PopoverContent className="status-popover" aria-label="System status details">
          <div className="status-popover-section">
            <span className="status-popover-label">Overall</span>
            <span className="status-popover-value">{healthError ? 'Refresh failed' : healthStale ? 'Stale' : currentHealth?.status ?? 'Unknown'}</span>
          </div>
          {currentHealth?.service && (
            <div className="status-popover-section">
              <span className="status-popover-label">Service</span>
              <span className="status-popover-value">{currentHealth.service}</span>
            </div>
          )}
          <div className="status-popover-section">
            <span className="status-popover-label">Processor</span>
            <span className="status-popover-value">{isActive === undefined ? 'Unknown' : isActive ? 'Active' : 'Inactive'}</span>
          </div>
          {currentHealth?.maintenance_state && (
            <div className="status-popover-section">
              <span className="status-popover-label">Mode</span>
              <span className="status-popover-value">{currentHealth.maintenance_state}</span>
            </div>
          )}
          {formattedTimestamp && (
            <div className="status-popover-section">
              <span className="status-popover-label">Updated</span>
              <span className="status-popover-value">{formattedTimestamp}</span>
            </div>
          )}
          {healthError && (
            <div className="status-popover-error">{healthError}</div>
          )}
          {healthStale && <div className="status-popover-warning">Health check is over 2 minutes old. Refresh to verify current status.</div>}
          <ActionButton
            className="status-popover-refresh"
            variant="secondary"
            onClick={() => { void handleRefresh(); }}
            type="button"
            disabled={isRefreshing}
          >
            {isRefreshing ? <Loader2 size={14} className="animate-spin" /> : 'Refresh status'}
          </ActionButton>
        </PopoverContent>
      </Popover>

      {/*
        * The visible label is the STATE ("Active"), while the control's effect
        * is the opposite ("Pause monitoring"). Sighted users resolve that from
        * the tooltip, but the accessible name was just "Active", which
        * announces as "Active, button" and says nothing about what pressing it
        * does. `aria-pressed` makes the toggle semantics explicit and the
        * label names both the state and the action, so the visible text can
        * stay the at-a-glance state without stranding non-visual users.
        */}
      <ActionButton
        variant="ghost"
        className={`status-toggle ${isActive === undefined ? 'unknown' : isActive ? 'active' : 'inactive'}`}
        onClick={() => { void handleToggle(); }}
        type="button"
        aria-pressed={isActive}
        aria-label={isActive === undefined ? 'Monitoring state unavailable' : isActive ? 'Monitoring active. Pause monitoring' : 'Start monitoring'}
        title={isActive === undefined ? 'Monitoring state unavailable' : isActive ? 'Pause monitoring' : 'Start monitoring'}
        disabled={isLoading || isToggling || isActive === undefined}
      >
        {isToggling
          ? <Loader2 size={14} className="animate-spin" aria-hidden="true" />
          : isActive === false ? <Play size={14} aria-hidden="true" />
          : <Activity size={14} aria-hidden="true" />}
        <span className="hdr-label">{isActive === undefined ? 'Unknown' : isActive ? 'Active' : 'Start monitoring'}</span>
      </ActionButton>
    </div>
  );
};
