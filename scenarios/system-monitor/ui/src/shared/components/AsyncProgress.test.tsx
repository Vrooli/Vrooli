import { afterEach, describe, expect, it } from 'vitest';
import { act, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { vi } from 'vitest';
import { AsyncProgress } from './AsyncProgress';

describe('AsyncProgress', () => {
  afterEach(() => { vi.useRealTimers(); });

  it('uses progress instead of a fabricated page and announces only sustained loading', () => {
    vi.useFakeTimers();
    const { container } = render(<AsyncProgress />);
    expect(screen.queryByRole('status', { name: 'Opening view' })).not.toBeInTheDocument();
    expect(container.querySelector('.async-progress')).toHaveAttribute('aria-busy', 'true');
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    expect(container.querySelector('[data-rcl-skeleton]')).not.toBeInTheDocument();
    expect(container.querySelector('.async-progress__bar')).not.toBeInTheDocument();
    act(() => { vi.advanceTimersByTime(300); });
    expect(screen.getByText('Opening view')).toHaveAttribute('role', 'status');
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(container.querySelector('.async-progress__bar')).toHaveAttribute('aria-hidden', 'true');
  });
});
