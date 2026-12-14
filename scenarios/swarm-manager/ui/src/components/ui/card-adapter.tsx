import { Card as SharedCard } from "@vrooli/react-component-library/Card/1";
import type { HTMLAttributes, ReactNode } from "react";
import { cn } from "../../lib";

type Padding = "none" | "sm" | "default" | "lg";

interface CardAdapterProps extends Omit<HTMLAttributes<HTMLDivElement>, "children"> {
  children: ReactNode;
  padding?: Padding;
  interactive?: boolean;
  centered?: boolean;
}

const paddingClass: Record<Padding, string> = {
  none: "",
  sm: "p-4",
  default: "p-6",
  lg: "p-8",
};

/** Bridges the removed local Card API to the adopted shared Card asset. */
export function Card({
  children,
  className,
  padding = "default",
  interactive = false,
  centered = false,
  ...props
}: CardAdapterProps) {
  return (
    <SharedCard
      className={cn(
        "rounded-xl border border-white/10 bg-app-surface-muted/30",
        paddingClass[padding],
        interactive && "transition cursor-pointer hover:border-cyan-500/50 hover:bg-app-surface-muted/50",
        centered && "text-center",
        className,
      )}
      {...props}
    >
      {children}
    </SharedCard>
  );
}
