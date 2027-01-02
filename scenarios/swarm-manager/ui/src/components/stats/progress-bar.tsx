import { cn } from "../../lib/utils";
import { toBarPercent } from "../../lib/stats-format-utils";
import { ProgressFill } from "../ui/progress-fill";

interface ProgressBarProps {
  value: number;
  max: number;
  color?: string;
  className?: string;
}

export function ProgressBar({
  value,
  max,
  color = "bg-cyan-500",
  className,
}: ProgressBarProps) {
  const width = toBarPercent(value, max);
  const fillColor = color.replace("bg-", "text-");

  return (
    <div className={cn("h-2 w-full rounded-full bg-app-surface-muted", className)}>
      <ProgressFill value={width} className="h-2 rounded-full" fillClassName={fillColor} />
    </div>
  );
}
