import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useState, type ReactNode } from "react";
import { ChevronDown } from "lucide-react";
import { cn } from "../../lib/utils";

export interface CollapsibleProps {
  title: string;
  badge?: ReactNode;
  defaultOpen?: boolean;
  className?: string;
  children: ReactNode;
}

export function Collapsible({
  title,
  badge,
  defaultOpen = false,
  className,
  children,
}: CollapsibleProps) {
  const [isOpen, setIsOpen] = useState(defaultOpen);

  return (
    <div
      className={cn(
        "rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-contrast-light)]/5",
        className
      )}
    >
      <RclButton
        type="button"
        onClick={() => setIsOpen(!isOpen)}
        className="w-full flex items-center justify-between p-4 text-left hover:bg-[color:var(--color-contrast-light)]/5 transition-colors rounded-t-lg"
      >
        <div className="flex items-center gap-3">
          <span className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">{title}</span>
          {badge}
        </div>
        <ChevronDown
          className={cn(
            "h-4 w-4 text-[color:var(--color-neutral-slate-500)] transition-transform duration-200",
            isOpen && "rotate-180"
          )}
        />
      </RclButton>
      {isOpen && (
        <div className="px-4 pb-4 pt-0 border-t border-[color:var(--color-contrast-light)]/5">
          {children}
        </div>
      )}
    </div>
  );
}
