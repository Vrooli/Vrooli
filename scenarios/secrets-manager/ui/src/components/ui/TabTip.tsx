import { Info } from "lucide-react";
import { Button } from '@vrooli/react-component-library/Button/2';

interface TabTipProps {
  title: string;
  description: string;
  actionLabel?: string;
  onAction?: () => void;
}

export const TabTip = ({ title, description, actionLabel, onAction }: TabTipProps) => {
  return (
    <div className="flex items-start gap-3 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 px-4 py-3">
      <div className="mt-0.5 rounded-full border border-app-success/40 bg-app-success/10 p-2">
        <Info className="h-4 w-4 text-app-success" />
      </div>
      <div className="flex-1">
        <p className="text-sm font-semibold text-app-foreground">{title}</p>
        <p className="text-xs text-app-foreground/70">{description}</p>
      </div>
      {actionLabel && onAction ? (
        <Button size="sm" variant="secondary" onClick={onAction}>
          {actionLabel}
        </Button>
      ) : null}
    </div>
  );
};
