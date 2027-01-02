import type { CardType } from '../../types';

interface SignalMeasurementContract {
  label: string;
  rangeLabel: string;
  unit: string;
  displayUnit: string;
  compactUnit?: string;
  validRange: [number, number];
  integer?: boolean;
}

/** Shared meaning, units, and valid values for every overview signal. */
export const SIGNAL_MEASUREMENT_CONTRACTS: Record<CardType, SignalMeasurementContract> = {
  cpu: { label: 'CPU usage', rangeLabel: 'CPU usage', unit: 'percent', displayUnit: '%', validRange: [0, 100] },
  memory: { label: 'Memory', rangeLabel: 'Memory usage', unit: 'percent', displayUnit: '%', validRange: [0, 100] },
  gpu: { label: 'GPU', rangeLabel: 'GPU usage', unit: 'percent', displayUnit: '%', validRange: [0, 100] },
  disk: { label: 'Disk I/O', rangeLabel: 'Disk throughput', unit: 'MB/s', displayUnit: 'MB/s', validRange: [0, Number.MAX_SAFE_INTEGER] },
  network: { label: 'Connections', rangeLabel: 'Connection count', unit: 'count', displayUnit: 'connections', compactUnit: 'conn', validRange: [0, Number.MAX_SAFE_INTEGER], integer: true },
};

