import type { ReactNode } from 'react';
import type { SignInPurpose } from '../apps/registry';
import './appAside.css';

/** Retired: the side panel the sign-in page had before the valley. Nothing draws it. */
export interface AsideApp { id: string; name: string; accent: Record<`--${string}`, string> }
export interface AppAsideProps { app: AsideApp; purpose?: SignInPurpose; stage: 'start' | 'verify' | 'done' }

interface FrameProps {
  app: AsideApp;
  /** The app's drawing. On narrow screens it becomes a band above the card. */
  art: ReactNode;
  eyebrow: string;
  title: ReactNode;
  lede: string;
  /** What follows the lede: reassurance points, a route, … */
  children?: ReactNode;
}

/**
 * The frame for a registered app's aside: its drawing, then its words, with
 * the app's accent tokens scoped to this element only.
 */
export function AppAside({ app, art, eyebrow, title, lede, children }: FrameProps) {
  return (
    <aside className="auth-aside auth-app-aside" data-app={app.id} style={app.accent} aria-label={`About signing in to ${app.name}`}>
      <div className="auth-app-art">{art}</div>
      <p className="eyebrow auth-eyebrow">{eyebrow}</p>
      <h2 className="auth-aside-title">{title}</h2>
      <p className="auth-aside-lede">{lede}</p>
      {children}
    </aside>
  );
}
