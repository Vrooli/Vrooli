import { Progress } from '@vrooli/react-component-library/Progress/1';
import { LOADING_INDICATOR_DELAY_MS } from '../asyncPresentation';
import { usePendingIndicator } from '../hooks/usePendingIndicator';
import './AsyncProgress.css';

/** Signal sustained code loading without substituting a fabricated layout. */
export function AsyncProgress({
  label = 'Opening view',
}: { label?: string }) {
  const visible = usePendingIndicator(true, LOADING_INDICATOR_DELAY_MS);
  return (
    <div className="async-progress" aria-busy="true">
      {visible && <>
        <span className="rcl-visually-hidden" role="status">{label}</span>
        <Progress className="async-progress__bar" mode="indeterminate" label={label} size="sm" aria-hidden="true" />
      </>}
    </div>
  );
}
