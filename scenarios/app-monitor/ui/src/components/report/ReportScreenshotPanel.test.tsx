import { createRef } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import ReportScreenshotPanel from './ReportScreenshotPanel';
import type { ReportElementCapture } from './reportTypes';
import type { ReportScreenshotState } from './useReportIssueState';

const screenshot = {
  reportScreenshotData: null,
  reportScreenshotLoading: false,
  reportScreenshotError: null,
  reportScreenshotOriginalDimensions: null,
  reportSelectionRect: null,
  reportScreenshotClip: null,
  reportScreenshotInfo: null,
  reportScreenshotCountdown: null,
  reportScreenshotContainerRef: createRef<HTMLDivElement>(),
  reportScreenshotContainerHandlers: {},
  selectionDimensionLabel: null,
  handleReportIncludeScreenshotChange: vi.fn(),
  handleRetryScreenshotCapture: vi.fn(),
  handleResetScreenshotSelection: vi.fn(),
  handleDelayedScreenshotCapture: vi.fn(),
  handleScreenshotImageLoad: vi.fn(),
} as unknown as ReportScreenshotState;

const capture: ReportElementCapture = {
  id: 'capture-1',
  type: 'element',
  width: 320,
  height: 180,
  data: 'image-data',
  createdAt: 1,
  note: 'Current note',
  metadata: { label: 'Checkout' },
};

describe('ReportScreenshotPanel tabs', () => {
  it('keeps the selected screenshot crop aligned to measured image pixels', () => {
    const measuredScreenshot = {
      ...screenshot,
      reportScreenshotData: 'encoded-image',
      reportSelectionRect: { x: 12, y: 24, width: 180, height: 90 },
    } as unknown as ReportScreenshotState;
    const { container } = render(
      <ReportScreenshotPanel
        screenshot={measuredScreenshot}
        canCaptureScreenshot
        reportIncludeScreenshot
        reportSubmitting={false}
        elementCaptures={[]}
        onElementNoteChange={vi.fn()}
        onElementRemove={vi.fn()}
      />,
    );
    screen.getByRole('tab', { name: 'Preview' }).click();

    const selection = container.querySelector('.report-dialog__selection');
    expect(selection?.getAttribute('style')).toContain('--selection-left: 12px');
    expect(selection?.getAttribute('style')).toContain('--selection-top: 24px');
    expect(selection?.getAttribute('style')).toContain('--selection-width: 180px');
    expect(selection?.getAttribute('style')).toContain('--selection-height: 90px');
  });

  it('keeps capture selection, panel relationships, and fallback when a capture is removed', async () => {
    const user = userEvent.setup();
    const onElementNoteChange = vi.fn();
    const baseProps = {
      screenshot,
      canCaptureScreenshot: true,
      reportIncludeScreenshot: false,
      reportSubmitting: false,
      onElementNoteChange,
      onElementRemove: vi.fn(),
    };
    const { rerender } = render(
      <ReportScreenshotPanel {...baseProps} elementCaptures={[capture]} />,
    );

    const captureTab = screen.getByRole('tab', { name: 'Checkout' });
    expect(captureTab).toHaveAttribute('aria-selected', 'true');
    expect(captureTab).toHaveAttribute('aria-controls', screen.getByRole('tabpanel', { name: 'Checkout' }).id);
    expect(screen.getByLabelText('Capture note')).toHaveValue('Current note');

    await user.click(screen.getByRole('tab', { name: 'Preview' }));
    expect(screen.getByRole('tab', { name: 'Preview' })).toHaveAttribute('aria-selected', 'true');
    await user.click(captureTab);
    expect(screen.getByLabelText('Capture note')).toHaveValue('Current note');

    rerender(<ReportScreenshotPanel {...baseProps} elementCaptures={[]} />);
    expect(screen.getByRole('tab', { name: 'Preview' })).toHaveAttribute('aria-selected', 'true');
  });
});
