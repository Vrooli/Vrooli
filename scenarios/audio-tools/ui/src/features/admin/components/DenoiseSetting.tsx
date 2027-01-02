import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useToastActions } from "@vrooli/react-component-library/ToastManager/1";

import { getVoiceStreamConfig, updateVoiceStreamConfig } from "../../../audio-integration";
import { Panel } from "../../../components/ui/panel";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ApiErrorState } from "../../../components/composites/ApiErrorState";
import { LoadingRows } from "../../../components/composites/LoadingRows";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { selectors } from "../../../consts/selectors";

export function DenoiseSetting() {
  const { t } = useTranslation();
  const { push } = useToastActions();
  const qc = useQueryClient();
  const config = useQuery({ queryKey: ["stream", "config"], queryFn: getVoiceStreamConfig });
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const savedValue = config.data?.denoiseEnabled;

  useEffect(() => {
    if (savedValue !== undefined) setEnabled(savedValue);
  }, [savedValue]);

  const save = useMutation({
    mutationFn: (next: boolean) => updateVoiceStreamConfig({ denoiseEnabled: next }),
    onSuccess: () => {
      push({ title: t(strings.streamConfigAdmin.denoiseSaved) });
      void qc.invalidateQueries({ queryKey: ["stream", "config"] });
    },
  });

  return (
    <Panel title={t(strings.streamConfigAdmin.denoiseTitle)}>
      <div className="flex flex-col gap-3">
        <p className="text-xs text-app-muted-foreground">{t(strings.streamConfigAdmin.denoiseHelp)}</p>

        {config.isPending ? (
          <LoadingRows rows={1} label={t(strings.streamConfigAdmin.denoiseTitle)} />
        ) : config.isError ? (
          <ApiErrorState
            error={config.error}
            title={t(strings.streamConfigAdmin.overlapLoadError)}
            onRetry={() => void config.refetch()}
          />
        ) : (
          <>
            <label className="flex items-center gap-2 text-sm text-app-foreground">
              <input
                type="checkbox"
                data-testid={selectors.streamConfig.denoiseEnabled}
                checked={enabled ?? false}
                disabled={save.isPending}
                onChange={(event) => setEnabled(event.currentTarget.checked)}
              />
              {t(strings.streamConfigAdmin.denoiseLabel)}
            </label>
            <div>
              <Button
                type="button"
                data-testid={selectors.streamConfig.saveDenoise}
                disabled={enabled === null || enabled === savedValue || save.isPending}
                onClick={() => enabled !== null && save.mutate(enabled)}
              >
                {t(strings.streamConfigAdmin.saveDenoise)}
              </Button>
            </div>
            {save.isError ? (
              <ApiErrorState
                error={save.error}
                title={t(strings.streamConfigAdmin.denoiseError)}
                onRetry={() => enabled !== null && save.mutate(enabled)}
              />
            ) : null}
          </>
        )}
      </div>
    </Panel>
  );
}
