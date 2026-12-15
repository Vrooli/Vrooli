import type { ReactNode } from 'react';
import { SignalMotion } from '../motion/SignalMotion';
import './SignalDial.css';

export function SignalDial({ percent, threshold, elevated = false, animated, children }: {
  percent?: number;
  threshold?: number;
  elevated?: boolean;
  animated: boolean;
  children: ReactNode;
}) {
  return (
      <div className="focus-dial">
        {animated && percent !== undefined && percent > 0 && <SignalMotion percent={percent} elevated={elevated} />}
        <svg aria-hidden="true" viewBox="0 0 200 200">
          <circle cx="100" cy="100" r="91" pathLength="100" strokeDasharray=".13 .87" strokeWidth="5" stroke="var(--color-text-secondary)" opacity=".55" />
          <circle cx="100" cy="100" r="92" pathLength="100" strokeDasharray=".2 9.8" strokeWidth="8" />
          <circle cx="100" cy="100" r="85" strokeWidth="2.5" stroke="var(--color-border-strong)" />
          {threshold !== undefined && <path transform={`rotate(${String(threshold * 3.6)} 100 100)`}
            d="M97 2H103L100 11Z" stroke="none" fill="var(--color-warning-foreground)" />}
          {percent !== undefined && percent > 0 && <g transform="rotate(-90 100 100)">
            <circle className="focus-ribbon" cx="100" cy="100" r="78" pathLength="100" strokeWidth="10" strokeDasharray={`${String(percent)} 100`} />
            <circle className="focus-arc" cx="100" cy="100" r="85" pathLength="100" strokeWidth="2.5" strokeDasharray={`${String(percent)} 100`} />
            <circle className="focus-arc" transform={`rotate(${String(percent * 3.6)} 100 100)`} cx="185" cy="100" r="3.5" fill="white" strokeWidth="3" />
          </g>}
        </svg>
        <div>{children}</div>
      </div>
  );
}
