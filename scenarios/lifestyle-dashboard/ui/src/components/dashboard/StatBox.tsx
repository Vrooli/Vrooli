import type { HTMLAttributes } from "react";
import { cn } from "../../lib/utils";

export function StatBox({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cn("rounded-lg bg-slate-800/50 p-4", className)} {...props} />;
}
