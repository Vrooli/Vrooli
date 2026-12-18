import { UnsavedChangesFlow, type UnsavedChangesFlowProps } from "./UnsavedChangesFlow";

type StoryProps = {
  args: Omit<UnsavedChangesFlowProps, "onSave">;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** The save, discard and leave callbacks cannot be args; the specimen logs them. */
export function Flow({ args, log }: StoryProps) {
  return (
    <UnsavedChangesFlow
      {...args}
      onSave={() => log("save")}
      onDiscard={() => log("discard")}
      onLeave={() => log("leave")}
    />
  );
}

export function WithPrivateDraft({ args, log }: StoryProps) {
  return (
    <UnsavedChangesFlow
      {...args}
      onSave={() => log("save")}
      onDiscard={() => log("discard")}
      onLeave={() => log("leave")}
      onPreserveDraft={() => log("preserve-draft")}
    />
  );
}
