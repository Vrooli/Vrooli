import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Panel } from "../../components/ui/panel";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { StatusDot } from "../../components/ui/status-dot";
import {
  Table,
  TableBody as TBody,
  TableCell as TD,
  TableHead as TH,
  TableHeader as THead,
  TableRow as TR,
} from "@vrooli/react-component-library/Table/1";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { ApiErrorState } from "../../components/composites/ApiErrorState";
import { LoadingRows } from "../../components/composites/LoadingRows";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import {
  deleteSpeakerProfile,
  getSpeakerStatus,
  unbindSpeakerProfile,
  updateSpeakerConfig,
  type SpeakerModeLabel,
  type RejectBehaviorLabel,
  type SpeakerConfig,
} from "../../services/speakerAdmin";
import { SpeakerEnrollmentPanel } from "./SpeakerEnrollmentPanel";
import { SpeakerProfileClips } from "./SpeakerProfileClips";

const capabilityTone = (capability: string): "success" | "warning" | "danger" | "neutral" => {
  switch (capability) {
    case "available":
      return "success";
    case "degraded":
      return "warning";
    case "unavailable":
      return "danger";
    default:
      return "neutral";
  }
};

const extractionStatusCopy = {
  available: strings.speakerAdmin.extractionAvailable,
  unsupported: strings.speakerAdmin.extractionUnsupported,
  unavailable: strings.speakerAdmin.extractionUnavailable,
  unspecified: strings.speakerAdmin.extractionUnknown,
};

type Draft = Partial<Pick<SpeakerConfig, "enabled" | "mode" | "rejectBehavior" | "extractionEnabled">> & {
  threshold?: string;
};

