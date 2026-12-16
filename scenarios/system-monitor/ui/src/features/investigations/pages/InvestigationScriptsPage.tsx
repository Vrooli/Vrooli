import { useState } from 'react';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { EmptyState } from '@vrooli/react-component-library/EmptyState/1';
import { SearchInput } from '@vrooli/react-component-library/SearchInput/1';
import { Plus, RefreshCw } from 'lucide-react';
import type { InvestigationScript } from '../../../types';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import { useScriptCatalog, filterScripts } from '../hooks/useScriptCatalog';
import { ScriptListItem } from '../components/ScriptListItem';
import { ActionButton } from '../../../shared/components/ActionButton';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './InvestigationScriptsPage.css';

interface InvestigationScriptsPageProps {
  onOpenScriptEditor: (script?: InvestigationScript, content?: string, mode?: 'create' | 'edit' | 'view') => void;
}

const EMPTY_SCRIPTS: InvestigationScript[] = [];

export const InvestigationScriptsPage = ({ onOpenScriptEditor }: InvestigationScriptsPageProps) => {
  const readOnly = useRemoteReadOnly();
  const { scripts: inventory, pending, inventoryError, openingScriptId, sourceError, refresh, open } = useScriptCatalog();
  const [searchTerm, setSearchTerm] = useState('');
  const [selectedScriptId, setSelectedScriptId] = useState<string | null>(null);
  const scripts = inventory ?? EMPTY_SCRIPTS;
  const loading = pending && inventory === null;
  const error = sourceError?.message ?? inventoryError;
  const errorKind = sourceError ? 'source' : inventoryError ? 'inventory' : null;
  const filteredScripts = filterScripts(scripts, searchTerm);

  const openScript = async (script: InvestigationScript) => {
    setSelectedScriptId(script.id);
    await open(script, onOpenScriptEditor);
  };

  return (
    <section className="scripts-page" aria-labelledby="scripts-title">
      <h2 id="scripts-title" className="section-heading">Scripts</h2>
      <div className="scripts-page__toolbar">
        <SearchInput
          className="scripts-page__search"
          appearance="toolbar"
          label="Search scripts"
          labelVisibility="hidden"
          placeholder="Search scripts"
          value={searchTerm}
          onValueChange={setSearchTerm}
        />
        <ActionButton type="button" variant="primary" disabled={readOnly} title={readOnly ? 'Read-only access: new scripts are disabled for this machine' : undefined} onClick={() => { onOpenScriptEditor(undefined, '', 'create'); }}>
          <Plus size={16} /> New script
        </ActionButton>
        <ActionButton type="button" onClick={() => { void refresh(); }}>
          <RefreshCw size={16} /> Refresh
        </ActionButton>
      </div>

      {error && (
        <Alert
          tone="danger"
          title={errorKind === 'source' ? 'Could not load script source' : 'Could not load scripts'}
          description={error}
          actions={<ActionButton type="button" onClick={() => {
            const selected = scripts.find(script => script.id === (sourceError?.scriptId ?? selectedScriptId));
            if (sourceError && selected) {
              void openScript(selected);
            } else {
              void refresh();
            }
          }}>Retry</ActionButton>}
        />
      )}

      {loading ? (
        <LoadingSkeleton variant="list" count={4} label="Loading scripts" />
      ) : inventoryError && inventory === null ? null : filteredScripts.length === 0 ? (
        <EmptyState density="compact" title={searchTerm ? 'No scripts match this search' : 'No scripts available'} />
      ) : (
        <div className="scripts-page__list" aria-label="Investigation scripts" aria-busy={pending || undefined}>
          <p className="scripts-page__count">{filteredScripts.length} scripts</p>
          {filteredScripts.map(script => (
            <ScriptListItem
              key={script.id}
              script={script}
              isSelected={script.id === selectedScriptId}
              loading={openingScriptId === script.id}
              onSelect={selected => { void openScript(selected); }}
            />
          ))}
        </div>
      )}
    </section>
  );
};
