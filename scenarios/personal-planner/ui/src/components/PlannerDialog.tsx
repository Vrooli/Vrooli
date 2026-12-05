import { useLayoutEffect, useRef, type ComponentProps, type ReactNode } from "react";
import { getSpatialNav } from "@vrooli/iframe-bridge/spatial";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1.3.8";
import { OverlayActionBar, type OverlayActionList } from "@vrooli/react-component-library/OverlayActionBar/1";

type PlannerDialogProps = Omit<ComponentProps<typeof ResponsiveDialog>, "title" | "footer"> & {
  title: ReactNode;
  description?: ReactNode;
  actions?: OverlayActionList;
};

function DialogTitle({ open, children }: { open: boolean; children: ReactNode }) {
  const title = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const controller = getSpatialNav();
    const dialog = title.current?.closest<HTMLElement>('[role="dialog"]');
    if (!open || !controller || !dialog) return;
    const removeScope = controller.registerScope(dialog);
    const removeAction = controller.registerActionHandler(dialog, (action) => {
      if (action !== "back") return false;
      dialog.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      return true;
    });
    return () => {
      removeAction();
      removeScope();
    };
  }, [open]);
  return <span ref={title} className="planner-dialog-title">{children}</span>;
}

export function PlannerDialog({ title, description, ariaLabel, contentPadding = "comfortable", actions, ...props }: PlannerDialogProps) {
  return <ResponsiveDialog
    {...props}
    footer={actions ? <OverlayActionBar className="flex-row-reverse" actions={actions} /> : undefined}
    ariaLabel={ariaLabel ?? (typeof title === "string" ? title : undefined)}
    contentPadding={contentPadding}
    title={<DialogTitle open={props.open === true}><span>{title}</span>{description && <small>{description}</small>}</DialogTitle>}
  />;
}
