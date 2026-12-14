import { useEffect } from 'react';
import { render, screen } from '@/test-utils';
import { describe, expect, it, vi } from 'vitest';
import type { ChromeDecor } from '@/domains/replay-style';
import { StablePreviewWrapper } from './StablePreviewWrapper';

vi.mock('@/lib/profiler', () => ({ onProfilerRender: () => undefined }));

describe('StablePreviewWrapper flicker regression guard', () => {
  it('keeps the live preview mounted through style changes and proves the guard detects remounts', () => {
    const onMount = vi.fn();
    const onUnmount = vi.fn();
    const preview = <PreviewProbe onMount={onMount} onUnmount={onUnmount} />;
    const view = render(
      <StablePreviewWrapper showReplayStyle={false} layout={null}>
        {preview}
      </StablePreviewWrapper>
    );
    const originalCanvas = screen.getByTestId('preview-canvas');

    view.rerender(
      <StablePreviewWrapper showReplayStyle layout={null}>
        {preview}
      </StablePreviewWrapper>
    );
    expect(screen.getByTestId('preview-canvas')).toBe(originalCanvas);
    view.rerender(
      <StablePreviewWrapper showReplayStyle={false} layout={null}>
        {preview}
      </StablePreviewWrapper>
    );
    expect(screen.getByTestId('preview-canvas')).toBe(originalCanvas);
    expect(onMount).toHaveBeenCalledTimes(1);
    expect(onUnmount).not.toHaveBeenCalled();

    // A deliberately faulty conditional renderer is the negative control: the
    // same mount sensor must report the remount that would blank a live frame.
    const faulty = (show: boolean) => (show ? preview : null);
    view.rerender(<>{faulty(false)}</>);
    view.rerender(<>{faulty(true)}</>);
    expect(onMount).toHaveBeenCalledTimes(2);
    expect(onUnmount).toHaveBeenCalledTimes(1);
  });

  it('uses the catalogued chrome header height class', () => {
    const chromeDecor: ChromeDecor = {
      frameClass: '',
      contentClass: '',
      header: <span>Browser chrome</span>,
      headerHeight: 84,
    };

    render(
      <StablePreviewWrapper showReplayStyle layout={null} chromeDecor={chromeDecor}>
        <div>Preview</div>
      </StablePreviewWrapper>
    );

    expect(screen.getByText('Browser chrome').parentElement).toHaveClass('h-[84px]');
  });
});

function PreviewProbe({ onMount, onUnmount }: { onMount: () => void; onUnmount: () => void }) {
  useEffect(() => {
    onMount();
    return onUnmount;
  }, [onMount, onUnmount]);
  return <canvas data-testid="preview-canvas" />;
}
