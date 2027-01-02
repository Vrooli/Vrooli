import { HelpCircle } from "lucide-react";
import { Tooltip, TooltipContent, TooltipTrigger } from "@vrooli/react-component-library/Tooltip/1";

export function HelpTooltip({ content, className }: { content: React.ReactNode; className?: string }) {
  return (
    <Tooltip className={className}>
      <TooltipTrigger asChild>
        <button type="button" aria-label="More information" className="inline-flex items-center justify-center text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-neutral-slate-300)] transition-colors">
          <HelpCircle className="h-4 w-4" aria-hidden />
        </button>
      </TooltipTrigger>
      <TooltipContent>{content}</TooltipContent>
    </Tooltip>
  );
}
