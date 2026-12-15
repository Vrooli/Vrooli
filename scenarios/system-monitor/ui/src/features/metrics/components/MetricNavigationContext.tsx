import type { MetricNavigationState } from '../navigationState';
import './MetricNavigationContext.css';

interface MetricNavigationContextProps {
  state: MetricNavigationState;
  subject: string;
  pathname: string;
}

const dateLabel = (value?: string) => value && Number.isFinite(Date.parse(value))
  ? new Date(value).toLocaleString()
  : undefined;

export function MetricNavigationContext({ state, subject, pathname }: MetricNavigationContextProps) {
  const condition = state.condition?.subject === subject && pathname === `/metrics/${state.condition.target}`
    ? state.condition
    : undefined;
  if (!condition) return null;
  return (
    <div className="metric-navigation-context">
      {condition && <section className="metric-navigation-context__item" aria-label="Originating condition">
        <p className="metric-navigation-context__summary">
          <span>Overview condition</span>
          <strong data-severity={condition.alert.severity}>{condition.alert.severity.toUpperCase()} · {condition.alert.category}</strong>
          <span>{condition.revalidated ? 'Status checked on arrival' : 'Status not rechecked'}</span>
        </p>
        <details>
          <summary>Condition evidence</summary>
          <p>{condition.alert.message}</p>
          {condition.alert.details && <p>{condition.alert.details}</p>}
          <p>{dateLabel(condition.alert.timestamp) ? `Active since ${dateLabel(condition.alert.timestamp)}` : 'Activation time unavailable'}.</p>
          {condition.evaluatedAt && <p>Last evaluation at navigation: {dateLabel(condition.evaluatedAt) ?? 'time unavailable'}.</p>}
          <p>Overview window at navigation: {condition.windowStart && dateLabel(condition.windowStart) && condition.windowEnd && dateLabel(condition.windowEnd)
            ? `${dateLabel(condition.windowStart)} – ${dateLabel(condition.windowEnd)}`
            : 'bounds unavailable'}.</p>
        </details>
      </section>}
    </div>
  );
}
