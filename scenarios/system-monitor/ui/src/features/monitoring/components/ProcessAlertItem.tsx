import './ProcessAlertItem.css';

interface ProcessAlertItemProps {
  pid: number;
  name: string;
  variant: 'zombie' | 'high_thread' | 'leak_candidate';
  /** Additional process evidence such as thread count or memory usage */
  detail?: string;
}

export const ProcessAlertItem = ({ pid, name, variant, detail }: ProcessAlertItemProps) => (
  <div className="pool-item" data-variant={variant}>
    <span>{name} (PID: {pid})</span>
    {detail && <span className="process-alert-detail">{detail}</span>}
  </div>
);
