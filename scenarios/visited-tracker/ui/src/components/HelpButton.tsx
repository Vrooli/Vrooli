import { HelpCircle } from "lucide-react";
import { Tooltip, TooltipContent, TooltipTrigger } from "@vrooli/react-component-library/Tooltip/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

interface HelpButtonProps {
  content: string;
}

export function HelpButton({ content }: HelpButtonProps) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <RclButton
          type="button"
          className="inline-flex items-center justify-center text-slate-400 hover:text-slate-50 transition-colors"
          aria-label="Help"
        >
          <HelpCircle className="h-4 w-4" />
        </RclButton>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs">
        <p className="text-xs leading-relaxed">{content}</p>
      </TooltipContent>
    </Tooltip>
  );
}
