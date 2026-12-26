import { useMutation } from "@tanstack/react-query";
import { Play, Route } from "lucide-react";
import { useState } from "react";

import {
  defaultPreviewInput,
  previewRoute,
  privacyOptions,
  profileOptions,
  type PreviewRouteInput,
} from "../api/gateway";
import { StatusBadge as StatusChip } from "@vrooli/react-component-library/StatusBadge/1";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { errorMessage } from "../lib/errorMessage";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { Table } from "@vrooli/react-component-library/Table/1";

const numberValue = (value: string, fallback: number) => {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : fallback;
};

export function RoutePreviewPage() {
  const { t } = useTranslation();
  const [form, setForm] = useState<PreviewRouteInput>(defaultPreviewInput);
  const previewMutation = useMutation({
    mutationFn: previewRoute,
  });

  const update = <K extends keyof PreviewRouteInput>(key: K, value: PreviewRouteInput[K]) => {
    setForm((current) => ({ ...current, [key]: value }));
  };

  const selected = previewMutation.data?.candidates.find((candidate) => candidate.selected);
  const selectedProfile = profileOptions.find((option) => option.value === form.profile) ?? profileOptions[0];

  return (
    <section
      data-testid={selectors.pages.routePreview}
      aria-labelledby="route-preview-heading"
      className="grid gap-5 xl:grid-cols-[minmax(320px,420px)_1fr]"
    >
      <div className="flex flex-col gap-4">
        <header className="flex flex-col gap-2">
          <p className="text-xs font-semibold uppercase text-app-muted-foreground">
            {t(strings.pages.routePreview.eyebrow)}
          </p>
          <h2 id="route-preview-heading" className="text-2xl font-semibold">
            {t(strings.pages.routePreview.title)}
          </h2>
          <p className="text-sm text-app-muted-foreground">
            {t(strings.pages.routePreview.description)}
          </p>
        </header>

        <form
          data-testid={selectors.routePreview.form}
          aria-label={t(strings.pages.routePreview.formLabel)}
          className="rounded-panel border border-app-border bg-app-surface p-4"
          onSubmit={(event) => {
            event.preventDefault();
            previewMutation.mutate(form);
          }}
        >
          <div className="grid gap-3">
            <label className="grid gap-1 text-sm font-medium">
              {t(strings.pages.routePreview.fields.scenario)}
              <RclInput
                data-testid={selectors.routePreview.scenarioInput}
                value={form.scenario}
                onChange={(event) => update("scenario", event.target.value)}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 font-mono text-sm"
              />
            </label>
            <label className="grid gap-1 text-sm font-medium">
              {t(strings.pages.routePreview.fields.operation)}
              <RclInput
                value={form.operation}
                onChange={(event) => update("operation", event.target.value)}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 font-mono text-sm"
              />
            </label>
            <label className="grid gap-1 text-sm font-medium">
              {t(strings.pages.routePreview.fields.role)}
              <RclInput
                value={form.role}
                onChange={(event) => update("role", event.target.value)}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 font-mono text-sm"
              />
            </label>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1 text-sm font-medium">
                {t(strings.pages.routePreview.fields.profile)}
                <RclSelect options={[...profileOptions.map((option) => ({ value: String(option.value), label: String(t(option.labelKey)) }))]}
                  data-testid={selectors.routePreview.profileSelect}
                  value={form.profile}
                  onValueChange={(selectedValue) => update("profile", numberValue(selectedValue, form.profile))}
                  className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm"
                ></RclSelect>
                <p className="text-xs font-normal text-app-muted-foreground">
                  {t(selectedProfile.descriptionKey)}
                </p>
              </label>
              <label className="grid gap-1 text-sm font-medium">
                {t(strings.pages.routePreview.fields.privacy)}
                <RclSelect options={[...privacyOptions.map((option) => ({ value: String(option.value), label: String(t(option.labelKey)) }))]}
                  value={form.privacyClass}
                  onValueChange={(selectedValue) => update("privacyClass", numberValue(selectedValue, form.privacyClass))}
                  className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm"
                ></RclSelect>
              </label>
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              <label className="grid gap-1 text-sm font-medium">
                {t(strings.pages.routePreview.fields.timeout)}
                <RclInput
                  type="number"
                  value={form.timeoutMs}
                  onChange={(event) => update("timeoutMs", numberValue(event.target.value, form.timeoutMs))}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm"
                />
              </label>
              <label className="grid gap-1 text-sm font-medium">
                {t(strings.pages.routePreview.fields.maxCost)}
                <RclInput
                  type="number"
                  step="0.01"
                  value={form.maxCostUsd}
                  onChange={(event) => update("maxCostUsd", numberValue(event.target.value, form.maxCostUsd))}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm"
                />
              </label>
              <label className="grid gap-1 text-sm font-medium">
                {t(strings.pages.routePreview.fields.maxTokens)}
                <RclInput
                  type="number"
                  value={form.maxOutputTokens}
                  onChange={(event) => update("maxOutputTokens", numberValue(event.target.value, form.maxOutputTokens))}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm"
                />
              </label>
            </div>
          </div>
          <RclButton
            type="submit"
            data-testid={selectors.routePreview.submit}
            className="mt-4 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-control bg-app-primary px-4 text-sm font-semibold text-app-primary-foreground"
          >
            <Route aria-hidden="true" size={17} />
            {previewMutation.isPending ? t(strings.states.loading) : t(strings.pages.routePreview.preview)}
          </RclButton>
        </form>
      </div>

      <div className="flex flex-col gap-4">
        {previewMutation.isError ? (
          <div data-testid={selectors.routePreview.error} className="rounded-panel border border-red-200 bg-red-50 p-4 text-sm text-red-700">
            {errorMessage(previewMutation.error, t)}
          </div>
        ) : null}

        <div
          data-testid={selectors.routePreview.result}
          role="region"
          aria-label={t(strings.pages.routePreview.selectedRoute)}
          className="rounded-panel border border-app-border bg-app-surface p-4"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 className="font-semibold">{t(strings.pages.routePreview.selectedRoute)}</h3>
              <p className="mt-1 text-sm text-app-muted-foreground">
                {t(strings.pages.routePreview.selectedRouteDescription)}
              </p>
            </div>
            <RclButton
              type="button"
              disabled={!previewMutation.data?.valid}
              className="inline-flex min-h-11 items-center gap-2 rounded-control border border-app-border px-3 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Play aria-hidden="true" size={16} />
              {t(strings.pages.routePreview.execute)}
            </RclButton>
          </div>

          {previewMutation.data ? (
            <div className="mt-4 grid gap-3 md:grid-cols-3">
              <div className="rounded-control border border-app-border bg-app-surface-muted p-3">
                <p className="text-xs uppercase text-app-muted-foreground">{t(strings.pages.routePreview.selectedProvider)}</p>
                <p className="mt-1 font-mono text-sm">{previewMutation.data.selectedProvider || t(strings.states.none)}</p>
              </div>
              <div className="rounded-control border border-app-border bg-app-surface-muted p-3">
                <p className="text-xs uppercase text-app-muted-foreground">{t(strings.pages.routePreview.routePlan)}</p>
                <p className="mt-1 font-mono text-sm">{previewMutation.data.routePlanId || t(strings.states.none)}</p>
              </div>
              <div className="rounded-control border border-app-border bg-app-surface-muted p-3">
                <p className="text-xs uppercase text-app-muted-foreground">{t(strings.pages.routePreview.fallback)}</p>
                <p className="mt-1 text-sm">{previewMutation.data.fallbackAllowed ? t(strings.states.allowed) : t(strings.states.blocked)}</p>
              </div>
            </div>
          ) : (
            <p className="mt-4 text-sm text-app-muted-foreground">{t(strings.pages.routePreview.empty)}</p>
          )}

          {selected ? (
            <div className="mt-4 rounded-control border border-app-border p-3">
              <div className="flex flex-wrap items-center gap-2">
                <StatusChip tone="success">{t(strings.pages.routePreview.selected)}</StatusChip>
                <span className="font-mono text-sm">{selected.provider}</span>
                <span className="text-sm text-app-muted-foreground">{selected.locality}</span>
              </div>
              <ul className="mt-2 list-disc pl-5 text-sm text-app-muted-foreground">
                {selected.reasons.map((reason) => (
                  <li key={reason}>{reason}</li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>

        {previewMutation.data ? (
          <div data-testid={selectors.routePreview.candidates} className="overflow-hidden rounded-panel border border-app-border bg-app-surface">
            <Table mode="semantic" className="w-full min-w-[680px] text-left text-sm">
              <thead className="bg-app-surface-muted text-xs uppercase text-app-muted-foreground">
                <tr>
                  <th className="px-4 py-3">{t(strings.pages.routePreview.columns.provider)}</th>
                  <th className="px-4 py-3">{t(strings.pages.routePreview.columns.role)}</th>
                  <th className="px-4 py-3">{t(strings.pages.routePreview.columns.locality)}</th>
                  <th className="px-4 py-3">{t(strings.pages.routePreview.columns.status)}</th>
                  <th className="px-4 py-3">{t(strings.pages.routePreview.columns.health)}</th>
                  <th className="px-4 py-3">{t(strings.pages.routePreview.columns.reason)}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-app-border">
                {previewMutation.data.candidates.map((candidate) => (
                  <tr key={`${candidate.provider}-${candidate.role}-${candidate.locality}`}>
                    <td className="px-4 py-3 font-mono text-xs">{candidate.provider}</td>
                    <td className="px-4 py-3 font-mono text-xs">{candidate.role}</td>
                    <td className="px-4 py-3">{candidate.locality}</td>
                    <td className="px-4 py-3">
                      <StatusChip tone={candidate.selected ? "success" : candidate.fallbackEligible ? "info" : "warning"}>
                        {candidate.selected ? t(strings.pages.routePreview.selected) : candidate.fallbackEligible ? t(strings.pages.routePreview.fallbackCandidate) : t(strings.pages.routePreview.rejected)}
                      </StatusChip>
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex flex-wrap gap-1">
                        {candidate.breakerState && candidate.breakerState !== "closed" ? (
                          <StatusChip tone={candidate.breakerState === "open" ? "warning" : "info"}>
                            {`${
                              candidate.breakerState === "open"
                                ? t(strings.states.breakerOpen)
                                : candidate.breakerState === "half_open"
                                  ? t(strings.states.breakerHalfOpen)
                                  : candidate.breakerState
                            }${candidate.halfOpenProbe ? " (probe)" : ""}`}
                          </StatusChip>
                        ) : null}
                        {candidate.capacityVerdict && candidate.capacityVerdict !== "fit" ? (
                          <StatusChip tone={candidate.capacityVerdict === "unknown_capacity" ? "info" : "warning"}>
                            {candidate.capacityVerdict}
                          </StatusChip>
                        ) : null}
                        {(candidate.breakerState === "closed" || candidate.breakerState === "") &&
                        (candidate.capacityVerdict === "fit" || candidate.capacityVerdict === "") ? (
                          <span className="text-app-muted-foreground">{t(strings.states.none)}</span>
                        ) : null}
                      </div>
                    </td>
                    <td className="px-4 py-3 text-app-muted-foreground">{candidate.reasons.join("; ") || t(strings.states.none)}</td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        ) : null}
      </div>
    </section>
  );
}
