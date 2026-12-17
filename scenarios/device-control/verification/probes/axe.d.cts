export interface AxeSummary {
  version: string;
  passes: number;
  violations: { id: string; count: number }[];
  incomplete: string[];
}

export const axeVersion: string;
export const axeSHA256: string;
export const axeExpression: string;
export function accessibilityDetail(summary: AxeSummary): string;
export function count(value: number, unit: string): string;
