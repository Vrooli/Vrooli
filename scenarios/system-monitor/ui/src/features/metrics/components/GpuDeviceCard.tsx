import { formatMegabytes, formatPercentage } from '../../../shared/utils/formatters';
import type { GPUDeviceMetrics } from '../../../types';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import './GpuDeviceCard.css';

interface GpuDeviceCardProps {
  device: GPUDeviceMetrics;
}

export const GpuDeviceCard = ({ device }: GpuDeviceCardProps) => {
  const statsContent = (
    <>
      <div>Memory: <span className="gpu-device-card__value text-bright">{formatMegabytes(device.memoryUsedMb)} / {formatMegabytes(device.memoryTotalMb)}</span></div>
      <div>Memory Util: <span className="gpu-device-card__value text-bright">{formatPercentage(device.memoryUtilizationPercent)}</span></div>
      <div>Temp: <span className="gpu-device-card__value text-bright">{device.temperatureC != null ? `${device.temperatureC.toFixed(1)}\u00B0C` : '—'}</span></div>
      <div>Fan: <span className="gpu-device-card__value text-bright">{device.fanSpeedPercent != null ? `${device.fanSpeedPercent.toFixed(0)}%` : '—'}</span></div>
      <div>Power: <span className="gpu-device-card__value text-bright">{device.powerDrawW != null ? `${device.powerDrawW.toFixed(1)} W` : '—'}</span></div>
      <div>SM Clock: <span className="gpu-device-card__value text-bright">{device.smClockMhz != null ? `${device.smClockMhz.toFixed(0)} MHz` : '—'}</span></div>
      <div>Mem Clock: <span className="gpu-device-card__value text-bright">{device.memoryClockMhz != null ? `${device.memoryClockMhz.toFixed(0)} MHz` : '—'}</span></div>
    </>
  );

  const processSection = device.processes && device.processes.length > 0 && (
    <div className="gpu-device-card__processes mt-sm">
      <div className="gpu-device-card__process-label text-dim-xs mb-sm">
        Processes
      </div>
      <div className="gpu-device-card__process-list flex-col-gap-sm">
        {device.processes.map(process => (
          <div
            key={`${device.uuid || device.index}-${process.pid}`}
            className="gpu-device-card__process min-w-0 flex-row-between gap-sm text-xs"
          >
            <span className="gpu-device-card__process-name min-w-0">{process.processName} ({process.pid})</span>
            <span className="gpu-device-card__process-memory numeric-tabular text-dim-xs">{formatMegabytes(process.memoryUsedMb)}</span>
          </div>
        ))}
      </div>
    </div>
  );

  return (
    <SurfaceCard className="gpu-device-card" padding="compact" data-testid={`gpu-device-${device.uuid || device.index}`}>
      <div className="gpu-device-card__heading flex-row-between gap-sm mb-sm">
        <span className="text-bright font-semibold">
          {device.name} (GPU {device.index})
        </span>
        <span className="gpu-device-card__utilization text-accent text-sm">
          {device.utilizationPercent?.toFixed(1) ?? '—'}%
        </span>
      </div>

      <div className="gpu-device-card__stats detail-grid detail-grid-sm text-dim-xs">
        {statsContent}
      </div>

      {processSection}
    </SurfaceCard>
  );
};
