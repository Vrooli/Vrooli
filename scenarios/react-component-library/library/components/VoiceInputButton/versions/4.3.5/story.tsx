import { VoiceInputButton, type VoiceInputButtonProps } from "./VoiceInputButton";

/** While transcribing, the control cancels the work, which needs a cancel callback args cannot carry. */
export function Cancellable({ args }: { args: VoiceInputButtonProps }) {
  return <VoiceInputButton {...args} onCancel={() => undefined} />;
}
