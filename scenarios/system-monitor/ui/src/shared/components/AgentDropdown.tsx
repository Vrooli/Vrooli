import { useEffect, useMemo, useState } from 'react';
import { Brain, Loader2, RefreshCcw, ChevronDown, Clock, AlertTriangle, CheckCircle2, XCircle, Square } from 'lucide-react';
import { ActionButton } from './ActionButton';
import type { InvestigationAgentState } from '../../types';
import { Popover, PopoverContent, PopoverTrigger } from '@vrooli/react-component-library/Popover/1';

interface AgentDropdownProps {
  agents: InvestigationAgentState[];
  stoppingAgentIds: ReadonlySet<string>;
  agentErrors: Record<string, string>;
  onStopAgent: (agentId: string) => Promise<void>;
  onRefreshAgents?: () => void;
}

const terminalStatuses = new Set(['completed', 'error', 'failed', 'stopped', 'cancelled', 'canceled']);

const normalizeStatus = (status?: string): string => {
  if (!status) {
    return '';
  }
  return status.toLowerCase();
};

import { formatDurationElapsed } from '../utils/formatters';
import './AgentDropdown.css';

const statusClass = (status: string): string => {
  switch (status) {
    case 'error':
    case 'failed':
      return 'text-error';
    case 'completed':
      return 'text-success';
    case 'initializing':
    case 'analyzing':
      return 'text-warning';
    case 'investigating':
    case 'running':
    default:
      return 'text-accent';
  }
};

const statusIconFor = (status: string) => {
  const toneClass = statusClass(status);
  if (status === 'completed') {
    return <CheckCircle2 size={14} className={toneClass} />;
  }
  if (status === 'error' || status === 'failed') {
    return <XCircle size={14} className={toneClass} />;
  }
  if (status === 'initializing' || status === 'investigating' || status === 'analyzing') {
    return <Loader2 size={14} className={`animate-spin ${toneClass}`} />;
  }
  return <AlertTriangle size={14} className={toneClass} />;
};

