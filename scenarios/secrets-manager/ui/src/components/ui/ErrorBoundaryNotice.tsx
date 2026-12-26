import { X } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

export function ErrorBoundaryNotice({
  message,
  actionLabel,
  onAction,
}: {
  message: string;
  actionLabel?: string;
  onAction?: () => void;
}) {
  return (
    <div className="notice notice-error" role="alert">
      <X size={16} />
      <span>{message}</span>
      {onAction && actionLabel && (
        <RclButton className="button button-quiet" onClick={onAction}>
          {actionLabel}
        </RclButton>
      )}
    </div>
  );
}
