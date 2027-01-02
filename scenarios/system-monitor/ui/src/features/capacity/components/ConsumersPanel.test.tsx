import { describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { ConsumersPanel } from './ConsumersPanel';
import { GiB, consumer, consumersResponse } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

const noop = () => undefined;

describe('ConsumersPanel', () => {
  it('reads the totals in one sentence and names the units leading on CPU and tasks', () => {
    const busy = consumer({ kind: 'resource', name: 'ollama', cpuMillis: 3400n });
    const wide = consumer({ scope: '/w', kind: 'agent', name: 'session-a', tasks: 812n });
    const { container } = render(<ConsumersPanel
      consumers={consumersResponse({
        units: 12, claiming: 2, totalMemoryBytes: 14n * GiB, totalCpuMillis: 3400n, totalTasks: 900n,
        mostCpu: busy, mostTasks: wide, consumers: [busy, wide],
      })}
      order="memory" onOrderChange={noop} isLoading={false}
    />);

    expect(container.querySelector('.consumers__totals')).toHaveTextContent('12 units hold 14.0 GiB of memory that cannot be dropped, use 3.4 cores and run 900 tasks; 2 hold claims.');
    expect(container.querySelector('.consumers__leaders')).toHaveTextContent('Most CPU: resource:ollama, 3.4 cores.Most tasks: agent:session-a, 812.');
    expectNoMissingValueText(container);
  });

  it('says so when no unit uses CPU or runs tasks, and when nothing holds a claim', () => {
    const { container } = render(<ConsumersPanel
      consumers={consumersResponse({ units: 1, claiming: 0, consumers: [consumer()] })}
      order="memory" onOrderChange={noop} isLoading={false}
    />);
    expect(container.querySelector('.consumers__totals')).toHaveTextContent('1 unit holds 0 B of memory that cannot be dropped, use 0.0 cores and run 0 tasks; none holds a claim.');
    expect(container.querySelector('.consumers__leaders')).toHaveTextContent('Most CPU: none measured.Most tasks: none measured.');
  });

  it('shows a unit with its memory, cache, swap, CPU, tasks and what its claims reserve', async () => {
    const unit = consumer({ kind: 'resource', name: 'ollama', memoryBytes: 8n * GiB, cacheBytes: 2n * GiB, swapBytes: 0n, cpuMillis: 1500n, tasks: 33n, claims: 1, claimed: { vram: 8n * GiB } });
    const { container } = render(<ConsumersPanel consumers={consumersResponse({ units: 1, consumers: [unit] })} order="memory" onOrderChange={noop} isLoading={false} />);

    const row = screen.getByText('resource:ollama').closest('li');
    if (!row) throw new Error('unit row missing');
    expect(row.querySelector('.consumers__detail')).toBeNull();
    await userEvent.setup().click(within(row).getByText(/^(resource:ollama|other:stranger)$/));
    await within(row).findByText('Cache');
    const figure = (name: string) => within(row).getByText(name)
      .closest('[data-rcl-description-list-row]')
      ?.querySelector('[data-rcl-description-list-value]');
    expect(row.querySelector('[data-rcl-description-list]')).toBeInTheDocument();
    expect(figure('Memory')).toHaveTextContent('8.00 GiB');
    expect(figure('Cache')).toHaveTextContent('2.00 GiB');
    expect(figure('Swap')).toHaveTextContent('0 B');
    expect(figure('CPU')).toHaveTextContent('1.5 cores');
    expect(figure('Tasks')).toHaveTextContent('33');
    expect((await axe.run(container)).violations).toEqual([]);
    expect(row).toHaveTextContent('reserves 8.00 GiB GPU memory');
    expectNoMissingValueText(container);
  });

  it('reads an unread figure as not read, never as zero', async () => {
    const unit = consumer({ kind: 'other', name: 'stranger', tasks: -1n, memoryBytes: -1n, cacheBytes: -1n, swapBytes: -1n, cpuMillis: -1n });
    const { container } = render(<ConsumersPanel consumers={consumersResponse({ units: 1, consumers: [unit] })} order="memory" onOrderChange={noop} isLoading={false} />);

    const row = screen.getByText('other:stranger').closest('li');
    if (!row) throw new Error('unit row missing');
    expect(row.querySelector('.consumers__detail')).toBeNull();
    await userEvent.setup().click(within(row).getByText(/^(resource:ollama|other:stranger)$/));
    await within(row).findByText('Cache');
    for (const name of ['Memory', 'Cache', 'Swap', 'CPU', 'Tasks']) {
      const value = within(row).getByText(name)
        .closest('[data-rcl-description-list-row]')
        ?.querySelector('[data-rcl-description-list-value]');
      expect(value).toHaveTextContent(/^not read$/);
    }
    expect(row.querySelectorAll('.consumers__unread')).toHaveLength(5);
    expect(row).not.toHaveTextContent('-1');
    expect(row).not.toHaveTextContent(/\b0 B\b/);
    expect(row).toHaveTextContent('no claim');
    expectNoMissingValueText(container);
  });

  it('adds the first eight characters of the instance only where two shown units share a name', () => {
    const first = consumer({ scope: '/1', kind: 'agent', name: 'claude-code', instance: '150ddb11aabbccdd' });
    const second = consumer({ scope: '/2', kind: 'agent', name: 'claude-code', instance: '9f8e7d6c5b4a3210' });
    const alone = consumer({ scope: '/3', kind: 'scenario', name: 'system-monitor', instance: 'abcdef012345' });
    render(<ConsumersPanel consumers={consumersResponse({ units: 3, mostTasks: first, consumers: [first, second, alone] })} order="memory" onOrderChange={noop} isLoading={false} />);

    expect(screen.getAllByText('agent:claude-code (150ddb11)')).not.toHaveLength(0);
    expect(screen.getByText('agent:claude-code (9f8e7d6c)')).toBeInTheDocument();
    expect(screen.getByText('scenario:system-monitor')).toBeInTheDocument();
    expect(screen.queryByText(/abcdef01/)).not.toBeInTheDocument();
  });

  it('shows the top units and folds the rest, saying how many the engine did not list', async () => {
    const user = userEvent.setup();
    const units = Array.from({ length: 11 }, (_, index) => consumer({ scope: `/u${String(index)}`, name: `unit-${String(index)}` }));
    const { container } = render(<ConsumersPanel consumers={consumersResponse({ units: 50, consumers: units })} order="memory" onOrderChange={noop} isLoading={false} />);

    const folded = screen.getByText('Show 3 more units').closest('details');
    expect(folded).not.toHaveAttribute('open');
    expect(container.querySelectorAll('.consumers__unit')).toHaveLength(8);

    expect(screen.getByText('39 more units rank lower and are not listed.')).toBeInTheDocument();
    await user.click(screen.getByText('Show 3 more units'));
    expect(folded).toHaveAttribute('open');
    await screen.findByText('scenario:unit-10');
  });

  it('keeps the memory breakdown fixed when CPU leaders differ', () => {
    const sample = consumersResponse({ units: 2, totalMemoryBytes: 9n * GiB,
      consumers: [consumer({ name: 'model', memoryBytes: 8n * GiB, claims: 1 })],
      rankings: [{ sort: 'cpu', consumers: [consumer({ name: 'builder', memoryBytes: GiB, cpuMillis: 1250n })] }] });
    const { container } = render(<ConsumersPanel consumers={sample} order="cpu" onOrderChange={noop} isLoading={false} />);
    expect(container.querySelector('.consumers__name')).toHaveTextContent('builder');
    expect(container.querySelector('.record-card--lead')).toHaveTextContent('With claims 8.00 GiB');
    expect(container.querySelector('.record-card--lead')).toHaveTextContent('Unlisted 1.00 GiB');
  });

  it('compares CPU with the CPU claim even when the unit has ample reserved RAM', () => {
    const unit = consumer({ cpuMillis: 1025n, claims: 2, claimed: { cpu: 1000n, ram: 8n * GiB } });
    const { container } = render(<ConsumersPanel consumers={consumersResponse({ sort: 'cpu', units: 1, consumers: [unit] })} order="cpu" onOrderChange={noop} isLoading={false} />);
    const row = container.querySelector('.record-row');
    expect(row).toHaveTextContent('1.025 cores');
    expect(row).toHaveTextContent('0.025 cores over');
    expect(row).not.toHaveTextContent('GiB reserved');
  });

  it('orders the units by what the reader chooses, through the engine', async () => {
    const user = userEvent.setup();
    const onOrderChange = vi.fn();
    render(<ConsumersPanel consumers={consumersResponse({ units: 1, consumers: [consumer()] })} order="cpu" onOrderChange={onOrderChange} isLoading={false} />);

    const group = screen.getByRole('group', { name: 'Order units by' });
    expect(within(group).getByRole('button', { name: 'CPU' })).toHaveAttribute('aria-pressed', 'true');
    expect(within(group).getByRole('button', { name: 'Memory' })).toHaveAttribute('aria-pressed', 'false');
    await user.click(within(group).getByRole('button', { name: 'Tasks' }));
    expect(onOrderChange).toHaveBeenCalledWith('tasks');
  });

  it('keeps unlisted memory separate and scopes reservations to the resource being compared', async () => {
    const user = userEvent.setup();
    const { container } = render(<ConsumersPanel consumers={consumersResponse({
      units: 4, claiming: 2, totalMemoryBytes: 10n * GiB, consumers: [
        consumer({ scope: '/a', name: 'gpu', memoryBytes: 4n * GiB, claims: 1, claimed: { vram: 2n * GiB } }),
        consumer({ scope: '/b', name: 'worker', memoryBytes: 2n * GiB }),
        consumer({ scope: '/c', name: 'model', memoryBytes: -1n, claims: 1, claimed: { ram: GiB } }),
      ],
    })} order="memory" onOrderChange={noop} isLoading={false} />);
    const key = container.querySelector('.record-key');
    expect(key).toHaveTextContent('With claims 4.00 GiB');
    expect(key).toHaveTextContent('No claims 2.00 GiB');
    expect(key).toHaveTextContent('Unlisted 4.00 GiB');
    expect(screen.getByText('scenario:gpu').closest('summary')?.querySelector('i')).toBeNull();
    expect(screen.getByText('scenario:model').closest('summary')?.querySelector('i')).toHaveStyle({ left: '25%' });
    await user.click(screen.getByRole('button', { name: 'No claims' }));
    expect(screen.queryByText('scenario:gpu')).not.toBeInTheDocument();
    await user.click(screen.getByText('scenario:worker'));
    expect(screen.getByText('/b')).toBeVisible();
    expect(key).toHaveTextContent('Unlisted 4.00 GiB');
  });

  it('says plainly when the host has no units', () => {
    render(<ConsumersPanel consumers={consumersResponse({ units: 0 })} order="memory" onOrderChange={noop} isLoading={false} />);
    expect(screen.getByText('No units were found on this host.')).toBeInTheDocument();
  });
});
