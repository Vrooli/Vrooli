import { mapSurfacePoint, type SurfaceBounds, type SurfaceSize } from "./remoteSurface";

export type DesktopFitMode = "fit" | "fill" | "actual";
export interface DesktopPoint { x: number; y: number }
export interface ViewportTransform extends DesktopPoint { scale: number }

const constrain = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

export function desktopFrameSize(frame: SurfaceSize, display: SurfaceSize = frame): SurfaceSize {
  return { width: display.width, height: display.width * frame.height / frame.width };
}

export function constrainDesktopView(screen: SurfaceSize, frame: SurfaceSize, view: ViewportTransform): ViewportTransform {
  const limitX = Math.max(0, (frame.width * view.scale - screen.width) / 2);
  const limitY = Math.max(0, (frame.height * view.scale - screen.height) / 2);
  return { scale: view.scale, x: constrain(view.x, -limitX, limitX), y: constrain(view.y, -limitY, limitY) };
}

export function desktopPresetView(screen: SurfaceSize, frame: SurfaceSize, mode: DesktopFitMode): ViewportTransform {
  const scales = [screen.width / frame.width, screen.height / frame.height];
  const scale = mode === "actual" ? 1 : mode === "fill" ? Math.max(...scales) : Math.min(...scales);
  return { x: 0, y: 0, scale };
}

export function desktopFrameBounds(screen: SurfaceSize, frame: SurfaceSize, view: ViewportTransform): SurfaceBounds {
  const width = frame.width * view.scale;
  const height = frame.height * view.scale;
  return { left: (screen.width - width) / 2 + view.x, top: (screen.height - height) / 2 + view.y, width, height };
}

export function mapViewportPoint(point: DesktopPoint, screen: SurfaceSize, frame: SurfaceSize, view: ViewportTransform, display: SurfaceSize, clampOutside = false) {
  return mapSurfacePoint(point.x, point.y, desktopFrameBounds(screen, frame, view), frame, display, clampOutside);
}

export function projectViewportPoint(point: DesktopPoint, bounds: SurfaceBounds, display: SurfaceSize): DesktopPoint {
  return { x: bounds.left + (point.x + .5) * bounds.width / display.width, y: bounds.top + (point.y + .5) * bounds.height / display.height };
}

export function zoomDesktopView(
  screen: SurfaceSize, frame: SurfaceSize, view: ViewportTransform, factor: number,
  anchor: DesktopPoint, destination: DesktopPoint = anchor,
): ViewportTransform {
  const fit = desktopPresetView(screen, frame, "fit").scale;
  const fill = desktopPresetView(screen, frame, "fill").scale;
  const scale = constrain(view.scale * factor, Math.min(fit, 1), Math.max(4, fill));
  const ratio = scale / view.scale;
  const centerX = screen.width / 2;
  const centerY = screen.height / 2;
  return constrainDesktopView(screen, frame, {
    scale,
    x: destination.x - centerX - (anchor.x - centerX - view.x) * ratio,
    y: destination.y - centerY - (anchor.y - centerY - view.y) * ratio,
  });
}

export function keepDesktopCursorVisible(
  screen: SurfaceSize, frame: SurfaceSize, display: SurfaceSize, view: ViewportTransform, cursor: DesktopPoint,
): ViewportTransform {
  const projected = projectViewportPoint(cursor, desktopFrameBounds(screen, frame, view), display);
  const margin = 16;
  const x = constrain(projected.x, margin, Math.max(margin, screen.width - margin));
  const y = constrain(projected.y, margin, Math.max(margin, screen.height - margin));
  return constrainDesktopView(screen, frame, { scale: view.scale, x: view.x + x - projected.x, y: view.y + y - projected.y });
}
