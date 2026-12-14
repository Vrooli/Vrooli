import { useEffect, useRef, type CSSProperties, type Ref, type ReactNode } from 'react';
import clsx from 'clsx';
import type { BackgroundDecor, ChromeDecor, DeviceFrameDecor } from '../catalog';
import type { ReplayLayoutModel, ReplayRect } from '@/domains/replay-layout';
import { OverlayRegistry, OverlayRegistryContext } from '@/domains/replay-positioning';

const rectStyle = ({ x, y, width, height }: ReplayRect): CSSProperties => ({
  left: `${x}px`,
  top: `${y}px`,
  width: `${width}px`,
  height: `${height}px`,
});

interface ReplayStyleFrameProps {
  backgroundDecor: BackgroundDecor;
  chromeDecor: ChromeDecor;
  deviceFrameDecor?: DeviceFrameDecor | null;
  layout: ReplayLayoutModel;
  presentationStyle?: CSSProperties;
  presentationClassName?: string;
  containerStyle?: CSSProperties;
  overlayNode?: ReactNode;
  containerClassName?: string;
  contentClassName?: string;
  captureAreaRef?: Ref<HTMLDivElement>;
  presentationRef?: Ref<HTMLDivElement>;
  viewportRef?: Ref<HTMLDivElement>;
  browserFrameRef?: Ref<HTMLDivElement>;
  viewportContentRect?: ReplayRect;
  overlayTransformStyle?: CSSProperties;
  children: ReactNode;
}

export function ReplayStyleFrame({
  backgroundDecor,
  chromeDecor,
  deviceFrameDecor,
  layout,
  presentationStyle,
  presentationClassName,
  containerStyle,
  overlayNode,
  containerClassName,
  contentClassName,
  captureAreaRef,
  presentationRef,
  viewportRef,
  browserFrameRef,
  viewportContentRect,
  overlayTransformStyle,
  children,
}: ReplayStyleFrameProps) {
  const chromeHeaderHeight = chromeDecor.header ? chromeDecor.headerHeight : 0;
  const contentInset = layout.contentInset ?? { x: 0, y: 0 };
  const registryRef = useRef<OverlayRegistry | null>(null);
  if (!registryRef.current) {
    registryRef.current = new OverlayRegistry();
  }

  useEffect(() => {
    const registry = registryRef.current;
    if (!registry) {
      return;
    }
    registry.setRect('overlay-root', {
      x: 0,
      y: 0,
      width: layout.viewportRect.width,
      height: layout.viewportRect.height,
    });
    const contentRect = viewportContentRect ?? {
      x: 0,
      y: 0,
      width: layout.viewportRect.width,
      height: layout.viewportRect.height,
    };
    registry.setRect('browser-content', contentRect);
    registry.setRect('browser-frame', {
      x: 0,
      y: -chromeHeaderHeight,
      width: layout.viewportRect.width,
      height: layout.viewportRect.height + chromeHeaderHeight,
    });
  }, [
    chromeHeaderHeight,
    layout.viewportRect.height,
    layout.viewportRect.width,
    viewportContentRect,
  ]);

  const bezel = deviceFrameDecor?.bezelWidth ?? 0;
  const resolvedContainerStyle: CSSProperties = { ...backgroundDecor.containerStyle, ...containerStyle };
  const contentStyle = contentInset.x || contentInset.y
    ? { padding: `${contentInset.y}px ${contentInset.x}px` }
    : undefined;
  const resolvedPresentationStyle: CSSProperties = {
    width: `${layout.display.width}px`,
    height: `${layout.display.height}px`,
    ...presentationStyle,
  };
  const frameStyle: CSSProperties = rectStyle(layout.frameRect);
  const bezelStyle: CSSProperties | undefined = deviceFrameDecor ? {
    ...deviceFrameDecor.wrapperStyle,
    position: 'absolute',
    left: -bezel,
    top: -bezel,
    width: layout.frameRect.width + 2 * bezel,
    height: layout.frameRect.height + 2 * bezel,
    padding: 0,
    borderRadius: deviceFrameDecor.innerRadius + bezel,
    pointerEvents: 'none',
  } : undefined;
  const deviceFrameStyle = deviceFrameDecor ? { borderRadius: deviceFrameDecor.innerRadius } : undefined;
  const chromeHeaderStyle = { height: `${chromeHeaderHeight}px` };
  const viewportStyle: CSSProperties = {
    width: `${layout.viewportRect.width}px`,
    height: `${layout.viewportRect.height}px`,
  };
  const overlayStyle: CSSProperties = rectStyle(layout.viewportRect);

  const backgroundContent = (
    <div
      className={clsx(
        'relative overflow-hidden rounded-3xl',
        backgroundDecor.containerClass,
        containerClassName,
      )}
      style={resolvedContainerStyle}
    >
      {backgroundDecor.baseLayer}
      {backgroundDecor.overlay}
      <div
        className={clsx('relative z-[1]', backgroundDecor.contentClass, contentClassName)}
        style={contentStyle}
      >
        <div
          ref={captureAreaRef}
          className="space-y-3"
        >
          <div
            ref={presentationRef}
            data-testid="replay-presentation"
            className={clsx('relative', presentationClassName)}
            style={resolvedPresentationStyle}
          >
            <div
              ref={browserFrameRef}
              data-testid="replay-frame"
              className="absolute"
              style={frameStyle}
            >
              {deviceFrameDecor && <div
                data-testid="replay-device-bezel"
                className={deviceFrameDecor.wrapperClass}
                style={bezelStyle}
              />}
              <div className={clsx('relative flex h-full w-full flex-col overflow-hidden rounded-2xl', chromeDecor.frameClass)} style={deviceFrameStyle}>
                {chromeDecor.header && (
                  <div className="flex-shrink-0" style={chromeHeaderStyle}>
                    {chromeDecor.header}
                  </div>
                )}
                <div
                  ref={viewportRef}
                  data-testid="replay-viewport"
                  className={clsx('relative overflow-hidden', chromeDecor.contentClass)}
                  style={viewportStyle}
                >
                  {children}
                  {deviceFrameDecor?.overlay && !deviceFrameDecor.wrapperStyle && deviceFrameDecor.overlay}
                </div>
              </div>
              {deviceFrameDecor?.overlay && deviceFrameDecor.wrapperStyle && <div className="pointer-events-none absolute inset-x-0 top-full">{deviceFrameDecor.overlay}</div>}
            </div>
            {overlayNode && (
              <OverlayRegistryContext.Provider value={registryRef.current}>
                <div
                  className="pointer-events-none absolute z-[5]"
                  style={overlayStyle}
                >
                  <div
                    className="absolute inset-0"
                    style={overlayTransformStyle}
                  >
                    {overlayNode}
                  </div>
                </div>
              </OverlayRegistryContext.Provider>
            )}
          </div>
        </div>
      </div>
    </div>
  );


  return backgroundContent;
}

export default ReplayStyleFrame;