export function SpeakerVerificationPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const status = useQuery({ queryKey: ["speaker", "status"], queryFn: getSpeakerStatus });
  const [expanded, setExpanded] = useState<string | null>(null);

  const [draft, setDraft] = useState<Draft>({});
  const saveMut = useMutation({
    mutationFn: updateSpeakerConfig,
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["speaker", "status"] });
      setDraft({});
    },
  });
  const unbindMut = useMutation({
    mutationFn: unbindSpeakerProfile,
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["speaker", "status"] }),
  });
  const deleteMut = useMutation({
    mutationFn: deleteSpeakerProfile,
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["speaker", "status"] }),
  });

  if (status.isPending) {
    return (
      <div className="flex flex-col gap-4">
        <PageHeader
          title={t(strings.speakerAdmin.pageTitle)}
          description={t(strings.speakerAdmin.pageDescription)}
        />
        <LoadingRows />
      </div>
    );
  }

  if (status.isError) {
    return (
      <div className="flex flex-col gap-4">
        <PageHeader
          title={t(strings.speakerAdmin.pageTitle)}
          description={t(strings.speakerAdmin.pageDescription)}
        />
        <ApiErrorState error={status.error} onRetry={() => void status.refetch()} />
      </div>
    );
  }

  const st = status.data;
  const cfg = st.config;
  const canEditExtraction = cfg.extractionEnabled || st.extractionAvailability === "available" ||
    st.extractionAvailability === "unspecified";

  function edit(change: Draft) {
    saveMut.reset();
    setDraft(current => ({ ...current, ...change }));
  }

  // Untouched settings follow status refreshes and stay out of the field mask.
  const patch: Partial<SpeakerConfig> = {};
  if (draft.enabled !== undefined && draft.enabled !== cfg.enabled) patch.enabled = draft.enabled;
  if (draft.mode && draft.mode !== cfg.mode) patch.mode = draft.mode;
  if (draft.rejectBehavior && draft.rejectBehavior !== cfg.rejectBehavior) patch.rejectBehavior = draft.rejectBehavior;
  if (canEditExtraction && draft.extractionEnabled !== undefined && draft.extractionEnabled !== cfg.extractionEnabled) {
    patch.extractionEnabled = draft.extractionEnabled;
  }
  const threshold = Number(draft.threshold ?? cfg.threshold);
  if (threshold !== cfg.threshold) patch.threshold = threshold;
  const canSave = draft.threshold !== "" && threshold >= 0 && threshold <= 1 &&
    Object.keys(patch).length > 0 && !saveMut.isPending;

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t(strings.speakerAdmin.pageTitle)}
        description={t(strings.speakerAdmin.pageDescription)}
      />

      <Panel title={t(strings.speakerAdmin.statusTitle)}>
        <div className="flex items-center gap-2 px-4 pt-3 text-xs">
          <StatusDot tone={capabilityTone(st.capability)} label={st.capabilityLabel || st.capability} />
          <span className="text-app-muted-foreground">
            {st.profileCount} {st.profileCount === 1 ? "profile" : "profiles"}
          </span>
        </div>
        <dl className="grid grid-cols-2 gap-2 px-4 py-3 text-xs">
          <dt className="text-app-muted-foreground">{t(strings.speakerAdmin.statusResourceReady)}</dt>
          <dd>{String(st.resourceReady)}</dd>
          <dt className="text-app-muted-foreground">{t(strings.speakerAdmin.statusProfileConfigured)}</dt>
          <dd>{String(st.profileConfigured)}</dd>
          <dt className="text-app-muted-foreground">{t(strings.speakerAdmin.statusProfileExists)}</dt>
          <dd>{String(st.profileExists)}</dd>
          <dt className="text-app-muted-foreground">{t(strings.speakerAdmin.statusExtraction)}</dt>
          <dd id="speaker-extraction-availability">{t(extractionStatusCopy[st.extractionAvailability])}</dd>
          <dt className="text-app-muted-foreground">{t(strings.speakerAdmin.statusExtractionPreference)}</dt>
          <dd>{t(cfg.extractionEnabled ? strings.speakerAdmin.extractionRequested : strings.speakerAdmin.extractionOff)}</dd>
        </dl>
      </Panel>

      <Panel title={t(strings.speakerAdmin.configEnabled)}>
        <form onSubmit={e => {
          e.preventDefault();
          if (canSave) saveMut.mutate(patch);
        }}>
          <fieldset className="flex flex-col gap-3" disabled={saveMut.isPending}>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" name="enabled" checked={draft.enabled ?? cfg.enabled}
                onChange={e => edit({ enabled: e.currentTarget.checked })} />
              {t(strings.speakerAdmin.configEnabled)}
            </label>
            <label className="flex flex-col gap-1 text-sm">
              {t(strings.speakerAdmin.configThreshold)}
              <Input
                type="number"
                required step="any"
                min={0}
                max={1}
                name="threshold"
                value={draft.threshold ?? cfg.threshold}
                onChange={e => edit({ threshold: e.currentTarget.value })}
              />
              <span className="text-xs text-app-muted-foreground">{t(strings.speakerAdmin.thresholdHelp)}</span>
            </label>
            <label className="flex flex-col gap-1 text-sm">
              {t(strings.speakerAdmin.configMode)}
              <select
                name="mode"
                value={draft.mode ?? cfg.mode}
                onChange={e => edit({ mode: e.currentTarget.value as SpeakerModeLabel })}
                className="rounded-control border border-app-border bg-app-surface px-2 py-1"
              >
                <option value="off">{t(strings.speakerAdmin.modeOff)}</option>
                <option value="filter">{t(strings.speakerAdmin.modeFilter)}</option>
                <option value="advisory">{t(strings.speakerAdmin.modeAdvisory)}</option>
              </select>
            </label>
            <label className="flex flex-col gap-1 text-sm">
              {t(strings.speakerAdmin.configRejectBehavior)}
              <select
                name="rejectBehavior"
                value={draft.rejectBehavior ?? cfg.rejectBehavior}
                onChange={e => edit({ rejectBehavior: e.currentTarget.value as RejectBehaviorLabel })}
                className="rounded-control border border-app-border bg-app-surface px-2 py-1"
              >
                <option value="drop">{t(strings.speakerAdmin.rejectDrop)}</option>
                <option value="show-muted">{t(strings.speakerAdmin.rejectShowMuted)}</option>
              </select>
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                name="extraction"
                checked={draft.extractionEnabled ?? cfg.extractionEnabled}
                onChange={e => edit({ extractionEnabled: e.currentTarget.checked })}
                disabled={!canEditExtraction}
                aria-describedby="speaker-extraction-availability speaker-extraction-help"
              />
              {t(strings.speakerAdmin.configExtraction)}
            </label>
            <span id="speaker-extraction-help" className="text-xs text-app-muted-foreground">{t(strings.speakerAdmin.extractionHelp)}</span>
            <div>
              <Button type="submit" disabled={!canSave}>
                {t(strings.speakerAdmin.saveChanges)}
              </Button>
            </div>
          </fieldset>
          {saveMut.isError && <p role="alert">{t(strings.speakerAdmin.configSaveError)}</p>}
          {saveMut.isSuccess && <p role="status">{t(strings.speakerAdmin.configSaved)}</p>}
        </form>
      </Panel>

      <SpeakerEnrollmentPanel />

      <Panel title={t(strings.speakerAdmin.profilesTitle)}>
        {st.profiles.length === 0 ? (
          <p className="px-4 py-3 text-sm text-app-muted-foreground">{t(strings.speakerAdmin.profilesEmpty)}</p>
        ) : (
          <Table mode="semantic">
            <THead>
              <TR>
                <TH>{t(strings.speakerAdmin.colId)}</TH>
                <TH>{t(strings.speakerAdmin.colName)}</TH>
                <TH>{t(strings.speakerAdmin.colModel)}</TH>
                <TH>{t(strings.speakerAdmin.colClips)}</TH>
                <TH>{t(strings.speakerAdmin.colVoiced)}</TH>
                <TH aria-label={t(strings.speakerAdmin.colActions)} />
              </TR>
            </THead>
            <TBody>
              {st.profiles.map((p) => (
                <TR key={p.id}>
                  <TD className="font-mono text-xs">{p.id}</TD>
                  <TD data-testid={selectors.speakerAdmin.profileName({ id: p.id })}>{p.displayName}</TD>
                  <TD data-testid={selectors.speakerAdmin.profileModel({ id: p.id })}>{p.modelName}</TD>
                  <TD>{p.clipCount}</TD>
                  <TD>{p.totalVoicedSeconds.toFixed(1)}</TD>
                  <TD className="flex gap-2">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => setExpanded(expanded === p.id ? null : p.id)}
                    >
                      {t(strings.speakerAdmin.viewClipsButton)}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => unbindMut.mutate(p.id)}
                      disabled={unbindMut.isPending}
                    >
                      {t(strings.speakerAdmin.unbindButton)}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => deleteMut.mutate(p.id)}
                      disabled={deleteMut.isPending}
                    >
                      {t(strings.speakerAdmin.deleteButton)}
                    </Button>
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        )}
        {expanded && <SpeakerProfileClips profileId={expanded} />}
      </Panel>
    </div>
  );
}
