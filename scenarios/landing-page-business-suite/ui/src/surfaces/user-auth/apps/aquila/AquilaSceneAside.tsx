import { KeyRound, MoonStar, PanelsTopLeft } from 'lucide-react';
import { AppAside } from '../../components/AppAside';
import type { AppAsideProps } from '../registry';
import { AquilaScene } from './AquilaScene';
import './aquila.css';

/** Alternative A: the dusk scene leads; reassurance follows. */
export function AquilaSceneAside({ app, purpose }: AppAsideProps) {
  const credits = purpose === 'credits';
  return (
    <AppAside
      app={app}
      art={<AquilaScene />}
      eyebrow={`${app.name} · Vrooli account`}
      title={credits ? <>Add credits.<br /><span>Keep working.</span></> : <>One account.<br /><span>Every session.</span></>}
      lede={credits
        ? `Credits keep your sessions running when a plan’s limit is reached, and ${app.name} picks up where you left off.`
        : `Sign in with your Vrooli account and ${app.name} picks up where you left off.`}
    >
      <ul className="auth-points">
        <li>
          <span className="auth-point-icon" aria-hidden="true"><KeyRound /></span>
          <span><strong>No password</strong><span>We email a 6-digit code. New here? The same code creates your account.</span></span>
        </li>
        {credits && (
          <li>
            <span className="auth-point-icon" aria-hidden="true"><MoonStar /></span>
            <span><strong>Credits when you need them</strong><span>Add credits once you’re in. Your account keeps the balance.</span></span>
          </li>
        )}
        <li>
          <span className="auth-point-icon" aria-hidden="true"><PanelsTopLeft /></span>
          <span><strong>Back where you were</strong><span>{app.name} reopens the same workspace and session.</span></span>
        </li>
      </ul>
    </AppAside>
  );
}
