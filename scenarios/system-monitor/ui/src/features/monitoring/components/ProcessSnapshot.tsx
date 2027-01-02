import './ProcessSnapshot.css';
import { useState } from 'react';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { DetailedMetrics } from '../../../types';
import { processCpuPercent } from '../../metrics/components/MetricRenderHelpers';

type Order = 'CPU' | 'Memory';

export function ProcessSnapshot({ data, frozen, initialOrder = 'Memory' }: { initialOrder?: Order; data: DetailedMetrics; frozen: boolean }) {
  const [order, setOrder] = useState<Order>(initialOrder);
  const rows = (order === 'Memory' ? data.memoryDetails : data.cpuDetails)?.topProcesses ?? [];
  const ranked = rows.flatMap(item => {
    const cpu = processCpuPercent(item);
    const memory = Number.isFinite(item.memoryMb) && item.memoryMb >= 0 ? item.memoryMb : undefined;
    const rank = order === 'Memory' ? memory : cpu;
    if (rank === undefined || !Number.isSafeInteger(item.pid) || item.pid < 0 || !item.name.trim()) return [];
    return [{ name: item.name, pid: item.pid, cpu, memory, rank }];
  }).sort((a, b) => b.rank - a.rank).slice(0, 5);
  const observed = data.timestamp && timestampDate(data.timestamp);
  return <section className="process-snapshot" aria-labelledby="snapshot-heading">
    <header>
      <h2 id="snapshot-heading">Top processes</h2>
      <span>{frozen && 'Frozen · '}{observed && Number.isFinite(+observed) ? observed.toLocaleTimeString() : 'Time unknown'}</span>
    </header>
    <table>
      <thead><tr><th>Process</th><th>PID</th>
        {(['CPU', 'Memory'] as const).map(label => <th key={label} aria-sort={order === label ? 'descending' : undefined}>
          <button type="button" aria-label={'Rank by ' + label} onClick={() => { setOrder(label); }}>{label}{order === label && ' ↓'}</button>
        </th>)}
      </tr></thead>
      <tbody>{ranked.map(row => <tr key={row.pid}>
        <th scope="row" title={row.name}>{row.name}</th><td>{row.pid}</td>
        <td>{row.cpu === undefined ? '—' : row.cpu.toFixed(1) + '%'}</td>
        <td>{row.memory === undefined ? '—' : row.memory.toLocaleString(undefined, { maximumFractionDigits: 1 }) + ' MB'}</td>
      </tr>)}</tbody>
    </table>
    {!ranked.length && <p>No measured {order.toLowerCase()} samples for this snapshot.</p>}
  </section>;
}
