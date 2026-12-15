import { RefreshCw } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { Button as RclButton } from '@vrooli/react-component-library/Button/2';
import { formatCompactAge } from '../utils/formatters';


interface ConnectionStatusBannerProps {
  isStale: boolean;
  paused?: boolean;
  lastSuccessfulFetch: Date | null;
  onRefresh: () => void;
}

export function ConnectionStatusBanner({ isStale, paused = false, lastSuccessfulFetch, onRefresh }: ConnectionStatusBannerProps) {
  const [, setTick] = useState(0);

  // Update relative time display every 5 seconds
  useEffect(() => {
    if (!isStale) return;
    const id = setInterval(() => { setTick(t => t + 1); }, 5000);
    return () => { clearInterval(id); };
  }, [isStale]);

  if (!isStale) return null;

  const age = lastSuccessfulFetch
    ? <> · <time aria-hidden="true" dateTime={lastSuccessfulFetch.toISOString()}>{formatCompactAge((Date.now() - lastSuccessfulFetch.getTime()) / 1000)} ago</time></>
    : null;
  const title = paused ? 'Monitoring paused' : lastSuccessfulFetch ? 'Updates delayed' : 'No readings yet';
  const context = lastSuccessfulFetch ? 'Showing the last known reading.' : 'No reading has arrived yet.';

  return (
    <Alert
      tone="warning"
      title={title}
      description={<>{context}{age}</>}
      actions={<RclButton type="button" onClick={onRefresh} variant="secondary" size="sm" shape="square">
        <RefreshCw size={14} aria-hidden="true" />
        Refresh now
      </RclButton>}
    />
  );
}
