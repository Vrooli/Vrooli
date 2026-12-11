import type { LabelHTMLAttributes } from "react";
import { cn } from "../../lib/utils";

export { Input } from "@vrooli/react-component-library/Input/1.3.6";

export function Label({ className, ...props }: LabelHTMLAttributes<HTMLLabelElement>) {
  return (
    <label
      className={cn(
        "text-sm font-medium text-slate-200 leading-none peer-disabled:cursor-not-allowed peer-disabled:opacity-70",
        className,
      )}
      {...props}
    />
  );
}
