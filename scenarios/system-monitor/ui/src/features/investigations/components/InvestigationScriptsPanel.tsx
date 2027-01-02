import { useState, useEffect, useRef } from 'react';
import { RefreshCw, Plus } from 'lucide-react';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { EmptyState } from '@vrooli/react-component-library/EmptyState/1';
import type { InvestigationScript } from '../../../types';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import { protoFetch } from '../../../shared/api/apiFetch';
import { isAbortError } from '../../../shared/utils/errors';
import { useApiErrorNotification } from '../../../shared/notifications/useApiErrorNotification';
import { parseListRunsResponse } from '../../../shared/api/proto-contracts/scripts';
import { ScriptListItem } from './ScriptListItem';
import { ActionButton } from '../../../shared/components/ActionButton';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Button as RclButton } from '@vrooli/react-component-library/Button/2';
import { requestValueWithDeadline } from '../../../shared/asyncRequest';
import { filterScripts, useScriptCatalog } from '../hooks/useScriptCatalog';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './InvestigationScriptsPanel.css';


interface InvestigationScriptsPanelProps {
  onOpenScriptEditor: (script?: InvestigationScript, content?: string, mode?: 'create' | 'edit' | 'view') => void;
  embedded?: boolean;
  searchFilter?: string;
  maxVisible?: number;
  onShowAll?: () => void;
}

export const InvestigationScriptsPanel = ({
  onOpenScriptEditor,
  embedded = false,
  searchFilter = '',
  maxVisible,
  onShowAll
}: InvestigationScriptsPanelProps) => {
  const showApiError = useApiErrorNotification();
  const readOnly = useRemoteReadOnly();
  const { scripts, pending, inventoryError, openingScriptId, refresh, open } = useScriptCatalog();
  const loading = pending && scripts === null;
  const refreshing = pending && scripts !== null;
  const [historyLoading, setHistoryLoading] = useState(false);
  const [recentRuns, setRecentRuns] = useState<Array<{ id: string; entryId: string; status: string; durationSeconds: number }>>([]);
  const historyRequest = useRef<AbortController | null>(null);

  const visibleScripts = (scripts ?? []).filter(script => script.enabled);
  const filteredScripts = filterScripts(visibleScripts, searchFilter);

  const scriptsToDisplay = typeof maxVisible === 'number' && maxVisible >= 0
    ? filteredScripts.slice(0, maxVisible)
    : filteredScripts;
  const hasMoreScripts = typeof maxVisible === 'number' && filteredScripts.length > maxVisible;

  const loadRuns = async () => {
    historyRequest.current?.abort();
    const controller = new AbortController();
    historyRequest.current = controller;
    setHistoryLoading(true);
    try {
      const runData = await requestValueWithDeadline(controller, signal => protoFetch('/investigations/runs?limit=5', parseListRunsResponse, { signal }));
      setRecentRuns(runData.runs.map(run => ({ id: run.id, entryId: run.entryId, status: run.status, durationSeconds: run.durationSeconds })));
    } catch (error) {
      if (!isAbortError(error) && historyRequest.current === controller) showApiError(error);
    } finally {
      if (historyRequest.current === controller) setHistoryLoading(false);
    }
  };

  useEffect(() => () => { historyRequest.current?.abort(); }, []);

  const openScript = async (script: InvestigationScript) => {
    const error = await open(script, onOpenScriptEditor);
    if (error) showApiError(error);
  };


  const renderScriptsList = () => {
    if (loading) {
      return <LoadingSkeleton variant="list" count={3} />;
    }

    if (inventoryError && scripts === null) {
      return (
        <Alert
          tone="danger"
          title="Failed to load scripts"
          description={inventoryError}
          actions={<ActionButton type="button" onClick={() => { void refresh(); }}>Retry</ActionButton>}
        />
      );
    }

    if (visibleScripts.length === 0) {
      return <EmptyState density="compact" title="No scripts available" />;
    }

    return (
      <div className="scripts-list">
        {scriptsToDisplay.map(script => (
          <ScriptListItem
            key={script.id}
            script={script}
            isSelected={false}
            loading={openingScriptId === script.id}
            onSelect={(script) => { void openScript(script); }}
          />
        ))}
        {hasMoreScripts && onShowAll && (
          <div className={`investigation-scripts__footer ${embedded ? 'is-embedded' : ''}`}>
            <RclButton
              type="button"

              onClick={onShowAll}
              className="investigation-scripts__more" variant="secondary" size="sm" shape="square"
            >
              Show More Scripts
            </RclButton>
          </div>
        )}
        {inventoryError && <Alert tone="warning" title="Refresh failed" description={inventoryError} />}
        {recentRuns.length > 0 && <div className="text-dim-xs" >
          Recent runs: {recentRuns.map(run => `${run.entryId} ${run.status} (${run.durationSeconds.toFixed(2)}s)`).join(' · ')}
        </div>}
      </div>
    );
  };

  if (embedded) {
    return (
      <div className="investigation-scripts-list">
        {renderScriptsList()}
      </div>
    );
  }

  return (
    <SurfaceCard className="investigation-scripts-panel" role="region" aria-labelledby="investigation-scripts-title">
      <div className="panel-header flex-row-between mb-md">
        <h2 id="investigation-scripts-title" className="section-heading">
          INVESTIGATION SCRIPTS
        </h2>

        <div className="investigation-script-controls flex gap-sm">
          <ActionButton
            variant="primary"
            disabled={readOnly}
            title={readOnly ? 'Read-only access: new scripts are disabled for this machine' : undefined}
            onClick={() => { onOpenScriptEditor(undefined, '', 'create'); }}
          >
            <Plus size={16} />
            New script
          </ActionButton>
          <ActionButton

            disabled={refreshing}
            aria-busy={refreshing}
            onClick={() => { void refresh(); }}
          >
            <RefreshCw size={16} />
            Refresh
          </ActionButton>
          <ActionButton disabled={historyLoading} aria-busy={historyLoading} onClick={() => { void loadRuns(); }}>
            {historyLoading ? 'Loading history' : 'History'}
          </ActionButton>
          {hasMoreScripts && onShowAll && (
            <ActionButton
              type="button"

              onClick={onShowAll}
            >
              SHOW ALL
            </ActionButton>
          )}
        </div>
      </div>

      <div className="investigation-scripts-list">
        {renderScriptsList()}
      </div>
    </SurfaceCard>
  );
};
