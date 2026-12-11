import type { InputHTMLAttributes } from "react";
import { cn } from "../../lib/utils";

// The telemetry picker relies on the browser owning the file input's value.
export function Input({
  className,
  ...props
}: InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      className={cn(
        "flex h-11 w-full rounded-lg border border-white/20 bg-white/5 px-4 py-2 text-base text-slate-50 placeholder:text-slate-500 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/50 disabled:cursor-not-allowed disabled:opacity-50 md:text-sm",
        className,
      )}
      {...props}
    />
  );
}
