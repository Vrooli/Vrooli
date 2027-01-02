import { Spinner } from "@vrooli/react-component-library/Spinner/1";

interface EventLoadingIndicatorProps {
  label?: string;
}

export function EventLoadingIndicator({ label = "Loading..." }: EventLoadingIndicatorProps) {
  return (
    <div className="flex items-center gap-2 text-[var(--color-muted-foreground)]" data-testid="spinner">
      <Spinner label={label} />
      <span className="text-sm">{label}</span>
    </div>
  );
}
