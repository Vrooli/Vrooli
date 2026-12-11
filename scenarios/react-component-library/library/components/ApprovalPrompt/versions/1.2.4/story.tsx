import { ApprovalPrompt, type ApprovalPromptProps } from "./ApprovalPrompt";

/**
 * Decisions are callbacks, which args cannot carry. A prompt left without a
 * `status` runs the decision itself: approve moves through submitting to
 * approved once this handler settles.
 */
export function Prompt({
  args,
  log,
}: {
  args: Omit<ApprovalPromptProps, "onApprove" | "onDeny" | "onRetry">;
  log: (name: string, ...eventArgs: unknown[]) => void;
}) {
  return (
    <ApprovalPrompt
      {...args}
      onApprove={async () => log("approve")}
      onDeny={async () => log("deny")}
      onRetry={async () => log("retry")}
    />
  );
}
