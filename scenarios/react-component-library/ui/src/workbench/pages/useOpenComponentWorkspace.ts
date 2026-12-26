import { useCallback, useState } from "react";
import { useNavigate } from "react-router-dom";

import type { CatalogAsset } from "../../api/components";
import type { Workspace } from "../../api/workspaces";
import { workspacePath } from "../../routes";
import type { WorkbenchStory } from "../data";
import type { Device } from "../component/InContextStage";
import { placeComponent } from "../component/placement";
import type { Template } from "../templates/spec";
import { createComponentWorkspace } from "../workspaces/componentContext";

const REFERENCE_WIDTH: Record<Device, number> = { phone: 390, tablet: 834, desktop: 1180 };

/**
 * Opens the selected fixture in its own workspace, placed where the context
 * view placed it. It owns the in-flight flag and the failure message so the
 * page only decides when to ask.
 */
export function useOpenComponentWorkspace({
  asset,
  story,
  template,
  curatedWorkspace,
  device,
  preferredSlot,
}: {
  asset?: CatalogAsset;
  story?: WorkbenchStory;
  template: Template | null;
  curatedWorkspace?: Workspace | null;
  device: Device;
  preferredSlot: string | null;
}) {
  const navigate = useNavigate();
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const open = useCallback(async () => {
    if (!asset || !story || !curatedWorkspace || opening) return;
    setOpening(true);
    setError(null);
    try {
      const placement = template
        ? placeComponent({
            spec: template.spec,
            asset,
            viewportWidth: REFERENCE_WIDTH[device],
            preferredSlotId: preferredSlot,
          })
        : null;
      const workspace = await createComponentWorkspace({
        templateWorkspace: curatedWorkspace,
        componentId: asset.id,
        storyId: story.id,
        componentVersion: story.version,
        preferredSlotId: placement?.chosen?.slotId,
        preferredSlotRole: placement?.chosen?.role,
      });
      void navigate(workspacePath(workspace.id));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not open workspace.");
    } finally {
      setOpening(false);
    }
  }, [asset, curatedWorkspace, device, navigate, opening, preferredSlot, story, template]);

  return { open, opening, error, clearError: useCallback(() => setError(null), []) };
}
