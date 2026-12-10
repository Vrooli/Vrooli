import { useState, type FormEvent } from "react";
import { create } from "@bufbuild/protobuf";
import {
  WorkspaceAssetRightsSchema,
  WorkspaceAssetRightsStatus,
  type WorkspaceAssetRights,
} from "@vrooli/proto-types/react-component-library/v1/workspace/workspace_pb";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useFocusTrap } from "../useFocusTrap";

const USES = [
  ["workspace_preview", strings.workbench.studio.rightsWorkspacePreview],
  ["scenario_source", strings.workbench.studio.rightsScenarioSource],
  ["scenario_runtime", strings.workbench.studio.rightsScenarioRuntime],
  ["benchmark_reference", strings.workbench.studio.rightsBenchmarkReference],
] as const;

const RIGHTS_STATUSES = Object.values(WorkspaceAssetRightsStatus).filter(
  (value): value is WorkspaceAssetRightsStatus => typeof value === "number",
);

export function WorkspaceAssetRightsEditor({
  assetName,
  rights,
  rightsRevision,
  onClose,
  onSave,
}: {
  assetName: string;
  rights?: WorkspaceAssetRights;
  rightsRevision: number;
  onClose: () => void;
  onSave: (revision: number, rights: WorkspaceAssetRights) => Promise<void>;
}) {
  const { t } = useTranslation();
  const dialogRef = useFocusTrap<HTMLElement>(true, onClose, "#studio-rights-status");
  const statusLabel = (value: WorkspaceAssetRightsStatus): string => {
    if (value === WorkspaceAssetRightsStatus.REFERENCE_ONLY)
      return t(strings.workbench.studio.rightsReferenceOnly);
    if (value === WorkspaceAssetRightsStatus.CLEARED_FOR_SCENARIO)
      return t(strings.workbench.studio.rightsCleared);
    if (value === WorkspaceAssetRightsStatus.PROHIBITED)
      return t(strings.workbench.studio.rightsProhibited);
    return t(strings.workbench.studio.rightsUnspecified);
  };
  const [status, setStatus] = useState(rights?.status ?? WorkspaceAssetRightsStatus.UNSPECIFIED);
  const [sourceLocator, setSourceLocator] = useState(rights?.sourceLocator ?? "");
  const [sourceRevision, setSourceRevision] = useState(rights?.sourceRevision ?? "");
  const [licenseId, setLicenseId] = useState(rights?.licenseId ?? "");
  const [licenseUrl, setLicenseUrl] = useState(rights?.licenseUrl ?? "");
  const [attribution, setAttribution] = useState(rights?.attribution ?? "");
  const [allowedUses, setAllowedUses] = useState<string[]>(rights?.allowedUses ?? []);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const cleared = status === WorkspaceAssetRightsStatus.CLEARED_FOR_SCENARIO;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (cleared && !sourceLocator.trim()) {
      setError(t(strings.workbench.studio.rightsRequiredSource));
      return;
    }
    if (cleared && !licenseId.trim() && !attribution.trim()) {
      setError(t(strings.workbench.studio.rightsRequiredBasis));
      return;
    }
    if (cleared && allowedUses.length === 0) {
      setError(t(strings.workbench.studio.rightsRequiredUses));
      return;
    }
    if (
      status === WorkspaceAssetRightsStatus.REFERENCE_ONLY &&
      allowedUses.some((use) => use === "scenario_source" || use === "scenario_runtime")
    ) {
      setError(t(strings.workbench.studio.rightsReferenceOnlyUses));
      return;
    }
    if (
      (status === WorkspaceAssetRightsStatus.UNSPECIFIED ||
        status === WorkspaceAssetRightsStatus.PROHIBITED) &&
      allowedUses.length > 0
    ) {
      setError(t(strings.workbench.studio.rightsNoUses));
      return;
    }
    setError("");
    setSaving(true);
    try {
      await onSave(
        rightsRevision,
        create(WorkspaceAssetRightsSchema, {
          status,
          sourceLocator: sourceLocator.trim(),
          sourceRevision: sourceRevision.trim(),
          licenseId: licenseId.trim(),
          licenseUrl: licenseUrl.trim(),
          attribution: attribution.trim(),
          allowedUses,
        }),
      );
      onClose();
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : t(strings.workbench.studio.rightsSaveError),
      );
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="studio-rights-backdrop">
      <section
        ref={dialogRef}
        className="studio-rights-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="studio-rights-title"
        tabIndex={-1}
      >
        <header className="studio-rights-head">
          <div>
            <h2 id="studio-rights-title">{t(strings.workbench.studio.rightsTitle)}</h2>
            <p>{assetName}</p>
          </div>
          <button
            type="button"
            className="studio-link-btn"
            onClick={onClose}
            aria-label={t(strings.workbench.studio.rightsClose)}
          >
            {t(strings.workbench.studio.rightsClose)}
          </button>
        </header>
        <form onSubmit={(event) => void submit(event)}>
          <label className="studio-rights-field" htmlFor="studio-rights-status">
            {t(strings.workbench.studio.rightsStatus)}
            <select
              id="studio-rights-status"
              value={status}
              onChange={(event) => {
                const next =
                  RIGHTS_STATUSES.find((value) => String(value) === event.target.value) ??
                  WorkspaceAssetRightsStatus.UNSPECIFIED;
                setStatus(next);
                if (next === WorkspaceAssetRightsStatus.REFERENCE_ONLY) {
                  setAllowedUses((current) =>
                    current.filter(
                      (use) => use === "workspace_preview" || use === "benchmark_reference",
                    ),
                  );
                } else if (
                  next === WorkspaceAssetRightsStatus.UNSPECIFIED ||
                  next === WorkspaceAssetRightsStatus.PROHIBITED
                ) {
                  setAllowedUses([]);
                }
              }}
            >
              {RIGHTS_STATUSES.map((value) => (
                  <option key={value} value={value}>
                    {statusLabel(value)}
                  </option>
                ))}
            </select>
          </label>
          <p className="studio-rights-safety">
            {cleared
              ? t(strings.workbench.studio.rightsSafetyCleared)
              : t(strings.workbench.studio.rightsSafetyBlocked)}
          </p>
          <label className="studio-rights-field">
            {t(strings.workbench.studio.rightsSourceLocator)}{" "}
            {cleared ? <span aria-hidden="true">*</span> : null}
            <input
              value={sourceLocator}
              onChange={(event) => setSourceLocator(event.target.value)}
              placeholder={t(strings.workbench.studio.rightsSourceLocatorPlaceholder)}
            />
          </label>
          <label className="studio-rights-field">
            {t(strings.workbench.studio.rightsSourceRevision)}
            <input
              value={sourceRevision}
              onChange={(event) => setSourceRevision(event.target.value)}
              placeholder={t(strings.workbench.studio.rightsSourceRevisionPlaceholder)}
            />
          </label>
          <div className="studio-rights-fields-row">
            <label className="studio-rights-field">
              {t(strings.workbench.studio.rightsLicenseId)}{" "}
              {cleared && !attribution.trim() ? <span aria-hidden="true">*</span> : null}
              <input
                value={licenseId}
                onChange={(event) => setLicenseId(event.target.value)}
                placeholder={t(strings.workbench.studio.rightsLicenseIdPlaceholder)}
              />
            </label>
            <label className="studio-rights-field">
              {t(strings.workbench.studio.rightsLicenseUrl)}
              <input
                value={licenseUrl}
                onChange={(event) => setLicenseUrl(event.target.value)}
                placeholder={t(strings.workbench.studio.rightsLicenseUrlPlaceholder)}
              />
            </label>
          </div>
          <label className="studio-rights-field">
            {t(strings.workbench.studio.rightsAttribution)}{" "}
            {cleared && !licenseId.trim() ? <span aria-hidden="true">*</span> : null}
            <textarea
              value={attribution}
              onChange={(event) => setAttribution(event.target.value)}
              rows={2}
              placeholder={t(strings.workbench.studio.rightsAttributionPlaceholder)}
            />
          </label>
          <fieldset className="studio-rights-uses">
            <legend>
              {t(strings.workbench.studio.rightsAllowedUses)}{" "}
              {cleared ? <span aria-hidden="true">*</span> : null}
            </legend>
            {USES.map(([value, labelKey]) => {
              const disallowed =
                (status === WorkspaceAssetRightsStatus.REFERENCE_ONLY &&
                  (value === "scenario_source" || value === "scenario_runtime")) ||
                status === WorkspaceAssetRightsStatus.UNSPECIFIED ||
                status === WorkspaceAssetRightsStatus.PROHIBITED;
              return (
                <label key={value}>
                  <input
                    type="checkbox"
                    disabled={disallowed}
                    checked={allowedUses.includes(value)}
                    onChange={(event) =>
                      setAllowedUses((current) =>
                        event.target.checked
                          ? [...current, value]
                          : current.filter((entry) => entry !== value),
                      )
                    }
                  />
                  {t(labelKey)}
                </label>
              );
            })}
          </fieldset>
          {error ? (
            <p role="alert" className="studio-rights-error">
              {error}
            </p>
          ) : null}
          <footer className="studio-rights-actions">
            <button type="button" className="studio-link-btn" onClick={onClose} disabled={saving}>
              {t(strings.workbench.studio.rightsCancel)}
            </button>
            <button type="submit" className="studio-link-btn studio-rights-save" disabled={saving}>
              {saving
                ? t(strings.workbench.studio.rightsSaving)
                : cleared
                  ? t(strings.workbench.studio.rightsSave)
                  : t(strings.workbench.studio.rightsSaveStatus, {
                      status: statusLabel(status).toLowerCase(),
                    })}
            </button>
          </footer>
        </form>
      </section>
    </div>
  );
}
