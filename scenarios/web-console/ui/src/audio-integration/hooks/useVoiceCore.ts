import {
  useVoiceInput as useAdoptedVoiceInput,
  type VoiceInputOptions as AdoptedVoiceInputOptions,
  type VoiceCapabilityProbe,
} from "@vrooli/react-component-library/useVoiceInput/3";
import type { VoiceProviderFailure } from "@vrooli/audio-capture-browser";
import { voiceCoreServices } from "../voiceCoreServices";

// HOST DIFFERENCE: web-console additionally exposes its scenario health probe;
// capture core and ownership policy remain package-owned.
export type { VoiceCapabilityProbe };
export type { VoiceProviderFailure };

export type UseVoiceCoreOptions = Omit<AdoptedVoiceInputOptions, "services"> & {
  /** Host compatibility flag; capture lifecycle is shared and does not pre-warm. */
  lowLatencyVoice?: boolean;
};

export function useScenarioVoiceCore(opts: UseVoiceCoreOptions) {
  return useAdoptedVoiceInput({
    ...opts,
    services: voiceCoreServices,
  });
}
