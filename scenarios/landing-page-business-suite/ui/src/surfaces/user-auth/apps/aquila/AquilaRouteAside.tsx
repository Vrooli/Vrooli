import { Check, DoorOpen, MoonStar, SquareTerminal } from 'lucide-react';
import type { ReactNode } from 'react';
import { AppAside } from '../../components/AppAside';
import type { AppAsideProps } from '../registry';
import { AquilaOutcome } from './AquilaOutcome';
import './aquila.css';

interface Stop {
  key: string;
  icon: ReactNode;
  title: string;
  body: string;
}

/** Alternative B: the outcome leads, then the route that gets there. */
export function AquilaRouteAside({ app, purpose, stage }: AppAsideProps) {
  const credits = purpose === 'credits';
  const stops: Stop[] = [
    { key: 'account', icon: <DoorOpen />, title: 'Your account', body: 'Sign in, or create it with the same emailed code.' },
    ...(credits ? [{ key: 'credits', icon: <MoonStar />, title: 'Add credits', body: 'Choose how many. Your account keeps the balance.' }] : []),
    { key: 'session', icon: <SquareTerminal />, title: `Back in ${app.name}`, body: 'The same workspace and session, where you stopped.' },
  ];
  // Signing in is the first stop; once it is done the next one is current.
  const current = stage === 'done' ? 1 : 0;
  return (
    <AppAside
      app={app}
      art={<AquilaOutcome />}
      eyebrow={`${app.name} · Vrooli account`}
      title={credits ? <>Your session is<br /><span>one top-up away.</span></> : <>Your session is<br /><span>right where you left it.</span></>}
      lede={credits
        ? `Credits keep ${app.name} running when a plan’s limit is reached.`
        : `Sign in with your Vrooli account to carry on in ${app.name}.`}
    >
      <ol className="aq-route" aria-label={`Steps back to ${app.name}`}>
        {stops.map((stop, index) => {
          const state = index < current ? 'done' : index === current ? 'current' : 'next';
          return (
            <li key={stop.key} className="aq-route-stop" data-state={state} aria-current={state === 'current' ? 'step' : undefined}>
              <span className="aq-route-mark" aria-hidden="true">{state === 'done' ? <Check /> : stop.icon}</span>
              <span className="aq-route-text"><strong>{stop.title}</strong><span>{stop.body}</span></span>
            </li>
          );
        })}
      </ol>
    </AppAside>
  );
}