export const AgentDropdown = ({
  agents,
  stoppingAgentIds,
  agentErrors,
  onStopAgent,
  onRefreshAgents
}: AgentDropdownProps) => {
  const [agentsOpen, setAgentsOpen] = useState(false);
  useEffect(() => {
    if (agents.length === 0) {
      setAgentsOpen(false);
    }
  }, [agents.length]);

  const sortedAgents = useMemo(() => {
    return [...agents].sort((a, b) => {
      const aTime = new Date(a.startTime).getTime();
      const bTime = new Date(b.startTime).getTime();
      const aInvalid = Number.isNaN(aTime);
      const bInvalid = Number.isNaN(bTime);
      if (aInvalid && bInvalid) {
        return 0;
      }
      if (aInvalid) {
        return 1;
      }
      if (bInvalid) {
        return -1;
      }
      return bTime - aTime;
    });
  }, [agents]);

  const runningCount = useMemo(() => sortedAgents.filter(agent => !terminalStatuses.has(normalizeStatus(agent.status))).length, [sortedAgents]);
  const totalCount = sortedAgents.length;
  const hasRunningAgents = runningCount > 0;
  const hasAgents = totalCount > 0;
  const buttonTone = hasRunningAgents ? 'active' : hasAgents ? 'success' : 'idle';
  const agentButtonLabel = hasRunningAgents ? `${runningCount} Active` : hasAgents ? `${totalCount} Complete` : 'Agents';
  const agentButtonSummary = !hasAgents ? 'none running' : hasRunningAgents ? `${runningCount} active` : `${totalCount} complete`;
  // Keep the state in the accessible name when the narrow header hides its visible label.
  const agentButtonName = `Investigation agents: ${agentButtonSummary}`;

  const handleStopClick = async (event: React.MouseEvent<HTMLButtonElement>, agentId: string) => {
    event.stopPropagation();
    try {
      await onStopAgent(agentId);
    } catch (error) {
      console.error('Failed to stop agent:', error);
    }
  };

  return (
    <Popover open={agentsOpen} onOpenChange={setAgentsOpen} placement="bottom-end">
      <PopoverTrigger asChild>
        <ActionButton
          type="button"
          aria-label={agentButtonName}
          title={agentButtonName}
          variant={buttonTone === 'active' ? 'secondary' : 'ghost'}
          className={buttonTone === 'success' ? 'agent-dropdown-success' : undefined}
        >
          <Brain size={15} aria-hidden="true" />
          <span className="hdr-label">{agentButtonLabel}</span>
          <ChevronDown size={14} className={`agent-dropdown-chevron ${agentsOpen ? 'is-open' : ''}`} />
        </ActionButton>
      </PopoverTrigger>

      <PopoverContent className="agent-dropdown-panel" aria-label="Investigation agents">
        <div className="text-dim-xs agent-dropdown-header flex-row-between">
          <span>ACTIVE AGENTS</span>
          {onRefreshAgents && (
            <ActionButton
              type="button"
              onClick={(event) => {
                event.stopPropagation();
                onRefreshAgents();
              }}
              size="icon"
              aria-label="Refresh agent status"
              title="Refresh agent status"
            >
              <RefreshCcw size={14} />
            </ActionButton>
          )}
        </div>

          {totalCount === 0 ? (
            <div className="agent-dropdown-empty">
              No investigation agents are running.
            </div>
          ) : (
            <div className="flex-col">
              {sortedAgents.map(agent => {
                const normalized = normalizeStatus(agent.status);
                const isStopping = stoppingAgentIds.has(agent.id);
                const errorMessage = agentErrors[agent.id];
                const isTerminalStatus = terminalStatuses.has(normalized);
                const stopButtonIcon = isStopping
                  ? <Loader2 size={12} className="animate-spin" />
                  : isTerminalStatus
                  ? <CheckCircle2 size={12} />
                  : <Square size={12} />;
                const stopButtonLabel = isStopping
                  ? 'STOPPING'
                  : isTerminalStatus
                  ? 'CLEARED'
                  : 'STOP';

                return (
                  <div key={agent.id} className="agent-item">
                    <div className="agent-item__main">
                      <div className="agent-item__identity">
                        <div className="agent-item-title text-sm font-semibold text-bright">
                          {agent.label ?? `Investigation ${agent.id}`}
                        </div>
                        <div className={`icon-text icon-text-xs text-xs ${statusClass(normalized)}`}>
                          {statusIconFor(normalized)}
                          <span className="agent-dropdown__status">{agent.status ?? 'UNKNOWN'}</span>
                        </div>
                      </div>
                      <div className="agent-item__actions">
                        <span className="agent-item__elapsed"><Clock size={12} aria-hidden="true" />{formatDurationElapsed(agent.startTime)}</span>
                        <ActionButton
                          type="button"
                          onClick={(event) => { void handleStopClick(event, agent.id); }}
                          disabled={isStopping || isTerminalStatus}
                          variant={isTerminalStatus || isStopping ? 'ghost' : 'danger'}
                        >
                          {stopButtonIcon}
                          {stopButtonLabel}
                        </ActionButton>
                      </div>
                    </div>

                    <details className="agent-item__details">
                      <summary>Details</summary>
                      <div className="agent-item__metadata">
                        <span>Mode: {agent.operationMode ?? 'report-only'}</span>
                        <span>Auto-fix: {agent.autoFix ? 'enabled' : 'off'}</span>
                        {agent.model && <span>Model: {agent.model}</span>}
                        {agent.note && <span className="agent-item-note">{agent.note}</span>}
                      </div>
                    </details>

                    {errorMessage && (
                      <div className="text-xs text-error">
                        {errorMessage}
                      </div>
                    )}

                  </div>
                );
              })}
            </div>
          )}
      </PopoverContent>
    </Popover>
  );
};
