import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders } from '../../../test-utils/renderWithProviders';
import { expectNoA11yViolations } from '@vrooli/api-base/testing';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { NetworkDetailView } from './NetworkDetailView';

const measured = (value: number, units = 'fixture-unit') => ({ state: { case: 'measured', value }, units, provenance: 'fixture/native', observedAt: timestampFromDate(new Date()), freshnessSeconds: 0, freshnessBudgetSeconds: 30 });

async function openSection(title: string) {
  const summary = screen.getByText(title).closest('summary');
  if (!summary) throw new Error(`Expected ${title} disclosure`);
  if (!summary.parentElement?.hasAttribute('open')) fireEvent.click(summary);
  await waitFor(() => expect(summary.parentElement?.querySelector('.metric-detail-section__content')).toBeInTheDocument());
}

describe('NetworkDetailView accessibility', () => {
  it('keeps established connections separate from the complete TCP state inventory', async () => {
    const states = {
      established: 806, timeWait: 0, closeWait: 5368, finWait1: 0, finWait2: 0,
      synSent: 0, synRecv: 0, closing: 0, lastAck: 0, newSynRecv: 0, listen: 0, total: 6174,
    };
    renderWithProviders(
      <NetworkDetailView
        metrics={{ connections: measured(806, 'count') } as never}
        detailedMetrics={{ networkDetails: { tcpStates: states, capabilities: { tcpStates: measured(1, 'capability') } } } as never}
        metricHistory={null}
        onBack={() => undefined}
      />,
    );

    expect(screen.getByText('806 established TCP connections')).toBeInTheDocument();
    await openSection('Network state');
    expect(screen.getByText('6,174')).toBeInTheDocument();
    expect(screen.getByText('TCP entries · all states')).toBeInTheDocument();
    expect(screen.getByLabelText('CLOSE_WAIT: 86.9% of TCP state inventory')).toBeInTheDocument();
  });

  it('has no detectable violations for partial network evidence', async () => {
    const { container } = renderWithProviders(
      <NetworkDetailView
        metrics={{ connections: measured(4, 'count') } as never}
        detailedMetrics={{ networkDetails: {
          tcpStates: { established: 4, total: 4 },
          interfaces: [{ name: 'eth0', up: true }],
          ownership: { totalConnections: 4, attributedConnections: 3, attributionCoveragePercent: 75, truncated: true, owners: [] },
          capabilities: {
            tcpStates: measured(1, 'capability'),
            interfaceCounters: measured(1, 'percent'),
            transportCounters: { state: { case: 'unsupportedReason', value: 'not exposed' } },
          },
          verdict: { state: 'warning', summary: 'Network evidence is partial', reasons: ['transport counters unsupported'] },
        } } as never}
        metricHistory={null}
        onBack={() => undefined}
      />,
    );
    await openSection('Transport capabilities');
    await expectNoA11yViolations(container);
    expect(container).toHaveTextContent('Measurement unit does not match expected capability');
  });

  it('shows byte and packet rates with separate units and preserves pending states', async () => {
    const { getByText, getByLabelText, getAllByText } = renderWithProviders(
      <NetworkDetailView
        metrics={null}
        detailedMetrics={{ networkDetails: { interfaces: [{
          name: 'eth0', up: true,
          receiveBytesPerSecond: measured(1000, 'bytes/second'),
          receivePacketsPerSecond: { ...measured(12.5), units: 'packets/second', provenance: 'linux /proc/net/dev interface row' },
          transmitBytesPerSecond: { state: { case: 'notYetSampledReason', value: 'waiting for baseline' } },
          transmitPacketsPerSecond: { state: { case: 'notYetSampledReason', value: 'waiting for baseline' } },
        }] } } as never}
        metricHistory={{ windowSeconds: 60, sampleIntervalSeconds: 10, networkInterfaces: { eth0: {
          receiveBytes: [], transmitBytes: [],
          receivePackets: [{ timestamp: '2026-12-08T01:00:00.000Z', value: 10 }, { timestamp: '2026-12-08T01:00:10.000Z', value: 12, gapBefore: true }],
          transmitPackets: [{ timestamp: '2026-12-08T01:00:00.000Z', value: 5 }],
        } } } as never}
        onBack={() => undefined}
      />,
    );
    await openSection('Interface health');
    await openSection('Packet rate by interface');
    expect(await screen.findByText('1000.0 bytes/s')).toBeTruthy();
    expect(getByText('12.5 packets/s')).toBeTruthy();
    expect(getByText(/linux \/proc\/net\/dev interface row/)).toBeTruthy();
    expect(getByLabelText('Interface')).toBeTruthy();
    expect(getAllByText('Waiting: waiting for baseline')).toHaveLength(2);
  });

  it('does not relabel a mismatched interface unit as a healthy packet rate', async () => {
    const { queryByText } = renderWithProviders(
      <NetworkDetailView
        metrics={null}
        detailedMetrics={{ networkDetails: { interfaces: [{
          name: 'eth0', up: true,
          receivePacketsPerSecond: { ...measured(12.5, 'bytes/second'), provenance: 'linux /proc/net/dev interface row' },
        }] } } as never}
        metricHistory={null}
        onBack={() => undefined}
      />,
    );
    await openSection('Interface health');
    expect(await screen.findByText('Measurement unit does not match expected packets/second')).toBeTruthy();
    expect(queryByText('12.5 packets/s')).toBeNull();
  });
});
