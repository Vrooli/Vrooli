import { Moon, MoreHorizontal, Pause, Play, Settings, Sun, Terminal } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { StatusIndicator } from './StatusIndicator';
import { AgentDropdown } from './AgentDropdown';
import { useTheme } from '../theme/ThemeProvider';
import { MachinePicker } from '../../features/machines/components/MachinePicker';
import type { InvestigationAgentState, Machine } from '../../types';
import type { SystemHealthStatus } from '../../features/monitoring/model';
import { isTimeRangeKey, TIME_RANGE_OPTIONS, useTimeRange } from '../time/TimeRangeContext';
import { Select } from '@vrooli/react-component-library/Select/2';
import { Popover, PopoverParts } from '@vrooli/react-component-library/Popover/1';
import { IconButton } from '@vrooli/react-component-library/IconButton/3';
import { ActionButton } from './ActionButton';
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import './Header.css';

interface HeaderProps {
  agents: InvestigationAgentState[];
  onStopAgent: (agentId: string) => Promise<void>;
  stoppingAgentIds: ReadonlySet<string>;
  agentErrors: Record<string, string>;
  onRefreshAgents?: () => void;
  onToggleTerminal: () => void;
  onOpenSettings: () => void;
  healthStatus: SystemHealthStatus | null;
  healthStale?: boolean;
  healthError: string | null;
  onToggleMonitoring: () => Promise<void>;
  onRefreshHealth: () => Promise<void>;
  isLoadingHealth: boolean;
  machines?: Machine[];
  selectedMachineID?: string;
  onSelectMachine?: (machineID: string) => void;
  onAddMachine?: () => void;
  machineDiscovery?: 'loading' | 'ready' | 'error';
  onRetryMachines?: () => void;
  terminalDisabledReason?: string;
}

