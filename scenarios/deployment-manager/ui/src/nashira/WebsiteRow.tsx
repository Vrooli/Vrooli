import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";

export function Row({
  icon: Icon,
  title,
  sub,
  children,
}: {
  icon: LucideIcon;
  title: string;
  sub: string;
  children?: ReactNode;
}) {
  return (
    <div className="drow">
      <Icon size={23} />
      <div>
        <strong>{title}</strong>
        <small>{sub}</small>
      </div>
      {children}
    </div>
  );
}
