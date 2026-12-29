import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import type { MetricsResponse } from '../../types';
import { describe, expect, it, vi } from 'vitest';
import { screen, fireEvent, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { AgentHandoff } from './AgentHandoff';

describe('Agent handoff', () => {
  it('hands off the selected historical interval without a rolling window or process identity', () => {
    const start = Date.parse('2026-12-15T05:00:00Z');
    render(<AgentHandoff interval={{ start, end: start + 3600000 }} />);
    fireEvent.click(screen.getByRole('button', { name: 'Ask an agent about this hour' }));
    const text = screen.getByRole<HTMLTextAreaElement>('textbox').value;
    for (const rank of ['cpu_seconds', 'rss']) {
      expect(text).toContain('system-monitor metrics process-timeline --start-utc 2026-12-15T05:00:00.000Z --end-utc 2026-12-15T06:00:00.000Z --rank ' + rank + ' --top 5 --json');
    }
    expect(text).not.toMatch(/--owner|--window/);
    expect(screen.queryByText('Quick start')).toBeNull();
  });

  it('anchors the agent to the alert time and warns about incomplete coverage', () => {
    const alertAt = Date.parse('2026-12-15T05:00:00Z');
    render(<AgentHandoff interval={{ start: alertAt - 900000, end: alertAt + 900000, alertAt }} />);
    fireEvent.click(screen.getByRole('button', { name: 'Ask an agent' }));
    const text = screen.getByRole<HTMLTextAreaElement>('textbox').value;
    expect(text).toContain('An alert opened at 2026-12-15T05:00:00.000Z');
    expect(text).toContain('report partial coverage');
    expect(text).toContain('--start-utc 2026-12-15T04:45:00.000Z --end-utc 2026-12-15T05:15:00.000Z');
    expect(text).not.toMatch(/--owner|--window/);
  });

  it('opens a read-only free-space prompt from storage without copying machine data', () => {
    render(<AgentHandoff storageContext />);
    fireEvent.click(screen.getByRole('button', { name: 'Ask an agent about space' }));
    const text = screen.getByRole<HTMLTextAreaElement>('textbox').value;
    expect(text).toContain('system-monitor metrics storage --json');
    expect(text).not.toMatch(/--scan-depth|--include-files|--mount/);
    expect(text).toContain('Do not list file paths');
  });

  it.each([
    ['Slowdown prompt', 'system-monitor metrics process-timeline'],
    ['Storage prompt', 'system-monitor metrics storage --json'],
    ['Job fit prompt', 'system-monitor capacity check'],
    ['Get the agent skill', 'name: vega-machine-check'],
  ])('opens %s from Quick start without running anything', (name, instruction) => {
    render(<AgentHandoff />);
    const click = (label: string) => fireEvent.click(screen.getByRole('button', { name: label }));
    expect(screen.queryByRole('dialog')).toBeNull();
    click('Quick start');
    for (const route of ['History', 'Incidents', 'Workloads', 'Plan']) {
      expect(screen.getByRole('link', { name: route })).toHaveAttribute('href', '/' + route.toLowerCase());
    }
    click(name);
    expect(screen.getByRole('button', { pressed: true })).toHaveFocus();
    const text = screen.getByRole<HTMLTextAreaElement>('textbox').value;
    expect(text).toContain(instruction);
    expect(text).toContain('Do not start jobs');
  });

  it('keeps the contextual job preview separate from onboarding', () => {
    render(<AgentHandoff jobCommand="system-monitor capacity check --cpu-millis 1750" />);
    expect(screen.queryByText('Quick start')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Ask an agent to recheck' }));
    expect(screen.getByRole<HTMLTextAreaElement>('textbox').value).toContain('--cpu-millis 1750');
  });

  it('keeps the exact instructions available when copying fails and resets feedback on task change', async () => {
    const previous = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
    const writeText = vi.fn<(value: string) => Promise<void>>().mockRejectedValueOnce(new Error('denied')).mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    try {
      render(<AgentHandoff />);
      const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));
      click('Ask a coding agent');
      await waitFor(() => { expect(screen.getByRole('button', { name: 'Close dialog' })).toHaveFocus(); });
      click('Copy prompt');
      expect(await screen.findByText(/press Ctrl\+C/)).toBeVisible();
      const text = screen.getByRole<HTMLTextAreaElement>('textbox');
      expect(text).toHaveValue(writeText.mock.calls[0]?.[0]);
      expect(text).toHaveFocus();
      expect([text.selectionStart, text.selectionEnd]).toEqual([0, text.value.length]);
      expect(writeText).toHaveBeenCalledWith(expect.stringContaining('system-monitor metrics process-timeline'));
      click('Job fit');
      expect(screen.queryByText(/press Ctrl\+C/)).toBeNull();
      click('Copy prompt');
      expect(await screen.findByText('Copied')).toBeVisible();
      expect(writeText).toHaveBeenLastCalledWith(expect.stringContaining('vrooli capacity usage --json'));
      click('Skill');
      expect(screen.queryByText('Copied')).toBeNull();
      click('Copy skill');
      expect(await screen.findByText('Copied')).toBeVisible();
      expect(writeText).toHaveBeenLastCalledWith(expect.stringMatching(/^---\nname: vega-machine-check/));
    } finally {
      if (previous) Object.defineProperty(navigator, 'clipboard', previous);
      else Reflect.deleteProperty(navigator, 'clipboard');
    }
  });
});

it('copies only reviewed evidence and freezes it while the user reviews the prompt', () => {
  const now = Date.now();
  const metric = (value: number, age = 0) => ({
    state: { case: 'measured', value }, observedAt: timestampFromDate(new Date(now - age)),
    units: 'percent', freshnessBudgetSeconds: 30, freshnessSeconds: 0, provenance: 'private hostname',
  });
  const readings = {
    cpu: metric(0), gpu: metric(23, 120000), memory: metric(42), disk: metric(110),
    networkBandwidthIn: { ...metric(15, 1000), units: 'Mbps' },
  } as unknown as MetricsResponse;
  const { rerender } = render(<AgentHandoff readings={readings} />);
  fireEvent.click(screen.getByRole('button', { name: 'Ask a coding agent' }));
  const text = () => screen.getByRole<HTMLTextAreaElement>('textbox').value;
  expect(text()).not.toContain('42%');
  fireEvent.click(screen.getByRole('checkbox'));
  const prompt = text();
  expect(prompt.match(/Observed at /g)).toHaveLength(2);
  expect(prompt).toContain('UTC\nCPU 0%\nMemory 42%');
  expect(prompt).toContain('Memory 42%');
  expect(prompt).toContain('Inbound network 15 Mbps');
  expect(prompt).not.toMatch(/private|hostname|GPU|110%|system-monitor/);
  rerender(<AgentHandoff readings={null} />);
  expect(text()).toBe(prompt);
  fireEvent.click(screen.getByRole('checkbox'));
  expect(text()).toContain('system-monitor');
});
