import { create } from '@bufbuild/protobuf';
import { screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { describe, expect, it, vi } from 'vitest';
import { PolicyLeverSchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { PolicyPanel } from './PolicyPanel';

const levers = [create(PolicyLeverSchema, { key: 'enforce', value: 'advisory' })];

describe('PolicyPanel', () => {
  it('keeps policy recovery in the released danger alert until readback is acknowledged', async () => {
    const user = userEvent.setup();
    const onRefresh = vi.fn();
    const onAcknowledgeReadback = vi.fn();
    const { container } = render(<PolicyPanel
      levers={levers}
      isSaving={false}
      error="Readback did not confirm the write."
      outcomeUnknown={{ key: 'enforce', requestedValue: 'on', currentValue: 'advisory', readbackError: null }}
      onSave={vi.fn()}
      onRefresh={onRefresh}
      onAcknowledgeReadback={onAcknowledgeReadback}
    />);

    const alert = screen.getByRole('alert');
    expect(alert).toHaveAttribute('data-rcl-alert');
    expect(alert).toHaveAttribute('data-tone', 'danger');
    expect(alert).toHaveTextContent('Policy update needs review');
    expect(alert).toHaveTextContent('Requested on.');
    expect(alert).toHaveTextContent('Current advisory. Review before another change.');
    expect(alert).toHaveTextContent('Readback did not confirm the write.');
    expect((await axe.run(container)).violations).toEqual([]);

    await user.click(screen.getByRole('button', { name: 'Refresh' }));
    await user.click(screen.getByRole('button', { name: 'Acknowledge readback' }));
    expect(onRefresh).toHaveBeenCalledOnce();
    expect(onAcknowledgeReadback).toHaveBeenCalledOnce();
  });
});
