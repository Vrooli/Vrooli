import type { DesignFrame } from "../design-types";

export interface FrameAudit {
  overflow: number;
  buttons: { total: number; under: number } | null;
  painted: { rcl: number; total: number } | null;
  measured: boolean;
}

export interface FrameAuditMap {
  [frameId: string]: FrameAudit;
}

export interface AreaShare {
  rcl: number;
  total: number;
  ratio: number;
}

export function emptyAudit(frames: DesignFrame[]): FrameAuditMap {
  return Object.fromEntries(
    frames.map(({ id }) => [id, { overflow: 0, buttons: null, painted: null, measured: false }]),
  );
}

export function paintedShare(audits: FrameAuditMap): AreaShare | null {
  let rcl = 0;
  let total = 0;
  for (const audit of Object.values(audits)) {
    if (!audit.painted) continue;
    rcl += audit.painted.rcl;
    total += audit.painted.total;
  }
  return total > 0 ? { rcl, total, ratio: Math.min(1, Math.max(0, rcl / total)) } : null;
}
