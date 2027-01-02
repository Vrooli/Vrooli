import type { ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ArrowRight } from "lucide-react";
import "./account.css";

export function AccountSurface({
  title,
  children,
  compact = false,
  art,
}: {
  title: string;
  children: ReactNode;
  compact?: boolean;
  /** A host illustration that explains this state; the horizon is the fallback. */
  art?: ReactNode;
}) {
  return (
    <section className="account-horizon" aria-label={title}>
      <div className={compact ? "horizon compact" : "horizon"}>
        {art ? <div className="art">{art}</div> : <div className="landscape" aria-hidden="true" />}
        <div className="account-body">
          <h2>{title}</h2>
          {children}
        </div>
      </div>
    </section>
  );
}

export function AccountEntry({
  description,
  children,
  onSignIn,
  onCompare,
  onManage,
  busy,
  art,
  more,
}: {
  description: string;
  children?: ReactNode;
  onSignIn?: () => void;
  onManage?: () => void;
  onCompare?: () => void;
  busy: boolean;
  art?: ReactNode;
  /** Rarely needed ways in (an administrator token, store billing). */
  more?: ReactNode;
}) {
  return (
    <section
      aria-label="Subscription and access"
      data-testid="monetization-account-panel"
    >
      <AccountSurface title="Your Vrooli account" art={art}>
        <div data-testid="account-overview-card">
          <span
            role="status"
            data-testid="account-status"
            className="account-state"
          >
            Not signed in
          </span>
          <p className="account-copy">{description}</p>
        </div>
        {children}
        {onSignIn && (
          <Button disabled={busy} onClick={onSignIn}>
            <span className="account-action">
              <span>{busy ? "Opening Vrooli…" : "Sign in or create account"}</span>
              <ArrowRight aria-hidden size={18} />
            </span>
          </Button>
        )}
        {(onCompare || onManage) && (
          <p className="account-links">
            {onCompare && <button type="button" className="account-text-link" onClick={onCompare}>Compare plans</button>}
            {onCompare && onManage && <span aria-hidden="true">·</span>}
            {onManage && <button type="button" className="account-text-link" onClick={onManage}>Billing on vrooli.com</button>}
          </p>
        )}
        {more}
      </AccountSurface>
    </section>
  );
}
