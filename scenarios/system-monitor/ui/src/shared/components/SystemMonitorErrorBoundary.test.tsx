import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SystemMonitorErrorBoundary } from './SystemMonitorErrorBoundary';

let shouldThrow = true;

function ThrowingChild() {
  if (shouldThrow) throw new Error('render failed');
  return <div>recovered content</div>;
}

describe('SystemMonitorErrorBoundary', () => {
  beforeEach(() => {
    shouldThrow = true;
  });

  it('captures errors, copies a report, and retries the child', async () => {
    const onError = vi.fn();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(<SystemMonitorErrorBoundary onError={onError}><ThrowingChild /></SystemMonitorErrorBoundary>);
    expect(screen.getByText('System Error')).toBeInTheDocument();
    expect(screen.getByText(/render failed/)).toBeInTheDocument();
    expect(onError).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: 'Copy error' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Copied!' })).toBeInTheDocument());
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining('render failed'));
    shouldThrow = false;
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(screen.getByText('recovered content')).toBeInTheDocument());
    consoleError.mockRestore();
  });

  it('uses a caller-provided fallback and does not render the error panel', () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(<SystemMonitorErrorBoundary fallback={<div>custom recovery</div>}><ThrowingChild /></SystemMonitorErrorBoundary>);
    expect(screen.getByText('custom recovery')).toBeInTheDocument();
    expect(screen.queryByText('System Error')).not.toBeInTheDocument();
    consoleError.mockRestore();
  });

  it('renders development diagnostics and shows the report to copy by hand', async () => {
    vi.stubEnv('NODE_ENV', 'development');
    const writeText = vi.fn().mockRejectedValue(new Error('clipboard blocked'));
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(<SystemMonitorErrorBoundary><ThrowingChild /></SystemMonitorErrorBoundary>);
    fireEvent.click(screen.getByText('Development details'));
    expect(screen.getByText(/Component stack:/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Copy error' }));
    expect(await screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'Error report to copy' })).toHaveValue(writeText.mock.calls[0]?.[0]);
    expect(screen.getByRole('button', { name: 'Copy error' })).toBeInTheDocument();
    consoleError.mockRestore();
    vi.unstubAllEnvs();
  });
});
