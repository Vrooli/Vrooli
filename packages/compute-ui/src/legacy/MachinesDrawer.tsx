import { useCallback, useEffect, useState } from 'react';
import { DrawerShell } from './DrawerShell.js';
import { MachineListView } from './MachineListView.js';
import { LinkMachineView } from './LinkMachineView.js';
import { RentMachineView } from './RentMachineView.js';
import { RentalDetailView } from './RentalDetailView.js';
import { errorText, formatDuration, instanceName, instanceTone, instanceStateLabel, providerLabel } from './format.js';
import type { ComputeInstance, MachineEntry, MachinesDrawerProps, MachinesView } from './types.js';

function rentalEntry(instance: ComputeInstance): MachineEntry {
  const remaining = instance.state === 'INSTANCE_STATE_RUNNING' && instance.remaining_seconds > 0
    ? `${formatDuration(instance.remaining_seconds)} left` : undefined;
  return {
    id: instance.id,
    name: instanceName(instance),
    kind: 'rental',
    status: instanceStateLabel(instance.state),
    tone: instanceTone(instance.state),
    ownership: providerLabel(instance.provider) + (instance.provider === 'adopted-vps' ? ' · Existing server' : ' · Your account'),
    detail: [instance.size, instance.region].filter(Boolean).join(' · ') || instance.image,
    meta: remaining ?? (instance.state === 'INSTANCE_STATE_DESTROYED' ? 'Expired' : undefined),
  };
}

export function MachinesDrawer({
  open, onClose, initialView = 'list', initialInstanceId, machines = [], selectedMachineId,
  onSelectMachine, connect, pendingConnectRequests = 0, onLinkMachine, compute, pendingOrderStorageKey, rentalDemand,
  onCompareStart, onInspectMachine, externalLinks, bridgeLink, onRefresh, linkContent,
}: MachinesDrawerProps) {
  const [view, setView] = useState<MachinesView>(initialView);
  const [instanceId, setInstanceId] = useState(initialInstanceId ?? '');
  const [instanceTitle, setInstanceTitle] = useState('');
  const [rentTitle, setRentTitle] = useState('Rent a machine');
  const [rentals, setRentals] = useState<MachineEntry[]>([]);
  const [rentalsLoading, setRentalsLoading] = useState(false);
  const [rentalsError, setRentalsError] = useState<string>();

  useEffect(() => {
    if (!open) return;
    setView(initialInstanceId ? 'instance' : initialView);
    setInstanceId(initialInstanceId ?? '');
    setInstanceTitle('');
    setRentTitle('Rent a machine');
  }, [open, initialView, initialInstanceId]);

  const loadRentals = useCallback(async (signal?: AbortSignal) => {
    if (!compute) {
      setRentals([]);
      return;
    }
    setRentalsLoading(true);
    setRentalsError(undefined);
    try {
      const list = await compute.instances(signal);
      if (signal?.aborted) return;
      setRentals(list.map(rentalEntry));
    } catch (failure) {
      if (!signal?.aborted) {
        setRentals([]);
        setRentalsError(errorText(failure, 'Rentals could not be checked.'));
      }
    } finally {
      if (!signal?.aborted) setRentalsLoading(false);
    }
  }, [compute]);

  useEffect(() => {
    if (!open || !compute) return;
    const controller = new AbortController();
    void loadRentals(controller.signal);
    return () => { controller.abort(); };
  }, [open, compute, loadRentals]);

  const refreshAll = useCallback(() => {
    onRefresh?.();
    void loadRentals();
  }, [onRefresh, loadRentals]);

  const canLink = Boolean(connect || linkContent || onLinkMachine);
  const openLink = () => {
    if (connect || linkContent) {
      setView('link');
      return;
    }
    onLinkMachine?.();
  };
  const openRent = compute ? () => { setView('rent'); } : undefined;
  const openInstance = (id: string) => {
    setInstanceId(id);
    setInstanceTitle('');
    setView('instance');
  };
  const backToList = () => {
    setView('list');
    setInstanceId('');
    setInstanceTitle('');
    void loadRentals();
  };

  const title = view === 'link' ? 'Link a machine'
    : view === 'rent' ? rentTitle
    : view === 'instance' ? (instanceTitle || 'Rental')
    : 'Machines';

  return (
    <DrawerShell open={open} onClose={onClose} title={title} onBack={view !== 'list' ? backToList : undefined} backLabel="Machines">
      {view === 'list' && (
        <MachineListView
          machines={machines}
          rentals={rentals}
          rentalsLoading={rentalsLoading}
          rentalsError={rentalsError}
          onRetryRentals={() => { void loadRentals(); }}
          selectedMachineId={selectedMachineId}
          onSelectMachine={id => { onSelectMachine?.(id); onClose(); }}
          onOpenRental={openInstance}
          onOpenRent={openRent}
          onOpenLink={canLink ? openLink : undefined}
          onCompareStart={onCompareStart}
          externalLinks={externalLinks}
          pendingRequests={pendingConnectRequests}
        />
      )}
      {view === 'link' && (
        <LinkMachineView connect={connect} machines={machines} linkContent={linkContent} bridgeLink={bridgeLink} onRefresh={refreshAll} />
      )}
      {view === 'rent' && compute && (
        <RentMachineView
          compute={compute}
          demand={rentalDemand}
          pendingOrderStorageKey={pendingOrderStorageKey}
          onOpenInstance={openInstance}
          onOrdered={() => { void loadRentals(); onRefresh?.(); }}
          onRefresh={refreshAll}
          onTitleChange={setRentTitle}
        />
      )}
      {view === 'instance' && compute && instanceId && (
        <RentalDetailView
          compute={compute}
          instanceId={instanceId}
          onChanged={refreshAll}
          onInspectMachine={onInspectMachine ? id => { onInspectMachine(id); onClose(); } : undefined}
          onTitle={setInstanceTitle}
        />
      )}
    </DrawerShell>
  );
}
