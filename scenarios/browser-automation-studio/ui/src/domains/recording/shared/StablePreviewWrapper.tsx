/**
 * StablePreviewWrapper - Wrapper that keeps children mounted during style toggles
 *
 * This component solves the flickering issue that occurs when toggling between
 * styled (replay presentation) and unstyled preview modes. The previous implementation
 * used conditional rendering that caused React to unmount/remount the children
 * (PlaywrightView), losing canvas state and WebSocket subscriptions.
 *
 * Key design:
 * - Children are ALWAYS rendered in the same DOM position
 * - Decorations (background, chrome, device frame) are added/removed around children
 * - CSS transitions provide smooth visual changes
 * - No tree structure changes that would cause React reconciliation to remount children
 */

import { Profiler, forwardRef, memo, type ReactNode, type CSSProperties, type Ref } from 'react';
import clsx from 'clsx';
import type { ReplayLayoutModel, ReplayRect } from '@/domains/replay-layout';
import type { BackgroundDecor, ChromeDecor, DeviceFrameDecor } from '@/domains/replay-style';
import { onProfilerRender } from '@/lib/profiler';

const sizeStyle = (width: number | string, height: number | string): CSSProperties => ({ width, height });
const rectStyle = ({ x, y, width, height }: ReplayRect): CSSProperties => ({
  left: x,
  top: y,
  ...sizeStyle(width, height),
});

interface StablePreviewWrapperProps {
  /** Whether replay styling is enabled */
  showReplayStyle: boolean;
  /** Layout model for positioning when styled */
  layout: ReplayLayoutModel | null;
  /** Background decoration config */
  backgroundDecor?: BackgroundDecor;
  /** Chrome (browser frame) decoration config */
  chromeDecor?: ChromeDecor;
  /** Device frame decoration config */
  deviceFrameDecor?: DeviceFrameDecor | null;
  /** Content to render (PlaywrightView) - ALWAYS stays mounted */
  children: ReactNode;
  /** Additional class for the outer container */
  className?: string;
  /** Ref for the viewport element (for coordinate mapping) */
  viewportRef?: Ref<HTMLDivElement>;
  /** Optional overlay node (cursor, watermark, etc.) */
  overlayNode?: ReactNode;
}

/**
 * Stable wrapper that keeps children mounted during style toggles.
 *
 * The DOM structure is always:
 * ```
 * <outer-container>
 *   <background-layer />     (conditionally visible)
 *   <frame-container>
 *     <chrome-header />      (conditionally visible)
 *     <viewport-container>   (STABLE - children always here)
 *       {children}
 *     </viewport-container>
 *   </frame-container>
 *   <overlay-layer />        (conditionally visible)
 * </outer-container>
 * ```
 */
