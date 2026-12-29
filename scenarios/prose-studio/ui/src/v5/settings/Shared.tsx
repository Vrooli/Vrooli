import type { ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
export function Item({
  name,
  hint,
  status,
  on,
  children,
}: {
  name: string;
  hint: ReactNode;
  status?: string;
  on?: boolean;
  children?: ReactNode;
}) {
  return (
    <div className="st-item">
      <div>
        <strong>{name}</strong>
        {status && (
          <span className={on ? "st-status st-on" : "st-status"}>{status}</span>
        )}
        <div className="quiet">{hint}</div>
      </div>
      {children && <div>{children}</div>}
    </div>
  );
}
export function Jump({ to, children }: { to: string; children: ReactNode }) {
  const location = useLocation();
  return (
    <Link
      state={location.state as unknown}
      className="link"
      to={"/settings/" + to}
    >
      {children} →
    </Link>
  );
}
export function External({
  href,
  children,
}: {
  href?: string;
  children: ReactNode;
}) {
  return href ? (
    <a className="outline" target="_blank" rel="noreferrer" href={href}>
      {children} ↗
    </a>
  ) : null;
}
