import type { VoiceCoreServices } from "./services";
import { DEFAULT_WAKE_WORD_THRESHOLD, MAX_ENROLLMENT_SAMPLES, type AudioFeatures, type WakeWordEngine, type WakeWordTemplate } from "./wakeword";

export interface WakeWordTemplateLoad {
  engine: WakeWordEngine | null;
  template: WakeWordTemplate | null;
}

/** Rebuild persisted raw-audio samples into the current engine's features. */
export async function loadWakeWordTemplate(
  services: Pick<VoiceCoreServices, "getWakeWordConfig" | "createWakeWordEngine" | "bytesToFeatures">,
  currentEngine: WakeWordEngine | null,
  threshold: number | undefined,
  onEngine: (engine: WakeWordEngine) => void,
): Promise<WakeWordTemplateLoad> {
  const config = await services.getWakeWordConfig();
  if (!config.configured || !config.template) return { engine: currentEngine, template: null };

  const engine = currentEngine ?? services.createWakeWordEngine();
  onEngine(engine);
  const samples = (
    await Promise.all(
      config.template.samples.slice(0, MAX_ENROLLMENT_SAMPLES)
        .map((sample) => services.bytesToFeatures(sample.audio, engine).catch(() => null)),
    )
  ).filter((features): features is AudioFeatures => features !== null && features.data.length > 0);
  if (samples.length === 0) return { engine, template: null };

  return {
    engine,
    template: {
      samples,
      label: config.template.label,
      threshold: threshold ?? config.template.threshold ?? DEFAULT_WAKE_WORD_THRESHOLD,
      updatedAt: config.template.updatedAt,
      calibration: engine.calibrate?.(samples) ?? null,
    },
  };
}
