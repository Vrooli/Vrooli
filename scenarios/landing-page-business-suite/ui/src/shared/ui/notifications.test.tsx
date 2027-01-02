import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { ToastManagerProvider, useToastManager } from '@vrooli/react-component-library/ToastManager/1';
import { describe, expect, it, vi } from 'vitest';
import { useNotifications } from './useNotifications';

vi.unmock('./useNotifications');

function NotificationHarness() {
  const notifications = useNotifications();
  const { toasts } = useToastManager();

  return (
    <>
      <button onClick={() => notifications.success('Saved', 'Success')}>Success</button>
      <button onClick={() => notifications.error('Could not save')}>Error</button>
      <button onClick={() => notifications.addToast({ type: 'info', message: 'Manual', duration: 0 })}>Manual</button>
      <output aria-label="notifications">
        {toasts.map(({ tone, title, message, durationMs }) => (
          <span key={title} data-tone={tone} data-duration={durationMs}>{title}:{message}</span>
        ))}
      </output>
    </>
  );
}

describe('useNotifications', () => {
  it('maps notices into the published manager and keeps its bounded queue and lifetime policy', () => {
    vi.useFakeTimers();
    render(<ToastManagerProvider defaultDurationMs={100} maxVisible={2}><NotificationHarness /></ToastManagerProvider>);

    fireEvent.click(screen.getByRole('button', { name: 'Success' }));
    fireEvent.click(screen.getByRole('button', { name: 'Error' }));
    expect(screen.getByText('Success:Saved')).toHaveAttribute('data-tone', 'success');
    expect(screen.getByText('Success:Saved')).toHaveAttribute('data-duration', '1200');
    expect(screen.getByText('Could not save:')).toHaveAttribute('data-tone', 'error');
    expect(screen.getByText('Could not save:')).toHaveAttribute('data-duration', '6000');

    fireEvent.click(screen.getByRole('button', { name: 'Manual' }));
    expect(screen.queryByText('Success:Saved')).not.toBeInTheDocument();
    expect(screen.getByText('Manual:')).toHaveAttribute('data-duration', '0');

    vi.advanceTimersByTime(1200);
    expect(screen.queryByText('Could not save:')).toBeInTheDocument();
    expect(screen.getByText('Manual:')).toBeInTheDocument();
    vi.useRealTimers();
  });
});
