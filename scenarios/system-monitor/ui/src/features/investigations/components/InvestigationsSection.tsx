import { useNavigate } from 'react-router-dom';
import { AlertTriangle, Bot, Play, MessageCircle } from 'lucide-react';
import { Card } from '@vrooli/react-component-library/Card/1';
import { Switch } from '@vrooli/react-component-library/Switch/1';
import { InvestigationsPanel } from './InvestigationsPanel';
import { InvestigationScriptsPanel } from './InvestigationScriptsPanel';
import { CollapsibleSection } from '../../../shared/components/CollapsibleSection';
import { useInvestigationsSectionState } from '../hooks/useInvestigationsSectionState';
import type { Investigation, InvestigationScript, InvestigationAgentState } from '../../../types';
import type { UnknownSpawnOutcome } from '../model';
import { ActionButton } from '../../../shared/components/ActionButton';
import { Button as RclButton } from '@vrooli/react-component-library/Button/2';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import { Textarea as RclTextarea } from '@vrooli/react-component-library/Textarea/1';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { useCallback, useEffect, useRef, useState } from 'react';
import { extractErrorMessage, protoFetch } from '../../../shared/api/apiFetch';
import { parseGetCooldownStatusResponse } from '../../../shared/api/proto-contracts/investigations';
import { REQUEST_DEADLINE_MS, requestTimeoutError, requestWithDeadline } from '../../../shared/asyncRequest';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './InvestigationsSection.css';

const COOLDOWN_POLL_MS = REQUEST_DEADLINE_MS * 2;

const InvestigationCooldown = () => {
  const [cooldown, setCooldown] = useState<{ ready: boolean; remainingSeconds: number } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const mounted = useRef(false);
  const inFlight = useRef(false);
  const requestId = useRef(0);
  const controllerRef = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    const currentRequest = ++requestId.current;
    const controller = new AbortController();
    controllerRef.current?.abort();
    controllerRef.current = controller;
    try {
      const result = await requestWithDeadline(controller, signal => protoFetch(
        '/investigations/cooldown', parseGetCooldownStatusResponse, { signal },
      ));
      if (result.kind === 'aborted' || currentRequest !== requestId.current) return;
      if (result.kind === 'timeout') throw new Error(requestTimeoutError().detail?.message ?? 'Cooldown status timed out.');
      const response = result.value;
      const value = response.cooldown;
      if (!value
        || !Number.isFinite(value.cooldownPeriodSeconds) || value.cooldownPeriodSeconds <= 0
        || !Number.isFinite(value.remainingSeconds) || value.remainingSeconds < 0
        || value.isReady !== (value.remainingSeconds === 0)) {
        throw new Error('Cooldown status is incomplete');
      }
      if (mounted.current && currentRequest === requestId.current) {
        setCooldown({ ready: value.isReady, remainingSeconds: value.remainingSeconds });
        setError(null);
      }
    } catch (cause) {
      if (mounted.current && currentRequest === requestId.current) {
        setCooldown(null);
        setError(extractErrorMessage(cause, 'Cooldown status unavailable'));
      }
    } finally {
      if (currentRequest === requestId.current) {
        inFlight.current = false;
        if (controllerRef.current === controller) controllerRef.current = null;
      }
    }
  }, []);

  useEffect(() => {
    mounted.current = true;
    void refresh();
    const timer = window.setInterval(() => { void refresh(); }, COOLDOWN_POLL_MS);
    return () => {
      mounted.current = false;
      requestId.current += 1;
      inFlight.current = false;
      window.clearInterval(timer);
      controllerRef.current?.abort();
      controllerRef.current = null;
    };
  }, [refresh]);

  const label = error
    ? 'Status unavailable'
    : cooldown === null
      ? 'Checking…'
      : cooldown.ready
        ? 'Ready'
        : `${String(Math.ceil(cooldown.remainingSeconds / 60))}m remaining`;

  return (
    <div className="flex-row-center gap-sm" aria-label="Investigation request cooldown">
      <span className="text-sm text-muted">Request cooldown</span>
      <StatusBadge tone={error ? 'warning' : cooldown === null ? 'neutral' : cooldown.ready ? 'success' : 'warning'}>
        {label}
      </StatusBadge>
      {error && <RclButton type="button" variant="ghost" size="sm" shape="square" onClick={() => { void refresh(); }}>Retry</RclButton>}
    </div>
  );
};


