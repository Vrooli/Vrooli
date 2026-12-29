import type { VoiceCoreServices, VoiceCoreWakeWordConfig } from "./services";
import { bytesToFeatures, DEFAULT_WAKE_WORD_THRESHOLD, MAX_ENROLLMENT_SAMPLES, type AudioFeatures, type WakeWordEngine, type WakeWordTemplate } from "./wakeword";

export interface WakeWordTemplateLoad {
  engine: WakeWordEngine | null;
  template: WakeWordTemplate | null;
}

/** The saved listener and a local recording check must use the same decoder and calibration. */
export async function prepareWakeWordTemplate(
  source: NonNullable<VoiceCoreWakeWordConfig["template"]>,
  engine: WakeWordEngine,
  decode = bytesToFeatures,
): Promise<WakeWordTemplate | null> {
  const decoded = await Promise.all(source.samples.slice(0, MAX_ENROLLMENT_SAMPLES)
    .map(sample => decode(sample.audio, engine).catch(() => null)));
  const samples = decoded.filter((f): f is AudioFeatures => !!f?.data.length);
  if (!samples.length) return null;
  return {
    samples,
    label: source.label,
    threshold: source.threshold ?? DEFAULT_WAKE_WORD_THRESHOLD,
    updatedAt: source.updatedAt,
    calibration: engine.calibrate?.(samples) ?? null,
  };
}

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
  const source = { ...config.template, threshold: threshold ?? config.template.threshold };
  return { engine, template: await prepareWakeWordTemplate(source, engine, services.bytesToFeatures) };
}