export const Header = ({
  agents,
  onStopAgent,
  stoppingAgentIds,
  agentErrors,
  onRefreshAgents,
  onToggleTerminal,
  onOpenSettings,
  healthStatus,
  healthStale = false,
  healthError,
  onToggleMonitoring,
  onRefreshHealth,
  isLoadingHealth,
  machines = [],
  selectedMachineID = '',
  onSelectMachine,
  onAddMachine,
  machineDiscovery = 'ready',
  onRetryMachines,
  terminalDisabledReason
}: HeaderProps) => {
  const { theme, toggleTheme } = useTheme();
  const { range, setRange, paused, setPaused } = useTimeRange();
  const compact = useMediaQuery('(max-width: 56.25rem)');
  const headerRef = useRef<HTMLElement>(null);
  const retryFocusPending = useRef(false);
  useEffect(() => {
    const onFocusIn = (event: FocusEvent) => {
      if (retryFocusPending.current && event.target instanceof Element && !event.target.matches('.machine-discovery-fallback')) {
        retryFocusPending.current = false;
      }
    };
    document.addEventListener('focusin', onFocusIn);
    return () => { document.removeEventListener('focusin', onFocusIn); };
  }, []);
  useEffect(() => {
    if (!retryFocusPending.current || machineDiscovery === 'loading') return;
    retryFocusPending.current = false;
    headerRef.current?.querySelector<HTMLElement>('[data-testid="machine-picker"], .machine-discovery-fallback')?.focus();
  }, [machineDiscovery, machines]);
  const operationalControls = (
    <div className="header-group">
      {selectedMachineID ? (
        <span className="header-local-only">Agent and collection controls are local to this computer</span>
      ) : (
        <>
          <AgentDropdown
            agents={agents}
            stoppingAgentIds={stoppingAgentIds}
            agentErrors={agentErrors}
            onStopAgent={onStopAgent}
            onRefreshAgents={onRefreshAgents}
          />
          <StatusIndicator
            healthStatus={healthStatus}
            healthStale={healthStale}
            healthError={healthError}
            onToggleMonitoring={onToggleMonitoring}
            onRefreshHealth={onRefreshHealth}
            isLoading={isLoadingHealth}
          />
        </>
      )}
    </div>
  );

  const utilityActions = (
    <div className="header-tools-list">
      <ActionButton type="button" onClick={toggleTheme} icon={theme === 'dark' ? <Sun size={16} /> : <Moon size={16} />}>
        Switch to {theme === 'dark' ? 'light' : 'dark'} appearance
      </ActionButton>
      <ActionButton
        type="button"
        onClick={onOpenSettings}
        disabled={Boolean(selectedMachineID)}
        title={selectedMachineID ? 'Settings are local to this computer' : 'Open system settings'}
        aria-label={selectedMachineID ? 'Settings are local to this computer' : 'Open system settings'}
        icon={<Settings size={16} />}
      >
        Settings
      </ActionButton>
      <ActionButton
        type="button"
        onClick={onToggleTerminal}
        disabled={Boolean(terminalDisabledReason)}
        title={terminalDisabledReason ?? 'Toggle system output'}
        aria-label={terminalDisabledReason ?? 'Toggle system output'}
        icon={<Terminal size={16} />}
      >
        System output
      </ActionButton>
    </div>
  );

  const compactControls = <div className="header-controls">{operationalControls}{utilityActions}</div>;

  return (
    <div className="app-header" ref={node => { headerRef.current = node; }}>
      <div className="app-header-inner">

        {onSelectMachine && (
          <div className="app-header-machine">
            {machines.length > 0 ? (
              <MachinePicker
                machines={machines}
                selectedMachineID={selectedMachineID}
                onSelectMachine={onSelectMachine}
                onAddMachine={onAddMachine}
              />
            ) : (
              <ActionButton type="button" className="machine-discovery-fallback" variant="secondary" onClick={() => { retryFocusPending.current = true; onRetryMachines?.(); }} disabled={machineDiscovery === 'loading'}
                aria-label={`${selectedMachineID || 'This machine'}; ${machineDiscovery === 'loading' ? 'checking machine list' : machineDiscovery === 'error' ? 'machine list unavailable; retry' : 'machine list empty; retry'}`}>
                <span className="machine-discovery-fallback__subject">{selectedMachineID || 'This machine'}</span>
                <span>{machineDiscovery === 'loading' ? 'Checking' : 'Retry'}</span>
              </ActionButton>
            )}
          </div>
        )}

        <div className="flex-row-center">
          {/* View-scope: these change WHAT THE PAGE SHOWS. */}
          <div className="header-group">
            <Select
              aria-label="Shared time range"
              className="header-range-select"
              variant="toolbar"
              value={range.key}
              onValueChange={key => { if (isTimeRangeKey(key)) setRange(key); }}
              options={TIME_RANGE_OPTIONS.map(option => ({ value: option.key, label: option.label }))}
            />
            <IconButton
              surface="ghost"
              size="sm"
              selected={paused}
              onClick={() => { setPaused(!paused); }}
              title={paused ? 'Resume monitoring view updates' : 'Pause monitoring view updates'}
              aria-label={paused ? 'Resume monitoring view updates' : 'Pause monitoring view updates'}
            >
              {paused ? <Play size={16} /> : <Pause size={16} />}
            </IconButton>
          </div>

          {compact ? (
            <Popover placement="bottom-end" responsive="auto">
              <PopoverParts.Trigger className="header-more-trigger" aria-label="Open controls">
                Controls
              </PopoverParts.Trigger>
              <PopoverParts.Content className="header-more-content" aria-label="System controls" initialFocus="none">
                {compactControls}
              </PopoverParts.Content>
            </Popover>
          ) : (
            <div className="header-controls">
              {operationalControls}
              <Popover placement="bottom-end" responsive="auto">
                <PopoverParts.Trigger asChild>
                  <IconButton surface="ghost" size="sm" aria-label="Open tools" title="Open tools">
                    <MoreHorizontal size={16} />
                  </IconButton>
                </PopoverParts.Trigger>
                <PopoverParts.Content className="header-more-content" aria-label="System tools" initialFocus="none">
                  {utilityActions}
                </PopoverParts.Content>
              </Popover>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