const StablePreviewWrapperInner = forwardRef<HTMLDivElement, StablePreviewWrapperProps>(
  function StablePreviewWrapper(
    {
      showReplayStyle,
      layout,
      backgroundDecor,
      chromeDecor,
      deviceFrameDecor,
      children,
      className,
      viewportRef,
      overlayNode,
    },
    ref
  ) {
    const chromeHeaderHeight = showReplayStyle && chromeDecor?.header ? chromeDecor.headerHeight : 0;

    // Compute styles based on whether replay style is active
    const outerContainerStyle = showReplayStyle && layout
      ? sizeStyle(
          layout.display.width + (layout.contentInset?.x ?? 0) * 2,
          layout.display.height + (layout.contentInset?.y ?? 0) * 2,
        )
      : sizeStyle('100%', '100%');
    const containerStyle = {
      ...outerContainerStyle,
      ...(showReplayStyle ? backgroundDecor?.containerStyle : undefined),
    } as CSSProperties;
    const presentationSize = showReplayStyle && layout
      ? sizeStyle(layout.display.width, layout.display.height)
      : undefined;
    const framePosition = showReplayStyle && layout
      ? rectStyle(layout.frameRect)
      : sizeStyle('100%', '100%');
    const viewportSize = showReplayStyle && layout
      ? sizeStyle(layout.viewportRect.width, layout.viewportRect.height)
      : sizeStyle('100%', '100%');
    const contentInset = layout?.contentInset ?? { x: 0, y: 0 };
    const contentPadding = showReplayStyle && (contentInset.x > 0 || contentInset.y > 0)
      ? { padding: `${contentInset.y}px ${contentInset.x}px` }
      : undefined;
    const overlayPosition = showReplayStyle && overlayNode && layout
      ? rectStyle(layout.viewportRect)
      : undefined;

    return (
      <Profiler id="StablePreviewWrapper" onRender={onProfilerRender}>
      <div
        ref={ref}
        className={clsx(
          'relative transition-all duration-200',
          showReplayStyle && 'overflow-hidden rounded-3xl',
          showReplayStyle && backgroundDecor?.containerClass,
          className
        )}
        style={containerStyle}
      >
        {/* Background layer - only visible when styled */}
        {showReplayStyle && backgroundDecor && (
          <>
            {backgroundDecor.baseLayer}
            {backgroundDecor.overlay}
          </>
        )}

        {/* Device frame overlay (inside screen) - only when styled */}
        {showReplayStyle && deviceFrameDecor?.overlay && !deviceFrameDecor.wrapperStyle && (
          deviceFrameDecor.overlay
        )}

        {/* Content layer */}
        <div
          className={clsx(
            'relative z-[1]',
            showReplayStyle && backgroundDecor?.contentClass
          )}
            style={contentPadding}
        >
          {/* Presentation container */}
          <div
            data-testid="stable-preview-presentation"
            className={clsx(
              'relative',
              showReplayStyle ? '' : 'h-full w-full'
            )}
            style={presentationSize}
          >
            {/* Frame container (chrome wrapper) */}
            <div
              data-testid="stable-preview-frame"
              className={clsx(
                showReplayStyle && 'absolute',
                showReplayStyle && chromeDecor?.frameClass,
                showReplayStyle && 'flex flex-col overflow-hidden rounded-2xl',
                !showReplayStyle && 'h-full w-full'
              )}
              style={framePosition}
            >
              {/* Chrome header - only when styled */}
              {showReplayStyle && chromeDecor?.header && (
                <div
                  className={clsx(
                    'flex-shrink-0 transition-all duration-200',
                    chromeHeaderHeight === 84 ? 'h-[84px]' : 'h-10'
                  )}
                >
                  {chromeDecor.header}
                </div>
              )}

              {/* VIEWPORT - CHILDREN ALWAYS RENDERED HERE (STABLE POSITION) */}
              <div
                ref={viewportRef}
                data-testid="stable-preview-viewport"
                className={clsx(
                  'relative overflow-hidden',
                  showReplayStyle && chromeDecor?.contentClass,
                  // Ensure full size when not styled
                  !showReplayStyle && 'h-full w-full'
                )}
                style={viewportSize}
              >
                {children}
              </div>
            </div>

            {/* Overlay layer - only when styled */}
            {showReplayStyle && overlayNode && layout && (
              <div
                className="pointer-events-none absolute z-[5]"
                style={overlayPosition}
              >
                <div className="absolute inset-0">
                  {overlayNode}
                </div>
              </div>
            )}
          </div>
        </div>

        {/* Device frame wrapper overlay (outside screen, e.g., monitor stand) */}
        {showReplayStyle && deviceFrameDecor?.overlay && deviceFrameDecor.wrapperStyle && (
          deviceFrameDecor.overlay
        )}
      </div>
      </Profiler>
    );
  }
);

export const StablePreviewWrapper = memo(StablePreviewWrapperInner);
StablePreviewWrapper.displayName = 'StablePreviewWrapper';

export default StablePreviewWrapper;
