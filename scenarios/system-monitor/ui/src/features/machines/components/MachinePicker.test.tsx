import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders } from '../../../test-utils/renderWithProviders';
import { MachinePicker } from './MachinePicker';
import type { Machine } from '../../../types';

const fleet: Machine[] = [
  { id: '', name: 'This machine', os: 'linux', arch: 'x86_64', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' },
  { id: 'mini', name: 'minimouse', os: 'darwin', arch: 'amd64', online: true, heartbeat_fresh: true, heartbeat_age_seconds: 8, dispatchable: true, status: 'online', grant_level: 'operate', scopes: ['*:read', '*:write'] },
  { id: 'swarm', name: 'swarminator', os: 'linux', arch: 'amd64', online: false, heartbeat_fresh: false, heartbeat_age_seconds: 639479, dispatchable: false, status: 'offline', readiness: [{ identity: 'heartbeat_fresh', passed: false }] }
];

const renderPicker = (overrides: Partial<React.ComponentProps<typeof MachinePicker>> = {}) => {
  const props = {
    machines: fleet,
    selectedMachineID: '',
    onSelectMachine: vi.fn(),
    onAddMachine: vi.fn(),
    ...overrides
  };
  renderWithProviders(<MachinePicker {...props} />);
  return props;
};

describe('MachinePicker', () => {
  it('shows reachability and grant per row, so choosing is an informed choice', () => {
    renderPicker();
    fireEvent.click(screen.getByTestId('machine-picker'));

    const listbox = screen.getByRole('listbox', { name: 'Machine' });
    const options = within(listbox).getAllByRole('option');
    expect(options.map(option => option.querySelector('[data-control-slot="label"]')?.textContent)).toEqual([
      'This machinelinux · x86_64',
      'minimousedarwin · amd64 · 8s agooperate',
      'swarminatornot responding · 7d agono actions'
    ]);
    expect(screen.getByText('operate').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'neutral');
  });

  it('keeps a machine that cannot answer choosable rather than hiding it', () => {
    const { onSelectMachine } = renderPicker();
    fireEvent.click(screen.getByTestId('machine-picker'));
    // Hiding it reads as "deleted" and sends people looking for it; disabling
    // it hides the reason. It is dimmed, labelled, and still selectable.
    fireEvent.click(screen.getByRole('option', { name: /swarminator/ }));
    expect(onSelectMachine).toHaveBeenCalledWith('swarm');
  });

  it('puts only options inside the listbox', () => {
    renderPicker();
    fireEvent.click(screen.getByTestId('machine-picker'));
    const listbox = screen.getByRole('listbox', { name: 'Machine' });
    // "Add a machine…" is a command, not a machine. Inside the listbox it
    // would be announced as a fourth machine to view.
    expect(within(listbox).queryByTestId('add-machine')).not.toBeInTheDocument();
    expect(screen.getByTestId('add-machine')).toBeInTheDocument();
  });

  it('opens onto the current selection and moves with the arrow keys', async () => {
    renderPicker({ selectedMachineID: 'mini' });
    const trigger = screen.getByTestId('machine-picker');
    fireEvent.click(trigger);

    expect(trigger).toHaveAttribute('aria-haspopup', 'dialog');
    await waitFor(() => expect(screen.getByRole('option', { name: /minimouse/ })).toHaveFocus());
    fireEvent.keyDown(screen.getByRole('listbox', { name: 'Machine' }), { key: 'ArrowDown' });
    await waitFor(() => expect(screen.getByRole('option', { name: /swarminator/ })).toHaveFocus());
    fireEvent.keyDown(screen.getByRole('listbox', { name: 'Machine' }), { key: 'ArrowDown' });
    await waitFor(() => expect(screen.getByRole('option', { name: /This machine/ })).toHaveFocus());
  });

  it('returns focus to the control after Escape', async () => {
    renderPicker();
    const trigger = screen.getByTestId('machine-picker');
    fireEvent.click(trigger);
    fireEvent.keyDown(screen.getByRole('listbox', { name: 'Machine' }), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(trigger).toHaveFocus();
  });

  it('keeps focus on the control that dismisses the menu from outside', async () => {
    renderPicker();
    const trigger = screen.getByTestId('machine-picker');
    const outside = document.createElement('button');
    document.body.append(outside);
    const focusTrigger = vi.spyOn(trigger, 'focus');

    fireEvent.click(trigger);
    outside.focus();
    fireEvent.pointerDown(outside);

    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(outside).toHaveFocus();
    expect(focusTrigger).not.toHaveBeenCalled();
    outside.remove();
  });

  it('wraps at both ends and jumps with Home and End', async () => {
    renderPicker();
    fireEvent.click(screen.getByTestId('machine-picker'));
    const listbox = screen.getByRole('listbox', { name: 'Machine' });

    fireEvent.keyDown(listbox, { key: 'ArrowUp' });
    await waitFor(() => expect(screen.getByRole('option', { name: /swarminator/ })).toHaveFocus());
    fireEvent.keyDown(listbox, { key: 'Home' });
    await waitFor(() => expect(screen.getByRole('option', { name: /This machine/ })).toHaveFocus());
    fireEvent.keyDown(listbox, { key: 'End' });
    await waitFor(() => expect(screen.getByRole('option', { name: /swarminator/ })).toHaveFocus());
    // A key with no binding must not move the selection.
    fireEvent.keyDown(listbox, { key: 'a' });
    expect(screen.getByRole('option', { name: /swarminator/ })).toHaveFocus();
  });

  it('renders nothing when there are no machines at all', () => {
    renderWithProviders(<MachinePicker machines={[]} selectedMachineID="" onSelectMachine={vi.fn()} />);
    expect(screen.queryByTestId('machine-picker')).not.toBeInTheDocument();
  });

  it('omits the linking row when the host offers no way to link', () => {
    renderPicker({ onAddMachine: undefined });
    fireEvent.click(screen.getByTestId('machine-picker'));
    expect(screen.queryByTestId('add-machine')).not.toBeInTheDocument();
  });

  it('keeps an unknown selected subject visible', () => {
    renderPicker({ selectedMachineID: 'retired' });
    expect(screen.getByTestId('machine-picker')).toHaveTextContent('retired');
    expect(screen.getByTestId('machine-picker')).toHaveAccessibleName(/not in the current list/);
  });

  it('closes and reports the choice when a row is clicked', async () => {
    const { onSelectMachine } = renderPicker();
    fireEvent.click(screen.getByTestId('machine-picker'));
    fireEvent.click(screen.getByRole('option', { name: /minimouse/ }));
    expect(onSelectMachine).toHaveBeenCalledWith('mini');
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(screen.getByTestId('machine-picker')).toHaveFocus();
  });

  it('closes before handing off to the linking action', async () => {
    const { onAddMachine } = renderPicker();
    const trigger = screen.getByTestId('machine-picker');
    const focusTrigger = vi.spyOn(trigger, 'focus');
    fireEvent.click(screen.getByTestId('machine-picker'));
    fireEvent.click(screen.getByTestId('add-machine'));
    expect(onAddMachine).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(focusTrigger).not.toHaveBeenCalled();
  });

  it('names the machine in view without being opened', () => {
    renderPicker({ selectedMachineID: 'mini' });
    expect(screen.getByTestId('machine-picker')).toHaveTextContent('minimouse');
    expect(screen.getByTestId('machine-picker')).toHaveAttribute('data-remote', 'true');
    expect(screen.getByTestId('machine-picker')).toHaveAccessibleName(/minimouse, remote/);
    expect(screen.getByText('Remote').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'neutral');
  });
});
