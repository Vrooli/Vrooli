import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { ModalsContainer } from '../../features/investigations/modals/ModalsContainer';
import { CollapsibleSection } from './CollapsibleSection';
import { TimeRangePicker } from '../../features/logs/components/TimeRangePicker';
import { parseMetricsResponse } from '../api/current-metrics-contract';
import { create } from '@bufbuild/protobuf';
import { ScriptExecutionSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';
import { ScriptExecutionStatus } from '../../types';
import { ScriptResultsModal } from '../../features/investigations/modals/ScriptResultsModal';

describe('small shared surfaces', () => {
  it('renders the modal coordinator closed state', () => {
    render(<ModalsContainer modalState={{ reportModal: { isOpen: false, loading: false }, scriptEditor: { isOpen: false, mode: 'view' }, scriptResults: { isOpen: false } }} onCloseScriptEditor={() => undefined} onCloseScriptResults={() => undefined} onExecuteScript={() => Promise.resolve()} executionOutcomeUnknown={false} onAcknowledgeExecutionOutcome={() => undefined} />);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('requires a history check before retrying an unconfirmed script run', () => {
    const acknowledge = vi.fn();
    render(<ScriptResultsModal
      isOpen
      execution={create(ScriptExecutionSchema, { scriptId: 'disk-check', executionId: 'pending-1', status: ScriptExecutionStatus.RUNNING })}
      onClose={() => undefined}
      outcomeUnknown
      onAcknowledgeOutcome={acknowledge}
    />);
    expect(screen.getByRole('alert')).toHaveTextContent('Check recent runs before starting another');
    expect(screen.getByText('Outcome unknown')).toBeInTheDocument();
    expect(screen.queryByText(/Execution ID: pending-1/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'I checked run history; allow another run' }));
    expect(acknowledge).toHaveBeenCalledOnce();
  });

  it('parses current metrics through the canonical protobuf contract', () => {
    expect(parseMetricsResponse({ cpu: { state: { measured: 12 } } })).toBeDefined();
  });

  it('keeps collapsible search named and removes its controls when closed', () => {
    const onSearch = vi.fn();
    render(<CollapsibleSection title="Scripts" count={2} search={{ label: 'Search scripts', placeholder: 'Search scripts...', value: '', onChange: onSearch }}>
      <div>Script inventory</div>
    </CollapsibleSection>);

    const toggle = screen.getByRole('button', { name: /Scripts/ });
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByRole('searchbox', { name: 'Search scripts' })).toBeInTheDocument();
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search scripts' }), { target: { value: 'disk' } });
    expect(onSearch).toHaveBeenCalledWith('disk');

    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('searchbox', { name: 'Search scripts' })).not.toBeInTheDocument();
    const content = document.getElementById(toggle.getAttribute('aria-controls') ?? '');
    const region = content?.querySelector('[data-collapsible-region]');
    expect(region).toHaveAttribute('aria-hidden', 'true');
    expect(region).toBeEmptyDOMElement();
  });

  it('forwards time range edits', () => {
    const onRange = vi.fn();
    render(<TimeRangePicker since="1h" until="now" onChange={onRange} />);
    fireEvent.change(screen.getByDisplayValue('1h'), { target: { value: '2h' } });
    fireEvent.change(screen.getByDisplayValue('now'), { target: { value: 'later' } });
    expect(onRange).toHaveBeenNthCalledWith(1, { since: '2h' });
    expect(onRange).toHaveBeenNthCalledWith(2, { until: 'later' });
  });
});
