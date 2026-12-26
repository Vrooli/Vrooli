import { Play, PanelRightOpen, Send } from "lucide-react";
import { useTranslation } from "react-i18next";

import { strings } from "../../consts/strings";
import { scriptRunPlan } from "../../lib/fileExecution";
import type { ViewerActionContext } from "@vrooli/file-viewer";

interface ViewerActionsProps {
  context: ViewerActionContext;
  /**
   * Hand this file to another session in the group.
   *
   * This is the operator's existing habit — open the plan from the Messages
   * view, read it, then pass it on — so it lives in the viewer's one actions
   * menu rather than as its own dedicated button.
   */
  onHandoff?: (resolvedPath: string) => void;
  onRun?: (resolvedPath: string, text: string) => void;
  /** Return to the side pane's own options (the pane chooser). */
  onPaneOptions?: () => void;
}

const menuItemClass = "fv-menu-link flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-start text-sm";

/**
 * Web Console's own entries in the shared file viewer's single actions menu:
 * hand a file to another session, run a script, or step back to the side pane's
 * options. Both session actions belong to sessions, so they live here and reach
 * the viewer through its menu-items slot.
 */
export function ViewerActions({ context, onHandoff, onRun, onPaneOptions }: ViewerActionsProps) {
  const { t } = useTranslation();
  const { path, model, text } = context;
  // The handoff only for a file with a resolved path: there is nothing to hand
  // over while the preview is still resolving, and a directory listing is not a
  // payload the operator meant to send.
  const canHandoff = Boolean(onHandoff && model && !model.archiveMember && path && model?.kind !== "directory");
  const canRun = Boolean(onRun && !model?.archiveMember && !text?.truncated && model?.kind === "code" && scriptRunPlan(path, text?.content ?? ""));
  if (!canHandoff && !canRun && !onPaneOptions) return null;
  return (
    <>
      {canHandoff && (
        <button type="button" role="menuitem" data-testid="handoff-file-viewer" className={menuItemClass}
          onClick={() => { onHandoff?.(path); }}>
          <Send className="h-3.5 w-3.5" aria-hidden="true" />
          {t(strings.fileViewerActions.handOffTitle)}
        </button>
      )}
      {canRun && (
        <button type="button" role="menuitem" data-testid="run-file-viewer" className={menuItemClass}
          onClick={() => { onRun?.(path, text?.content ?? ""); }}>
          <Play className="h-3.5 w-3.5" aria-hidden="true" />
          {t(strings.fileViewerActions.run)}
        </button>
      )}
      {onPaneOptions && (
        <button type="button" role="menuitem" data-testid="file-preview-pane-options" className={menuItemClass}
          onClick={onPaneOptions}>
          <PanelRightOpen className="h-3.5 w-3.5" aria-hidden="true" />
          Pane options
        </button>
      )}
    </>
  );
}
