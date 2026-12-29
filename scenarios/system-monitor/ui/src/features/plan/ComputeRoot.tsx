import { ComputeProvider, Note, useCompute, type ComputeProviderProps, type PanelRequest } from '@vrooli/compute-ui';
import '@vrooli/compute-ui/styles.css';
import { Unplug } from 'lucide-react';
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { usePanelsOnTop } from '../../shared/signIn/usePanelsOnTop';
import { currentClients, pageLocale, queryClient } from './client';
import './look.css';
import { chosenStart } from './start';

/** A panel another part of the app asks for. The id tells one ask from the next. */
export interface Ask {
  id: number;
  panel: PanelRequest;
}

interface ComputeRootProps {
  ask?: Ask | undefined;
  /** Compute Manager's own address, or empty when it can't be found. */
  computeManagerURL: string;
  children?: ReactNode;
}

/** Where Compute Manager keeps each. An agent's question waits at the top of its first page. */
const pages = { home: '/', ask: '/', more: '/get-more', costs: '/costs', accounts: '/accounts', account: '/accounts', watcher: '/accounts' };

function Asked({ ask }: { ask: Ask | undefined }) {
  const { open, openOver } = useCompute();
  const opened = useRef<number>(undefined);
  useEffect(() => {
    if (!ask || opened.current === ask.id) return;
    opened.current = ask.id;
    // The sign-in comes over whatever needed it, which stays as it was.
    (ask.panel.kind === 'sign-in' ? openOver : open)(ask.panel);
  }, [ask, open, openOver]);
  return null;
}

/** Connects the shared panels to this app's services, and to Compute Manager's pages. */
export function ComputeRoot({ ask, computeManagerURL, children }: ComputeRootProps) {
  const [notFound, setNotFound] = useState(false);
  const start = chosenStart();
  usePanelsOnTop();
  const go = useCallback<ComputeProviderProps['go']>(place => {
    if (place.to === 'url') {
      window.open(place.href, '_blank', 'noopener');
      return;
    }
    // Money, accounts and the computers themselves have their pages in Compute Manager. It opens beside this one.
    setNotFound(!computeManagerURL);
    if (!computeManagerURL) return;
    const page = place.to === 'computer' ? `/computers/${encodeURIComponent(place.id)}` : pages[place.to];
    window.open(computeManagerURL.replace(/\/+$/, '') + page, '_blank', 'noopener');
  }, [computeManagerURL]);
  return (
    <ComputeProvider
      clients={currentClients()}
      locale={pageLocale()}
      go={go}
      queryClient={queryClient}
      {...(start?.clock ? { clock: start.clock } : {})}
      {...(start?.timeZone ? { timeZone: start.timeZone } : {})}
      {...(start?.panels ? { startWith: start.panels } : {})}
    >
      <Asked ask={ask} />
      {notFound && !computeManagerURL && (
        <div className="vc plan-alert" role="alert"><Note hot icon={Unplug}>Compute Manager isn’t running, so its pages can’t open.</Note></div>
      )}
      {children}
    </ComputeProvider>
  );
}
