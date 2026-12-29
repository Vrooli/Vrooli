import { Activity, Moon, Pause, Play, Settings, Sun, Terminal } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { StatusIndicator } from './StatusIndicator';
import { AgentDropdown } from './AgentDropdown';
import { useTheme } from '../theme/ThemeProvider';
import { MachinePicker } from '../../features/machines/components/MachinePicker';
import type { InvestigationAgentState, Machine } from '../../types';
import type { SystemHealthStatus } from '../../features/monitoring/model';
import { useTimeRange } from '../time/TimeRangeContext';
import { TimeRangeSelect } from '../time/TimeRangeSelect';
import { Popover, PopoverParts } from '@vrooli/react-component-library/Popover/1';
import { IconButton } from '@vrooli/react-component-library/IconButton/3';
import { ActionButton } from './ActionButton';
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import './Header.css';

interface HeaderProps {
  showTimeControls?: boolean;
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
  onFleet?: () => void;
  onAddMachine?: () => void;
  machineDiscovery?: 'loading' | 'ready' | 'error' | 'signed-out';
  onRetryMachines?: () => void;
  terminalDisabledReason?: string;
}

export const Header = ({
  showTimeControls = true,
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
  onFleet,
  onAddMachine,
  machineDiscovery = 'ready',
  onRetryMachines,
  terminalDisabledReason
}: HeaderProps) => {
  const { theme, toggleTheme, motionEnabled, toggleMotion } = useTheme();
  const { paused, setPaused } = useTimeRange();
  const desktopNav = useMediaQuery('(min-width: 80rem)');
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
      <ActionButton type="button" onClick={toggleMotion} icon={<Activity size={16} />}>
        {motionEnabled ? 'Disable gauge motion' : 'Enable gauge motion'}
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

  const rangeSelector = <TimeRangeSelect />;
  const compactControls = <div className="header-controls">{showTimeControls && rangeSelector}{operationalControls}{utilityActions}</div>;

  return (
    <div className="app-header" ref={node => { headerRef.current = node; }}>
      <div className="app-header-inner" data-time-controls={showTimeControls}>

        {onSelectMachine && (
          <div className="app-header-machine">
            {machines.length > 0 ? (
              <MachinePicker
                machines={machines}
                selectedMachineID={selectedMachineID}
                onSelectMachine={onSelectMachine}
                onFleet={onFleet}
                onAddMachine={onAddMachine}
              />
            ) : (
              <ActionButton type="button" className="machine-discovery-fallback" data-state={machineDiscovery} variant="secondary" onClick={() => { retryFocusPending.current = true; onRetryMachines?.(); }} disabled={machineDiscovery === 'loading'}
                aria-label={`${selectedMachineID || 'This machine'}; ${machineDiscovery === 'signed-out' ? 'sign in to see the others' : machineDiscovery === 'loading' ? 'checking machine list' : machineDiscovery === 'error' ? 'machine list unavailable; retry' : 'machine list empty; retry'}`}>
                <span className="machine-discovery-fallback__subject">{selectedMachineID || 'This machine'}</span>
                <span>{machineDiscovery === 'signed-out' ? 'Sign in' : machineDiscovery === 'loading' ? 'Checking' : 'Retry'}</span>
              </ActionButton>
            )}
          </div>
        )}

        <div className="flex-row-center">
          {/* View-scope: these change WHAT THE PAGE SHOWS. */}
          {showTimeControls && <div className="header-group">
            {!compact && rangeSelector}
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
          </div>}

          {compact ? (
            <Popover placement="bottom-end" responsive="auto">
              <PopoverParts.Trigger className="header-more-trigger" aria-label="Open controls">
                <Settings size={18} aria-hidden="true" />
              </PopoverParts.Trigger>
              <PopoverParts.Content className="header-more-content" aria-label="System controls" initialFocus="none">
                {compactControls}
              </PopoverParts.Content>
            </Popover>
          ) : (
            <div className="header-controls">
              {!desktopNav && operationalControls}
              <Popover placement="bottom-end" responsive="auto">
                <PopoverParts.Trigger asChild>
                  <IconButton surface="ghost" size="sm" aria-label="Open tools" title="Open tools">
                    <Settings size={18} />
                  </IconButton>
                </PopoverParts.Trigger>
                <PopoverParts.Content className="header-more-content" aria-label="System tools" initialFocus="none">
                  {desktopNav ? <div className="header-controls">{operationalControls}{utilityActions}</div> : utilityActions}
                </PopoverParts.Content>
              </Popover>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
