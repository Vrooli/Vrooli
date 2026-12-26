import { act, fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ToastManagerProvider, useToastActions } from '@vrooli/react-component-library/ToastManager/1';
import { Toast } from '@vrooli/react-component-library/Toast/1';

function Actions() {
  const { push } = useToastActions();
  return <button onClick={() => {
    push({ title: 'Saved', tone: 'success' });
    push({ title: 'Retry required', tone: 'error' });
  }}>Notify</button>;
}

function Provider({ children }: { children: ReactNode }) {
  return <ToastManagerProvider><>{children}<Toast /></></ToastManagerProvider>;
}

describe('notification lifecycle', () => {
  afterEach(() => vi.useRealTimers());

  it('dismisses one of simultaneous notifications without removing the other', () => {
    vi.useFakeTimers();
    render(<Provider><Actions /></Provider>);
    fireEvent.click(screen.getByText('Notify'));
    const saved = screen.getByText('Saved', { selector: '[data-rcl-toast-title]' }).closest('[data-rcl-toast]') as HTMLElement;
    fireEvent.click(within(saved).getByRole('button', { name: 'Dismiss notification' }));
    act(() => vi.advanceTimersByTime(250));
    expect(screen.queryByText('Saved', { selector: '[data-rcl-toast-title]' })).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('Retry required');
  });

  it('releases outstanding timers when its provider unmounts', () => {
    vi.useFakeTimers();
    const view = render(<Provider><Actions /></Provider>);
    fireEvent.click(screen.getByText('Notify'));
    expect(vi.getTimerCount()).toBeGreaterThanOrEqual(2);
    view.unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
