
import { ActionButton } from '../../../shared/components/ActionButton';

interface RefreshControlProps {
  paused: boolean;
  onTogglePause: () => void;
  onRefresh: () => void;
  isLoading: boolean;
  atTop: boolean;
  globalPaused?: boolean;
}

export const RefreshControl = ({
  paused,
  onTogglePause,
  onRefresh,
  isLoading,
  atTop,
  globalPaused = false,
}: RefreshControlProps) => (
  <div className="flex-row-center gap-sm">
    <ActionButton
      type="button"
      onClick={onRefresh}
      disabled={isLoading}
      title="Refresh now"
      variant="secondary"
    >
      {isLoading ? 'Refreshing…' : 'Refresh'}
    </ActionButton>
    <ActionButton
      type="button"
      onClick={onTogglePause}
      disabled={globalPaused}
      aria-pressed={paused}
      title={globalPaused ? 'Resume the shared view first' : paused ? 'Resume log updates' : 'Pause log updates'}
      variant="secondary"
    >
      {paused ? 'Resume log updates' : 'Pause log updates'}
    </ActionButton>
    {!atTop && !paused && (
      <span className="text-xs text-muted" title="Auto-refresh paused while scrolled">
        Updates paused while reading; this does not stop host collection.
      </span>
    )}
  </div>
);
