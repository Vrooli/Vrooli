/** The estimate slider's range, shared by every place an estimate is set. */
export const ESTIMATE_RANGE = { min: 5, max: 240, step: 5, ticks: [15, 30, 60, 90, 120, 180, 240], labels: [15, 60, 120, 240] } as const;
/** Where the slider starts when nothing is known yet. */
export const DEFAULT_ESTIMATE = 30;
/** "15m", "1h" under the slider. */
export const estimateTick = (v: number) => (v < 60 ? `${v}m` : `${v / 60}h`);
