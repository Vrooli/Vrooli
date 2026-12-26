import { ArrowRight, ArrowUpRight, CalendarClock, Check, ChevronRight, Laptop, Layers, Plus, RefreshCw, Server } from 'lucide-react';
import type { MachineEntry, ScenarioLink } from './types.js';

interface MachineListViewProps {
  machines: MachineEntry[];
  rentals: MachineEntry[];
  rentalsLoading: boolean;
  rentalsError?: string;
  onRetryRentals?: () => void;
  selectedMachineId?: string;
  onSelectMachine?: (id: string) => void;
  onOpenRental: (id: string) => void;
  onOpenRent?: () => void;
  onOpenLink?: () => void;
  onCompareStart?: () => void;
  externalLinks?: ScenarioLink[];
  pendingRequests?: number;
}

function MachineRow({ entry, selected, onOpen }: { entry: MachineEntry; selected: boolean; onOpen: () => void }) {
  const Icon = entry.kind === 'local' ? Laptop : Server;
  const subtitle = [entry.ownership, entry.detail, entry.meta].filter(Boolean).join(' · ');
  return (
    <button type="button" className="cu-machine" data-kind={entry.kind} data-selected={selected || undefined} onClick={onOpen}>
      <Icon size={20} aria-hidden="true" />
      <span className="cu-machine__body">
        <strong>{entry.name}</strong>
        <small>{subtitle || entry.platform || entry.status}</small>
      </span>
      <span className="cu-machine__meta">
        {entry.status && !selected && <span className="cu-chip" data-tone={entry.tone ?? 'muted'}>{entry.status}</span>}
        {selected ? <Check size={16} aria-hidden="true" /> : <ChevronRight size={16} aria-hidden="true" />}
      </span>
    </button>
  );
}

export function MachineListView({
  machines, rentals, rentalsLoading, rentalsError, onRetryRentals, selectedMachineId,
  onSelectMachine, onOpenRental, onOpenRent, onOpenLink, onCompareStart, externalLinks, pendingRequests = 0,
}: MachineListViewProps) {
  return (
    <div className="cu-list">
      {machines.map(entry => (
        <MachineRow key={entry.kind + ':' + (entry.id || 'local')} entry={entry} selected={entry.id === selectedMachineId && entry.kind !== 'rental'}
          onOpen={() => onSelectMachine?.(entry.id)} />
      ))}

      {rentalsLoading && <p className="cu-muted" role="status">Checking rentals…</p>}
      {rentalsError && (
        <div className="cu-inline-error" role="alert">
          <span>{rentalsError}</span>
          {onRetryRentals && <button type="button" onClick={onRetryRentals}><RefreshCw size={13} aria-hidden="true" />Retry</button>}
        </div>
      )}
      {rentals.map(entry => (
        <MachineRow key={'rental:' + entry.id} entry={entry} selected={entry.id === selectedMachineId}
          onOpen={() => onOpenRental(entry.id)} />
      ))}

      {onOpenRent && (
        <section className="cu-cloudhero" aria-label="Rent compute">
          <Layers size={34} aria-hidden="true" />
          <div>
            <strong>Need more room?</strong>
            <p>Rent a server for a few hours or days. Choose when it is deleted.</p>
          </div>
          <button type="button" className="cu-primary" onClick={onOpenRent}>
            Rent a machine <ArrowRight size={15} aria-hidden="true" />
          </button>
        </section>
      )}

      {onOpenLink && (
        <button type="button" className="cu-rowlink" onClick={onOpenLink}>
          <Plus size={16} aria-hidden="true" />
          <span>Link an existing machine · Free</span>
          {pendingRequests > 0 && <span className="cu-chip" data-tone="warn">{pendingRequests} waiting</span>}
        </button>
      )}

      {onCompareStart && (
        <button type="button" className="cu-rowlink" onClick={onCompareStart}>
          <CalendarClock size={16} aria-hidden="true" />
          <span>Compare start times</span>
        </button>
      )}

      {externalLinks?.filter(link => link.url).map(link => (
        <a key={link.label} className="cu-rowlink cu-rowlink--external" href={link.url} target="_blank" rel="noopener noreferrer">
          <ArrowUpRight size={16} aria-hidden="true" />
          <span>{link.label}</span>
        </a>
      ))}
    </div>
  );
}
