// DOC: docs/concepts/ARCHITECTURE.md#machine-selection-and-remote-presence
//
// One menu, and the app has a fleet. The control sets the subject of every
// panel below it, so it carries three things a native <select> cannot:
// reachability per row, the grant the caller holds on each machine, and the
// entry point for linking a new one. "Add a machine…" lives here deliberately —
// if linking is only reachable from vrooli-bridge, every app that wants a
// second machine inherits a detour through an app the user has no other reason
// to open.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, Check, Plus, Layers } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { Popover, PopoverContent, PopoverTrigger } from '@vrooli/react-component-library/Popover/1';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import { describeMachine, sortMachinesForPicker } from '../presence';
import type { Machine } from '../../../types';
import './MachinePicker.css';
import './machine-presence.css';

interface MachinePickerProps {
  machines: Machine[];
  selectedMachineID: string;
  onSelectMachine: (machineID: string) => void;
  onFleet?: () => void;
  onAddMachine?: () => void;
}

export const MachinePicker = ({
  machines,
  selectedMachineID,
  onSelectMachine,
  onFleet,
  onAddMachine
}: MachinePickerProps) => {
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const listRef = useRef<HTMLDivElement | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);

  // Closing returns focus to the control that opened the menu; otherwise a
  // keyboard reader who presses Escape is left with focus on nothing.
  const close = useCallback(() => {
    setOpen(false);
    triggerRef.current?.focus();
  }, []);

  const ordered = useMemo(() => sortMachinesForPicker(machines), [machines]);
  const selected = ordered.find(machine => machine.id === selectedMachineID);
  const selectedName = selected?.name ?? (selectedMachineID || 'This machine');
  const selectedPresence = selected ? describeMachine(selected) : null;

  useEffect(() => {
    if (!open) return;
    const frame = window.requestAnimationFrame(() => {
      const active = listRef.current?.querySelector<HTMLElement>('[data-active="true"]');
      active?.focus();
    });
    return () => { window.cancelAnimationFrame(frame); };
  }, [open, activeIndex]);

  if (ordered.length === 0) {
    return null;
  }

  const choose = (machineID: string) => {
    onSelectMachine(machineID);
    close();
  };

  const handleListKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      setActiveIndex(prev => (prev + 1) % ordered.length);
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      setActiveIndex(prev => (prev - 1 + ordered.length) % ordered.length);
    } else if (event.key === 'Home') {
      event.preventDefault();
      setActiveIndex(0);
    } else if (event.key === 'End') {
      event.preventDefault();
      setActiveIndex(ordered.length - 1);
    }
  };

  const handlePopoverKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    // Popover owns Escape dismissal; restore focus only for this keyboard path.
    // Pointer dismissal must leave focus with the control the user clicked.
    if (event.key === 'Escape') triggerRef.current?.focus();
  };

  return (
    <Popover open={open} onOpenChange={setOpen} placement="bottom-start" restoreFocus={false}>
      <PopoverTrigger asChild>
        <Button
          ref={triggerRef}
          type="button"
          className="machine-picker__trigger"
          data-testid="machine-picker"
          data-remote={selectedPresence && !selectedPresence.isLocal ? 'true' : 'false'}
          aria-label={`Machine: ${selectedName}${selected ? '' : ', not in the current list'}${selectedPresence && !selectedPresence.isLocal ? ', remote' : ''}. Change the machine this app is reading.`}
          variant="secondary"
          size="sm"
          shape="square"
          onClick={() => {
            // Open onto the current selection, so the first arrow key moves
            // from where the reader already is.
            const index = ordered.findIndex(machine => machine.id === selectedMachineID);
            setActiveIndex(index >= 0 ? index : 0);
          }}
        >
          <span className="machine-picker__name">{selectedName}</span>
          {selectedPresence && !selectedPresence.isLocal && <StatusBadge>Remote</StatusBadge>}
          <ChevronDown size={13} aria-hidden="true" className="machine-picker__caret" />
        </Button>
      </PopoverTrigger>

      <PopoverContent
        className="machine-picker__menu"
        aria-label="Choose a machine"
        initialFocus="none"
        onKeyDown={handlePopoverKeyDown}
      >
          <div className="machine-picker__eyebrow">Viewing</div>

          {/* The listbox is exactly the options and nothing else: a wrapper
              between it and its options, or the linking button inside it,
              would break the relationship assistive tech relies on.
              The list scrolls; the linking action does not — a fleet large
              enough to scroll is exactly the case where "Add a machine…" must
              not scroll out of reach. */}
          <div
            ref={listRef}
            className="machine-picker__options"
            role="listbox"
            aria-label="Machine"
            onKeyDown={handleListKeyDown}
          >
          {ordered.map((machine, index) => {
            const presence = describeMachine(machine);
            const isSelected = machine.id === selectedMachineID;
            return (
              <Button
                key={machine.id || 'local'}
                type="button"
                role="option"
                aria-selected={isSelected}
                tabIndex={index === activeIndex ? 0 : -1}
                data-active={index === activeIndex}
                data-tone={presence.tone}
                className="machine-picker__option"
                onClick={() => { choose(machine.id); }}
                onFocus={() => { setActiveIndex(index); }}
                variant="ghost"
                size="sm"
                density="compact"
                shape="square"
              >
                <span className="machine-picker__option-body">
                  <span className="machine-picker__option-name">{machine.name}</span>
                  <span className="machine-picker__option-meta">{presence.meta}</span>
                </span>
                {isSelected ? (
                  <Check size={14} aria-hidden="true" className="machine-picker__check" />
                ) : presence.grantLabel ? (
                  <StatusBadge>{presence.grantLabel}</StatusBadge>
                ) : null}
              </Button>
            );
          })}
          </div>

          {ordered.some(machine => machine.remote_unavailable) && <p role="status">Linked machines unavailable. Check Bridge and refresh Fleet.</p>}
          {onFleet && <Button type="button" className="machine-picker__add" variant="ghost" size="sm" density="compact" shape="square"
            onClick={() => { setOpen(false); onFleet(); }}>
            <Layers size={14} aria-hidden="true" />View fleet
          </Button>}
          {onAddMachine && (
            <Button
              type="button"
              className="machine-picker__add"
              data-testid="add-machine"
              onClick={() => { setOpen(false); onAddMachine(); }}
              variant="ghost"
              size="sm"
              density="compact"
              shape="square"
            >
              <Plus size={14} aria-hidden="true" />
              Add a machine&hellip;
            </Button>
          )}
      </PopoverContent>
    </Popover>
  );
};
