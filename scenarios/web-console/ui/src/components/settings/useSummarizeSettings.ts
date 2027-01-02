import { useCallback, useEffect, useMemo, useState } from "react";

import {
  getTTSSummarizeConfig,
  listTTSSummarizeModels,
  updateTTSSummarizeConfig,
  type TTSSummarizeConfig,
  type TTSSummarizeModel,
} from "../../audio-integration";
import { errorReference, logActionFailure } from "../../lib/errors";

function actionFailureMessage(operation: string, cause: unknown): string {
  const failure = logActionFailure(operation, cause);
  const reference = errorReference(failure);
  return [failure.message, reference ? `(${reference})` : ""].filter(Boolean).join(" ");
}

export function useSummarizeSettings() {
  const [config, setConfig] = useState<TTSSummarizeConfig | null>(null);
  const [models, setModels] = useState<TTSSummarizeModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const selectedModel = useMemo(
    () => models.find((model) => model.id === config?.model) ?? null,
    [config?.model, models],
  );

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [nextConfig, nextModels] = await Promise.all([
        getTTSSummarizeConfig(),
        listTTSSummarizeModels(),
      ]);
      setConfig(nextConfig);
      setModels(nextModels);
    } catch (loadError) {
      setError(actionFailureMessage("tts.summarize_settings.load", loadError));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const save = useCallback(async (patch: Partial<TTSSummarizeConfig>) => {
    setSaving(true);
    setError(null);
    setConfig((prev) => prev ? { ...prev, ...patch } : prev);
    try {
      const updated = await updateTTSSummarizeConfig(patch);
      setConfig(updated);
      return updated;
    } catch (saveError) {
      const failureMessage = actionFailureMessage("tts.summarize_settings.save", saveError);
      await load();
      setError((refreshError) => refreshError
        ? `${failureMessage}; settings refresh also failed: ${refreshError}`
        : failureMessage);
      return null;
    } finally {
      setSaving(false);
    }
  }, [load]);

  return {
    config,
    models,
    selectedModel,
    loading,
    saving,
    error,
    setConfig,
    load,
    save,
  };
}
