import { MessageList, type MessageListProps } from "./MessageList";

type StoryProps = {
  args: Omit<MessageListProps, "onRetry" | "onRetryMessage" | "onLoadEarlier" | "onBranchChange">;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** Callbacks are functions, which args cannot carry; the specimen logs them. */
export function List({ args, log }: StoryProps) {
  return (
    <MessageList
      {...args}
      onRetry={() => log("retry")}
      onRetryMessage={(id) => log("retry-message", id)}
      onLoadEarlier={() => log("load-earlier")}
      onBranchChange={(id) => log("branch-change", id)}
    />
  );
}
