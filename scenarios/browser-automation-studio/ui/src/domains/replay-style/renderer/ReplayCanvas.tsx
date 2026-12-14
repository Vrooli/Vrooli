import type { CSSProperties, ReactNode, Ref } from 'react';

interface ReplayCanvasProps {
  width: number;
  height: number;
  zoom: number;
  anchorStyle: string;
  screenshotRef?: Ref<HTMLDivElement>;
  screenshotUrl?: string;
  screenshotAlt?: string;
  transition?: string;
  emptyState?: ReactNode;
  children?: ReactNode;
}

export function ReplayCanvas({
  width,
  height,
  zoom,
  anchorStyle,
  screenshotRef,
  screenshotUrl,
  screenshotAlt,
  transition,
  emptyState,
  children,
}: ReplayCanvasProps) {
  const styles: { canvas: CSSProperties; screenshot: CSSProperties } = {
    canvas: { width: `${width}px`, height: `${height}px` },
    screenshot: {
      transform: `scale(${zoom})`,
      transformOrigin: anchorStyle,
      transition,
    },
  };

  return (
    <div className="relative" style={styles.canvas}>
      <div
        ref={screenshotRef}
        className="absolute inset-0"
        style={styles.screenshot}
      >
        {screenshotUrl ? (
          <img
            src={screenshotUrl}
            alt={screenshotAlt ?? 'Replay screenshot'}
            loading="lazy"
            className="h-full w-full object-cover"
          />
        ) : (
          emptyState ?? (
            <div className="flex h-full w-full items-center justify-center bg-[color:var(--color-neutral-slate-900)] text-app-muted-foreground">
              Screenshot unavailable
            </div>
          )
        )}
        <div className="absolute inset-0">{children}</div>
      </div>
    </div>
  );
}

export default ReplayCanvas;
