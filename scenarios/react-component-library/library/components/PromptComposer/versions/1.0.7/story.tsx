import { useRef, useState } from "react";
import type { ComposerAttachment } from "@vrooli/react-component-library/ComposerAttachmentTray/1";

import { PromptComposer, type PromptComposerProps } from "./PromptComposer";

type StoryArgs = Omit<
  PromptComposerProps,
  | "onValueChange"
  | "onSend"
  | "onSent"
  | "onFiles"
  | "onStop"
  | "commands"
  | "onAttachmentRemove"
  | "onAttachmentRetry"
  | "onAttachmentCancel"
  | "onAttachmentReorder"
>;

/**
 * The composer is controlled and its send is asynchronous, so the specimen owns
 * the draft and attachments and answers `onSend` as the `transport` fixture
 * says: accepted at once, never answered (a send in flight), or rejected the
 * first time and accepted on retry.
 */
export function Composer({
  args,
  environment,
}: {
  args: StoryArgs;
  environment?: { transport?: string };
}) {
  const [value, setValue] = useState(args.value);
  const [attachments, setAttachments] = useState<ComposerAttachment[]>(args.attachments ?? []);
  const attempts = useRef(0);
  const transport = environment?.transport ?? "accepts";
  return (
    <PromptComposer
      {...args}
      value={value}
      onValueChange={setValue}
      attachments={attachments}
      onAttachmentRemove={(id) => setAttachments((rows) => rows.filter((row) => row.id !== id))}
      onSent={(sent) =>
        setAttachments((rows) => rows.filter((row) => !sent.attachmentIds.includes(row.id)))
      }
      onStop={() => Promise.resolve()}
      onSend={async () => {
        attempts.current += 1;
        if (transport === "slow") return new Promise<boolean>(() => undefined);
        return transport !== "rejects" || attempts.current > 1;
      }}
    />
  );
}
