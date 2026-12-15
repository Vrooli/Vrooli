import { describe, expect, it, vi } from 'vitest';
import { screen, fireEvent } from '@testing-library/react';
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
      click('Copy prompt');
      expect(await screen.findByText(/copy it manually/)).toBeVisible();
      expect(screen.getByRole('textbox')).toHaveValue(writeText.mock.calls[0]?.[0]);
      expect(writeText).toHaveBeenCalledWith(expect.stringContaining('system-monitor metrics process-timeline'));
      click('Job fit');
      expect(screen.queryByText(/copy it manually/)).toBeNull();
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
