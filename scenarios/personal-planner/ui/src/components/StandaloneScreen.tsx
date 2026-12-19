import type { ReactNode } from "react";

/**
 * A screen that stands alone over the sky, outside the Shell: the workspace
 * gate, the shared view and the crash fallback. One card on the plain sky
 * gradient, in the app's own dress (`.access-gate` / `.access-card`).
 */
export function StandaloneScreen({ labelledBy, className, children }: { labelledBy: string; className?: string; children: ReactNode }) {
  return (
    <main className="app access-gate" aria-labelledby={labelledBy}>
      <div className="world" aria-hidden="true"><div className="skyg" /></div>
      <div className={`glass strong card access-card${className ? ` ${className}` : ""}`}>{children}</div>
    </main>
  );
}
