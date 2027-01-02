import { screen } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it } from 'vitest';
import { GPUDeviceMetricsSchema, GPUProcessInfoSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { GpuDeviceCard } from './GpuDeviceCard';

const device = create(GPUDeviceMetricsSchema, {
  index: 0, uuid: 'gpu-0', name: 'Test GPU', utilizationPercent: 42, memoryUsedMb: 512, memoryTotalMb: 1024,
  memoryUtilizationPercent: 50, temperatureC: 55, fanSpeedPercent: 40, powerDrawW: 120, smClockMhz: 1500, memoryClockMhz: 7000,
  processes: [create(GPUProcessInfoSchema, { pid: 10, processName: 'api', memoryUsedMb: 100 })],
});

describe('GpuDeviceCard', () => {
  it('renders a themed RCL surface with measured device and process data', () => {
    render(<GpuDeviceCard device={device} />);
    expect(screen.getByTestId('gpu-device-gpu-0')).toHaveAttribute('data-rcl-card');
    expect(screen.getByTestId('gpu-device-gpu-0')).toHaveAttribute('data-variant', 'default');
    expect(screen.getByText('Test GPU (GPU 0)')).toBeInTheDocument();
    expect(screen.getByText('Processes')).toBeInTheDocument();
    expect(screen.getByText('api (10)')).toBeInTheDocument();
    expect(screen.getByText('42.0%')).toBeInTheDocument();
  });

  it('keeps long process names separate from their memory values', () => {
    const name = 'worker_with_a_very_long_generated_runtime_name_that_must_wrap_on_a_phone';
    render(<GpuDeviceCard device={{ ...device, processes: [create(GPUProcessInfoSchema, { pid: 1380, processName: name, memoryUsedMb: 1548 })] }} />);
    expect(screen.getByText(`${name} (1380)`)).toHaveClass('gpu-device-card__process-name');
    expect(screen.getByText('1548 MB')).toHaveClass('gpu-device-card__process-memory');
  });
});
