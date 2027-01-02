import { useCallback } from "react";
import { useToastActions } from "@vrooli/react-component-library/ToastManager/1";

export type NotificationKind = "success" | "error" | "info" | "progress";

export interface NotificationInput {
  kind: NotificationKind;
  message: string;
  description?: string;
  key?: string;
  action?: { label: string; onClick: () => void };
  durationMs?: number;
}

/** Maps swarm actions onto the shared notification manager. */
export function useNotification() {
  const actions = useToastActions();
  const notify = useCallback((input: NotificationInput) => {
    let id = "";
    id = actions.push({
      tone: input.kind === "progress" ? "info" : input.kind,
      title: input.message,
      message: input.description,
      dedupeKey: input.key,
      durationMs: input.durationMs ?? (input.kind === "error" ? 0 : undefined),
      action: input.action && {
        label: input.action.label,
        onSelect: () => {
          try {
            input.action?.onClick();
          } finally {
            actions.dismiss(id);
          }
        },
      },
    });
    return id;
  }, [actions]);

  return { notify };
}
