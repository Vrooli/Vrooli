import type { ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { KeyRound, CreditCard } from "lucide-react";
import "./account.css";

export function AccountSurface({
  title,
  children,
  compact = false,
}: {
  title: string;
  children: ReactNode;
  compact?: boolean;
}) {
  return (
    <section className="account-horizon" aria-label={title}>
      <div className={compact ? "horizon compact" : "horizon"}>
        <div className="landscape" aria-hidden="true" />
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
}: {
  description: string;
  children?: ReactNode;
  onSignIn?: () => void;
  onManage?: () => void;
  onCompare?: () => void;
  busy: boolean;
}) {
  return (
    <section
      aria-label="Subscription and access"
      data-testid="monetization-account-panel"
    >
      <AccountSurface title={onSignIn ? "Sign in to Vrooli" : "Your account"}>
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
              <KeyRound aria-hidden size={18} />
              <span>{busy ? "Connecting…" : "Sign in"}</span>
            </span>
          </Button>
        )}
        {onManage && (
          <Button
            variant={onSignIn ? "secondary" : "primary"}
            onClick={onManage}
          >
            <span className="account-action">
              <CreditCard aria-hidden size={18} />
              Manage billing
            </span>
          </Button>
        )}
        {onCompare && (
          <Button variant="secondary" onClick={onCompare}>
            Compare plans
          </Button>
        )}
      </AccountSurface>
    </section>
  );
}
