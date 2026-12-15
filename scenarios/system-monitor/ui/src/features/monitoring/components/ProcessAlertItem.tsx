import './ProcessAlertItem.css';

interface ProcessAlertItemProps {
  pid: number;
  name: string;
  variant: 'zombie' | 'high_thread' | 'leak_candidate';
  /** Extra info displayed before the kill button (e.g. thread count, memory) */
  detail?: string;
}

export const ProcessAlertItem = ({ pid, name, variant, detail }: ProcessAlertItemProps) => (
  <div className="pool-item" data-variant={variant}>
    <span>{name} (PID: {pid})</span>
    {detail && <span className="process-alert-detail">{detail}</span>}
  </div>
);
