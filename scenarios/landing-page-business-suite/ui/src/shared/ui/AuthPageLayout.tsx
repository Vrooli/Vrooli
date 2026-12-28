import { Fragment, type ReactNode } from 'react';
import { Rabbit } from '../../surfaces/public-landing/night/Marks';
import { ValleyScene } from '../../surfaces/public-landing/night/ValleyScene';
import type { ValleyOptions } from '../../surfaces/public-landing/night/valley';
import { SiteShell } from '../../surfaces/public-landing/site/SiteShell';
import '../../surfaces/user-auth/auth.css';

interface AuthPageLayoutProps {
  children: ReactNode;
  /** Visible heading, when the children do not render their own. */
  title?: string;
  subtitle?: string;
  /** Document title when the visible heading lives in the children. */
  pageTitle?: string;
  description?: string;
  /** Changes when the step changes, so each step arrives as its own. */
  stepKey?: string;
  /** The registered app that sent the person here. */
  app?: { name: string; icon: string };
  /** How many windows are lit, out of seven. */
  lights?: number;
  /** Signed in: the sun is up. */
  day?: boolean;
  /** Room for a request with details to read. */
  wide?: boolean;
  /** Help that is not a step, under the panel. */
  below?: ReactNode;
}

const VALLEY = (width: number): ValleyOptions => width < 861
  ? { horizon: 0.72, sunX: 0.84, moonDrop: 0.02, moonY: 0.05, village: [[0.13, 0.84, 0.8], [0.3, 0.81, 0.62], [0.46, 0.85, 0.85], [0.63, 0.81, 0.66], [0.78, 0.855, 0.9], [0.92, 0.815, 0.6], [0.38, 0.9, 0.7]] }
  : { horizon: 0.6, sunX: 0.86, moonDrop: 0.04, village: [[0.08, 0.82, 1.05], [0.17, 0.76, 0.8], [0.27, 0.85, 1.1], [0.73, 0.77, 0.82], [0.8, 0.86, 1.15], [0.9, 0.78, 0.85], [0.96, 0.88, 1]] };

/** Every sign-in step is the same panel in the same place. Sign-in pages are never indexed. */
export function AuthPageLayout({ children, title, subtitle, pageTitle, description, stepKey, app, lights = 0, day = false, wide = false, below }: AuthPageLayoutProps) {
  return (
    <SiteShell
      meta={{ title: pageTitle ?? title ?? 'Sign in', description: description ?? subtitle ?? 'Sign in to your account.', noindex: true }}
      chrome="minimal" className="nx-door" world={day ? 'morning' : 'vrooli'}
      scenery={<ValleyScene hour={day ? 31 : 21.6} lights={day ? 7 : lights} options={VALLEY} className="auth-valley" />}
    >
      <div className={`auth-panel ${wide ? 'auth-panel-wide' : ''}`.trim()}>
        <section className="auth-card" data-step={stepKey}>
          {app && <div className="auth-pair" aria-hidden="true"><img src={app.icon} alt="" width={48} height={48} /><i /><Rabbit /></div>}
          {(title || subtitle) && (
            <header className="auth-head">
              {title && <h1>{title}</h1>}
              {subtitle && <p>{subtitle}</p>}
            </header>
          )}
          <Fragment key={stepKey}>{children}</Fragment>
        </section>
        {below && <div className="auth-below">{below}</div>}
      </div>
    </SiteShell>
  );
}
