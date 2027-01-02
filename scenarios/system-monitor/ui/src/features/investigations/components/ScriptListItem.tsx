import { FileText } from 'lucide-react';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import type { InvestigationScript } from '../../../types';
import './ScriptListItem.css';

interface ScriptListItemProps {
  script: InvestigationScript;
  isSelected: boolean;
  loading?: boolean;
  onSelect: (script: InvestigationScript) => void;
}

export const ScriptListItem = ({ script, isSelected, loading = false, onSelect }: ScriptListItemProps) => {
  const platforms = script.platforms;
  const mode = script.executionMode === 'native' ? 'Native' : 'Shell';
  const requirements = [
    script.executionMode === 'native' ? 'Runs through typed collector queries.' : 'Requires declared host tools.',
    platforms.length ? `Supported platforms: ${platforms.join(', ')}.` : undefined,
    script.source ? `Source: ${script.source}.` : undefined,
    `Author: ${script.author}.`,
    script.skipReason ? `Unavailable on this host: ${script.skipReason}` : undefined,
  ].filter(Boolean).join(' ');

  return (
    <button
      type="button"
      onClick={() => { onSelect(script); }}
      className={`script-list-item ${isSelected ? 'is-selected' : ''}`}
      aria-describedby={`script-requirements-${script.id}`}
      aria-busy={loading || undefined}
      title={requirements}
    >
      <span className="script-list-item__heading">
        <span className="script-list-item__name">
          <FileText size={16} aria-hidden="true" />
          <span>{script.name}</span>
        </span>
        <StatusBadge tone={loading ? 'primary' : 'neutral'}>{loading ? 'Opening…' : script.enabled ? 'Enabled' : 'Disabled'}</StatusBadge>
      </span>
      <span className="script-list-item__description">{script.description}</span>
      <span className="script-list-item__meta">
        <span>{script.category}</span>
        <span aria-hidden="true">·</span>
        <span>{mode}</span>
        {platforms.length > 0 && <span>{platforms.join(' · ')}</span>}
      </span>
      {script.skipReason && <span className="script-list-item__unavailable" title={script.skipReason}>{script.skipReason}</span>}
      <span id={`script-requirements-${script.id}`} className="rcl-visually-hidden">
        {requirements}
      </span>
    </button>
  );
};