interface InvestigationsSectionProps {
  investigations: Investigation[];
  onOpenScriptEditor: (script?: InvestigationScript, content?: string, mode?: 'create' | 'edit' | 'view') => void;
  onSpawnAgent: (options: { autoFix: boolean; note?: string }) => Promise<unknown>;
  agents: InvestigationAgentState[];
  isSpawningAgent: boolean;
  spawnAgentError?: string | null;
  incidentNote?: string | null;
  unknownSpawnOutcome?: UnknownSpawnOutcome | null;
  onRefreshSpawnStatus?: () => void;
  onRetryUnknownSpawn?: () => void;
}

export const InvestigationsSection = ({
  investigations,
  onOpenScriptEditor,
  onSpawnAgent,
  agents,
  isSpawningAgent,
  spawnAgentError,
  incidentNote,
  unknownSpawnOutcome,
  onRefreshSpawnStatus,
  onRetryUnknownSpawn,
}: InvestigationsSectionProps) => {
  const navigate = useNavigate();
  const readOnly = useRemoteReadOnly();
  const {
    reportsSearch,
    setReportsSearch,
    scriptsSearch,
    setScriptsSearch,
    filteredInvestigations,
    autoFixEnabled,
    setAutoFixEnabled,
    agentNote,
    setAgentNote,
    showNoteField,
    setShowNoteField,
    combinedSpawnError,
    unknownSpawnOutcome: spawnOutcome,
    activeAgentSummary,
    handleSpawnAgent,
  } = useInvestigationsSectionState({
    investigations,
    agents,
    spawnAgentError,
    onSpawnAgent,
    incidentNote,
    unknownSpawnOutcome,
  });

  const statusBadgeTone = activeAgentSummary.tone === 'error'
    ? 'danger'
    : activeAgentSummary.tone === 'success'
    ? 'success'
    : activeAgentSummary.tone === 'active'
    ? 'info'
    : 'neutral';

  return (
    <section className="investigations-section" aria-labelledby="investigations-heading">
      <div className="investigations-section__header">
        <h2 id="investigations-heading" className="investigations-heading">
          <AlertTriangle size={24} className="text-warning" />
          INVESTIGATIONS
        </h2>
      </div>

      <div className="investigations-section__body">

        {/* Agent Spawn Card */}
        <Card className="agent-spawn-card" variant="default" padding="comfortable">
          <div className="agent-spawn-header">
            <div className="agent-spawn-header-left">
              <Bot size={16} className="text-success" />
              <h3 className="agent-spawn-title">Investigation Agent</h3>
              <StatusBadge tone={statusBadgeTone}>{activeAgentSummary.text}</StatusBadge>
            </div>

            <div className="agent-spawn-controls">
              <Switch
                checked={autoFixEnabled}
                onCheckedChange={setAutoFixEnabled}
                label="Auto-fix"
                labelPlacement="end"
                disabled={readOnly || Boolean(spawnOutcome) || isSpawningAgent}
              />

              <RclButton
                type="button"
                variant="ghost"
                size="icon"
                shape="square"
                onClick={() => { setShowNoteField(!showNoteField); }}
                title="Add note for agent context"
                disabled={readOnly || Boolean(spawnOutcome) || isSpawningAgent}
              >
                <MessageCircle size={16} />
              </RclButton>

              <RclButton
                className="text-xs"
                onClick={() => { void handleSpawnAgent(); }}
                disabled={readOnly || isSpawningAgent || Boolean(spawnOutcome)} title={readOnly ? 'Read-only access: investigation agents are disabled for this machine' : undefined} variant="primary" size="sm" shape="square"
              >
                <Play size={14} className={isSpawningAgent ? 'animate-spin' : ''} />
                {isSpawningAgent ? 'Sending request…' : spawnOutcome ? 'Request needs receipt' : 'Spawn Agent'}
              </RclButton>
            </div>
          </div>

          {combinedSpawnError && (
            <div className="error-banner text-sm mt-sm">
              {combinedSpawnError}
            </div>
          )}

          {spawnOutcome && (
            <Alert
              tone="warning"
              title="Investigation request needs a receipt"
              descriptionAs="div"
              description={(
                <>
                  <p>The response was not received, so acceptance is unknown. Request key: <code>{spawnOutcome.requestId}</code>.</p>
                  {spawnOutcome.message && <p role="status">Latest result: {spawnOutcome.message}</p>}
                  {spawnOutcome.readback === 'checking' && <p role="status">Checking current agent status…</p>}
                  {spawnOutcome.readback === 'failed' && <p>Current agent status unavailable: {spawnOutcome.readbackError}</p>}
                  {spawnOutcome.readback === 'ready' && (spawnOutcome.currentAgent
                    ? <p>Active agent: {spawnOutcome.currentAgent.status || 'active'}. Its presence does not prove it is this request.</p>
                    : <p>No active agent was reported; this does not prove whether the request was accepted or is waiting.</p>)}
                  <p>Retrying uses the same key and settings. An accepted request returns its original investigation instead of starting a second run.</p>
                </>
              )}
              actions={(
                <>
                  <ActionButton type="button" onClick={onRefreshSpawnStatus} disabled={isSpawningAgent || !onRefreshSpawnStatus}>
                    Refresh current agent status
                  </ActionButton>
                  <RclButton type="button" onClick={onRetryUnknownSpawn} disabled={isSpawningAgent || !onRetryUnknownSpawn} variant="primary" size="sm" shape="square">
                    Retry same request safely
                  </RclButton>
                </>
              )}
            />
          )}

          {autoFixEnabled && <p className="text-sm text-warning" role="status">Auto-fix allows the agent to apply changes. Leave it off for a read-only investigation.</p>}

          {showNoteField && (
            <div className="flex-col-gap-sm mt-sm">
              <label
                htmlFor="agent-note"
                className="text-xs text-muted"
              >
                Optional note for agent context
              </label>
              <RclTextarea
                id="agent-note"
                value={agentNote}
                onChange={(event) => { setAgentNote(event.target.value); }}
                rows={3}
                disabled={readOnly || Boolean(spawnOutcome) || isSpawningAgent}
              />
            </div>
          )}
        </Card>

        <InvestigationCooldown />

        {/* Reports Subsection */}
        <CollapsibleSection
          title="Reports"
          count={filteredInvestigations.length}
          search={{
            label: 'Search reports',
            placeholder: 'Search reports...',
            value: reportsSearch,
            onChange: setReportsSearch,
          }}
        >
          <InvestigationsPanel
            investigations={filteredInvestigations}
            embedded
            isFiltered={Boolean(reportsSearch.trim())}
            onClearFilter={() => { setReportsSearch(''); }}
          />
        </CollapsibleSection>

        {/* Scripts Subsection */}
        <CollapsibleSection
          title="Scripts"
          count="Tools"
          search={{
            label: 'Search scripts',
            placeholder: 'Search scripts...',
            value: scriptsSearch,
            onChange: setScriptsSearch,
          }}
        >
          <div className="mt-md">
            <InvestigationScriptsPanel
              onOpenScriptEditor={onOpenScriptEditor}
              embedded={true}
              searchFilter={scriptsSearch}
              maxVisible={4}
              onShowAll={() => { void navigate('/scripts'); }}
            />
          </div>
        </CollapsibleSection>
      </div>
    </section>
  );
};
