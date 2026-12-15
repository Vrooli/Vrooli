import { act, fireEvent, render, screen } from '@testing-library/react';
import { renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { usePolling } from '../hooks/usePolling';
import { usePendingIndicator } from '../hooks/usePendingIndicator';
import { ThemeProvider, useTheme } from '../theme/ThemeProvider';
import { Terminal } from './Terminal';
import { LoadingSkeleton } from './LoadingSkeleton';
import { ToastManagerProvider } from '@vrooli/react-component-library/ToastManager/1';
import { Toast } from '@vrooli/react-component-library/Toast/1';
import { useApiErrorNotification } from '../notifications/useApiErrorNotification';
import { SurfaceCard } from './SurfaceCard';

describe('shared runtime surfaces', () => {
  beforeEach(() => {
    vi.useRealTimers();
    localStorage.clear();
  });

  it('hides a delayed indicator in the same render that work settles', () => {
    vi.useFakeTimers();
    const rendered: boolean[] = [];
    function Probe({ pending }: { pending: boolean }) {
      rendered.push(usePendingIndicator(pending, 300));
      return null;
    }
    const { rerender } = render(<Probe pending />);
    expect(rendered.at(-1)).toBe(false);
    act(() => { vi.advanceTimersByTime(300); });
    expect(rendered.at(-1)).toBe(true);
    rendered.length = 0;
    rerender(<Probe pending={false} />);
    expect(rendered).not.toContain(true);
  });

  it('delays the loading announcement with the visual indicator and keeps skeleton anatomy decorative', () => {
    vi.useFakeTimers();
    const { container, rerender } = render(<LoadingSkeleton count={2} className="reserved-layout" />);
    expect(container.querySelector('.loading-skeleton')).toHaveAttribute('aria-busy', 'true');
    expect(screen.queryByRole('status', { name: 'Loading' })).not.toBeInTheDocument();
    expect(container.querySelector('.loading-skeleton')).toHaveClass('reserved-layout');
    expect(container.querySelector('.loading-skeleton')).toHaveAttribute('data-loading-delayed', 'true');
    expect(container.querySelectorAll('.loading-skeleton__item')).toHaveLength(2);
    act(() => { vi.advanceTimersByTime(300); });
    expect(screen.getByRole('status', { name: 'Loading' })).toHaveAttribute('aria-busy', 'true');
    expect(container.querySelector('.loading-skeleton')).not.toHaveAttribute('data-loading-delayed');
    expect(container.querySelectorAll('.loading-skeleton__item[data-loading-variant="list"][data-rcl-card][data-padding="comfortable"][aria-hidden="true"]')).toHaveLength(2);
    expect(container.querySelectorAll('.loading-skeleton__item [data-rcl-skeleton]')).toHaveLength(6);
    expect(screen.getAllByRole('status')).toHaveLength(1);

    rerender(<LoadingSkeleton variant="card" count={1} />);
    expect(container.querySelectorAll('.loading-skeleton__item[data-loading-variant="card"][data-rcl-card][aria-hidden="true"]')).toHaveLength(1);
    rerender(<LoadingSkeleton variant="list" count={1} label="Loading capacity policy" />);
    expect(screen.getByRole('status', { name: 'Loading capacity policy' })).toHaveAttribute('aria-busy', 'true');
    rerender(<LoadingSkeleton variant="simple" />);
    expect(container.querySelector('.loading-skeleton__simple[aria-hidden="true"]')).not.toBeNull();
  });

  it('uses the shared compact surface spacing while allowing a local exception', () => {
    const { container, rerender } = render(<SurfaceCard>Evidence</SurfaceCard>);
    expect(container.querySelector('[data-rcl-card]')).toHaveAttribute('data-padding', 'comfortable');
    rerender(<SurfaceCard padding="compact">Evidence</SurfaceCard>);
    expect(container.querySelector('[data-rcl-card]')).toHaveAttribute('data-padding', 'compact');
  });

  it('polls only when enabled and backs off failed callbacks', async () => {
    vi.useFakeTimers();
    const callback = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
    const { unmount } = renderHook(() => { usePolling(callback, 100, true, { enabled: true, maxIntervalMs: 400 }); });
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledOnce();
    callback.mockRejectedValueOnce(new Error('temporary failure'));
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    await act(async () => { await vi.advanceTimersByTimeAsync(200); });
    expect(callback).toHaveBeenCalledTimes(3);
    unmount();

    const disabled = vi.fn();
    renderHook(() => { usePolling(disabled, 0, true); });
    renderHook(() => { usePolling(disabled, 100, false); });
    await act(async () => { await vi.advanceTimersByTimeAsync(500); });
    expect(disabled).not.toHaveBeenCalled();
  });

  it('backs off an explicit unsuccessful result and reports the scheduled interval', async () => {
    vi.useFakeTimers();
    const callback = vi.fn<() => Promise<boolean>>().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const { result, unmount } = renderHook(() => usePolling(callback, 100, true, { enabled: true, maxIntervalMs: 400 }));
    expect(result.current).toBe(100);
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledTimes(1);
    expect(result.current).toBe(200);
    await act(async () => { await vi.advanceTimersByTimeAsync(199); });
    expect(callback).toHaveBeenCalledTimes(1);
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(callback).toHaveBeenCalledTimes(2);
    expect(result.current).toBe(100);
    unmount();
  });

  it('resets the backoff schedule when the polling subject changes', async () => {
    vi.useFakeTimers();
    const callback = vi.fn<() => Promise<boolean>>().mockResolvedValue(false);
    const { result, rerender, unmount } = renderHook(({ subject }) => usePolling(callback, 100, true, { enabled: true, maxIntervalMs: 400 }, subject), { initialProps: { subject: 'machine-a' } });
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(result.current).toBe(200);
    rerender({ subject: 'machine-b' });
    expect(result.current).toBe(100);
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledTimes(2);
    expect(result.current).toBe(200);
    unmount();
  });

  it('does not reschedule an in-flight poll after it is disabled', async () => {
    vi.useFakeTimers();
    let finish!: () => void;
    const callback = vi.fn<() => Promise<void>>().mockImplementationOnce(() => new Promise(resolve => { finish = resolve; })).mockResolvedValue(undefined);
    const { rerender, unmount } = renderHook(({ enabled }) => { usePolling(callback, 100, enabled); }, { initialProps: { enabled: true } });
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledTimes(1);
    rerender({ enabled: false });
    await act(async () => { finish(); await Promise.resolve(); await vi.advanceTimersByTimeAsync(500); });
    expect(callback).toHaveBeenCalledTimes(1);
    rerender({ enabled: true });
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledTimes(2);
    unmount();
  });

  it('does not let an old rejected poll schedule a second loop after re-enabling', async () => {
    vi.useFakeTimers();
    let fail!: (error: Error) => void;
    const callback = vi.fn<() => Promise<void>>().mockImplementationOnce(() => new Promise((_, reject) => { fail = reject; })).mockResolvedValue(undefined);
    const { rerender, unmount } = renderHook(({ enabled }) => { usePolling(callback, 100, enabled, { enabled: true, maxIntervalMs: 400 }); }, { initialProps: { enabled: true } });
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    rerender({ enabled: false });
    rerender({ enabled: true });
    await act(async () => { fail(new Error('late failure')); await Promise.resolve(); await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledTimes(2);
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(callback).toHaveBeenCalledTimes(3);
    unmount();
  });

  it('supports theme persistence, toggling, OS preference changes, and guard errors', () => {
    function ThemeHarness() {
      const { theme, toggleTheme, setTheme } = useTheme();
      return <>
        <span>{theme}</span>
        <button type="button" onClick={toggleTheme}>toggle theme</button>
        <button type="button" onClick={() => { setTheme('light'); }}>set light</button>
      </>;
    }
    localStorage.setItem('system-monitor-theme', 'dark');
    render(<ThemeProvider><ThemeHarness /></ThemeProvider>);
    expect(screen.getByText('dark')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'toggle theme' }));
    expect(screen.getByText('light')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'set light' }));
    expect(document.documentElement).toHaveAttribute('data-theme', 'light');

    expect(() => render(<ThemeHarness />)).toThrow('useTheme must be used within ThemeProvider');
  });

  it('honors an explicit capture theme and persists the applied result', () => {
    localStorage.setItem('system-monitor-theme', 'light');
    window.history.replaceState({}, '', '/?theme=dark');
    function ThemeValue() { return <span>{useTheme().theme}</span>; }
    render(<ThemeProvider><ThemeValue /></ThemeProvider>);
    expect(screen.getByText('dark')).toBeInTheDocument();
    expect(localStorage.getItem('system-monitor-theme')).toBe('dark');
    window.history.replaceState({}, '', '/');
  });

  it('falls back to OS preference and honors preference change events', async () => {
    localStorage.setItem('system-monitor-theme', 'invalid');
    let handler: ((event: Pick<MediaQueryListEvent, 'matches'>) => void) | undefined;
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
      matches: true,
      addEventListener: (_name: string, callback: (event: Pick<MediaQueryListEvent, 'matches'>) => void) => { handler = callback; },
      removeEventListener: vi.fn(),
    }) });
    function ThemeValue() { return <span>{useTheme().theme}</span>; }
    render(<ThemeProvider><ThemeValue /></ThemeProvider>);
    expect(screen.getByText('light')).toBeInTheDocument();
    localStorage.removeItem('system-monitor-theme');
    await act(async () => { handler?.({ matches: true }); await Promise.resolve(); });
    expect(screen.getByText('dark')).toBeInTheDocument();
    localStorage.setItem('system-monitor-theme', 'dark');
    act(() => { handler?.({ matches: true }); });
    expect(screen.getByText('dark')).toBeInTheDocument();
    vi.unstubAllGlobals();
  });

  it('maps recovery metadata into actionable toast messages', () => {
    function Harness() {
      const showApiError = useApiErrorNotification();
      const errors = [
        { error: 'wait', detail: { recovery: 'wait', retryable: true, code: 'unavailable', message: 'wait', request_id: 'request-12345678' } },
        { error: 'input', detail: { recovery: 'fix_input', retryable: false, code: 'validation', message: 'input', field: 'limit' } },
        { error: 'input2', detail: { recovery: 'fix_input', retryable: false, code: 'validation', message: 'input2' } },
        { error: 'config', detail: { recovery: 'check_config', retryable: false, code: 'internal', message: 'config' } },
        { error: 'admin', detail: { recovery: 'contact_admin', retryable: false, code: 'forbidden', message: 'admin' } },
        { error: 'none', detail: { recovery: 'none', retryable: false, code: 'internal', message: 'none' } },
      ];
      return <>
        {errors.map((error, index) => <button key={error.error} type="button" onClick={() => { showApiError(error); }}>error-{index}</button>)}
        <button type="button" onClick={() => { showApiError('ordinary'); }}>ordinary</button>
        <Toast />
      </>;
    }
    render(<ToastManagerProvider><Harness /></ToastManagerProvider>);
    const expected = [
      'ref: 12345678', 'Please correct the "limit" field', 'Please check your input',
      'Check your configuration', 'Contact your administrator', 'contact support', 'An unknown error occurred',
    ];
    for (let index = 0; index < expected.length; index++) {
      fireEvent.click(screen.getByRole('button', { name: index < 6 ? `error-${index}` : 'ordinary' }));
      expect(screen.getAllByText(new RegExp(expected[index] ?? '')).length).toBeGreaterThan(0);
    }
  });

  it('shows terminal lines, appends periodic output, and closes', async () => {
    vi.useFakeTimers();
    const onClose = vi.fn();
    render(<Terminal isVisible onClose={onClose} />);
    expect(screen.getByText('[SYSTEM] System Monitor initialized')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('overlays.dialog.close'));
    expect(onClose).toHaveBeenCalledOnce();
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(screen.getAllByText(/\[(DEBUG|INFO)\]/).length).toBeGreaterThan(1);
  });
});
