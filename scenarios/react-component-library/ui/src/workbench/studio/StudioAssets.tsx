import { useRef, useState } from "react";
import { Crop, ImagePlus, Plus, Trash2, Upload } from "lucide-react";

import { useTranslation } from "../../i18n";
import { Empty, WbButton } from "../primitives";
import type { ReferenceUpload } from "./assets";
import { RegionCapture } from "./RegionCapture";
import { WorkspaceAssetRightsEditor } from "./WorkspaceAssetRightsEditor";
import type { WorkspaceAssetRights } from "../../api/workspaces";
import { strings } from "../../consts/strings";
import "./region-capture.css";

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/**
 * The Assets pane for a composition. It owns no storage: the page supplies the
 * uploads, their byte URL builder and the callbacks. That keeps the same pane
 * usable by the workspace studio (workspace assets) and by any future
 * composition surface without a second copy of the grid, cropper or copy.
 */
export function StudioAssets({
  assets,
  assetUrl,
  onImport,
  onRemove,
  onPlace,
  loadOther,
  onRightsChange,
}: {
  assets: ReferenceUpload[];
  /** Absolute URL for one upload's bytes. */
  assetUrl: (asset: ReferenceUpload) => string;
  onImport: (file: File, fidelity: "reference" | "captured") => void | Promise<void>;
  onRemove: (id: string) => void;
  onPlace: (asset: ReferenceUpload) => void;
  /** Optional loader for uploads that belong to other compositions. */
  loadOther?: () => Promise<ReferenceUpload[]>;
  onRightsChange?: (
    asset: ReferenceUpload,
    baseRevision: number,
    rights: WorkspaceAssetRights,
  ) => Promise<ReferenceUpload | undefined>;
}) {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement>(null);
  const [other, setOther] = useState<ReferenceUpload[] | null>(null);
  const [loadingOther, setLoadingOther] = useState(false);
  const [cropping, setCropping] = useState<ReferenceUpload | null>(null);
  const [editingRights, setEditingRights] = useState<ReferenceUpload | null>(null);

  const load = () => {
    if (!loadOther) return;
    setLoadingOther(true);
    void loadOther()
      .then(setOther)
      .catch(() => setOther([]))
      .finally(() => setLoadingOther(false));
  };

  const fidelityLabel = (asset: ReferenceUpload): string =>
    asset.fidelity === "captured"
      ? t("workbench.studio.fidelityCaptured", { defaultValue: "captured" })
      : t("workbench.studio.reference", { defaultValue: "reference" });

  const fidelityTitle = (asset: ReferenceUpload): string =>
    asset.fidelity === "captured"
      ? t("workbench.studio.fidelityCapturedTitle", { defaultValue: "captured from this image" })
      : t("workbench.studio.fidelityReferenceTitle", { defaultValue: "uploaded as reference" });

  const rightsLabel = (status?: number): string => {
    if (status === 1) return t(strings.workbench.studio.rightsReferenceOnly);
    if (status === 2) return t(strings.workbench.studio.rightsCleared);
    if (status === 3) return t(strings.workbench.studio.rightsProhibited);
    return t(strings.workbench.studio.rightsUnspecified);
  };

  return (
    <>
      <div className="studio-pane-head">
        <span className="studio-pane-title">
          <ImagePlus aria-hidden size={13} />
          {t("workbench.studio.assets", { defaultValue: "Assets" })}
        </span>
        <span className="studio-frame-chip">
          {t("workbench.studio.assetCountAll", {
            defaultValue: "{{count}} asset",
            count: assets.length,
          })}
        </span>
      </div>

      <div className="studio-assets">
        <p className="studio-note">
          {t("workbench.studio.assetsNote", {
            defaultValue:
              "Imports are references for this workspace. They are not components and are never converted silently.",
          })}
        </p>

        <input
          ref={inputRef}
          type="file"
          accept="image/*"
          className="studio-file-input"
          aria-label={t("workbench.studio.importAsset", {
            defaultValue: "Import a reference image",
          })}
          onChange={(event) => {
            const file = event.target.files?.[0];
            if (file) void onImport(file, "reference");
            event.target.value = "";
          }}
        />

        <WbButton variant="ghost" size="sm" onClick={() => inputRef.current?.click()}>
          <Upload aria-hidden size={13} />
          {t("workbench.studio.import", { defaultValue: "Import reference" })}
        </WbButton>

        {assets.length === 0 ? (
          <Empty title={t("workbench.studio.assetsEmpty", { defaultValue: "No references yet" })}>
            {t("workbench.studio.assetsEmptyBody", {
              defaultValue:
                "Import a screenshot or image to keep it beside this workspace. It stays labelled reference fidelity.",
            })}
          </Empty>
        ) : (
          <ul className="studio-asset-grid">
            {assets.map((asset) => (
              <li key={asset.id} className="studio-asset">
                <img src={assetUrl(asset)} alt={asset.name} className="studio-asset-image" />
                <div className="studio-asset-meta">
                  <b title={asset.name}>{asset.name}</b>
                  <span>
                    <span
                      className="studio-asset-fidelity"
                      role="note"
                      title={fidelityTitle(asset)}
                      aria-label={fidelityTitle(asset)}
                      data-fidelity={asset.fidelity}
                      data-testid={`studio-asset-fidelity-${asset.id}`}
                    >
                      {fidelityLabel(asset)}
                    </span>
                    {onRightsChange ? (
                      <span
                        className="studio-asset-rights-status"
                        data-rights-status={asset.rights?.status ?? 0}
                        data-testid={`studio-asset-rights-${asset.id}`}
                      >
                        {t(strings.workbench.studio.rightsPrefix)}:{" "}
                        {rightsLabel(asset.rights?.status)}
                      </span>
                    ) : null}
                    <small>{formatBytes(asset.bytes)}</small>
                  </span>
                  {onRightsChange ? (
                    <button
                      type="button"
                      className="studio-link-btn studio-asset-rights-edit"
                      onClick={() => setEditingRights(asset)}
                      aria-label={t(strings.workbench.studio.rightsEditFor, { name: asset.name })}
                    >
                      {t(strings.workbench.studio.rightsEdit)}
                    </button>
                  ) : null}
                  <button
                    type="button"
                    className="studio-link-btn studio-asset-crop"
                    aria-label={t("workbench.studio.cropRegionAsset", {
                      defaultValue: "Crop a region from {{name}}",
                      name: asset.name,
                    })}
                    onClick={() => setCropping(asset)}
                    data-testid={`studio-asset-crop-${asset.id}`}
                  >
                    <Crop aria-hidden size={11} />
                    {t("workbench.studio.cropRegionAction", { defaultValue: "Crop region" })}
                  </button>
                </div>
                <button
                  type="button"
                  className="studio-iconbtn studio-asset-place"
                  aria-label={t("workbench.studio.placeAsset", {
                    defaultValue: "Place {{name}} on the page",
                    name: asset.name,
                  })}
                  onClick={() => onPlace(asset)}
                >
                  <Plus aria-hidden size={12} />
                </button>
                <button
                  type="button"
                  className="studio-iconbtn is-danger studio-asset-remove"
                  aria-label={t("workbench.studio.removeAsset", {
                    defaultValue: "Remove {{name}}",
                    name: asset.name,
                  })}
                  onClick={() => onRemove(asset.id)}
                >
                  <Trash2 aria-hidden size={12} />
                </button>
              </li>
            ))}
          </ul>
        )}

        {loadOther ? (
          <div className="studio-asset-other">
            <div className="studio-asset-other-head">
              <span className="studio-pane-title">
                {t("workbench.studio.otherDesigns", { defaultValue: "Other workspaces" })}
              </span>
              <button
                type="button"
                className="studio-link-btn"
                onClick={load}
                disabled={loadingOther}
              >
                {other === null
                  ? t("workbench.studio.showOtherAssets", { defaultValue: "Show uploads" })
                  : t("workbench.studio.refreshOtherAssets", { defaultValue: "Refresh" })}
              </button>
            </div>
            {other === null ? null : other.length === 0 ? (
              <p className="studio-note">
                {t("workbench.studio.otherAssetsEmpty", {
                  defaultValue: "No uploads in the other workspaces yet.",
                })}
              </p>
            ) : (
              <ul className="studio-asset-grid">
                {other.map((asset) => (
                  <li key={asset.id} className="studio-asset">
                    <img src={assetUrl(asset)} alt={asset.name} className="studio-asset-image" />
                    <div className="studio-asset-meta">
                      <b title={asset.name}>{asset.name}</b>
                      <span>
                        <small>{formatBytes(asset.bytes)}</small>
                      </span>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </div>
        ) : null}
      </div>

      {cropping ? (
        <RegionCapture
          asset={{ id: cropping.id, name: cropping.name, url: assetUrl(cropping) }}
          onClose={() => setCropping(null)}
          onImport={async (file, fidelity) => {
            await onImport(file, fidelity);
          }}
        />
      ) : null}

      {editingRights && onRightsChange ? (
        <WorkspaceAssetRightsEditor
          assetName={editingRights.name}
          rights={editingRights.rights}
          rightsRevision={editingRights.rightsRevision ?? 0}
          onClose={() => setEditingRights(null)}
          onSave={async (revision, rights) => {
            try {
              const updated = await onRightsChange(editingRights, revision, rights);
              if (updated) {
                setOther((current) =>
                  current
                    ? current.map((asset) => (asset.id === updated.id ? updated : asset))
                    : current,
                );
              }
            } catch (cause) {
              if (loadOther) {
                try {
                  setOther(await loadOther());
                } catch {
                  // Keep the current editor value and original write error visible.
                }
              }
              throw cause;
            }
          }}
        />
      ) : null}
    </>
  );
}
