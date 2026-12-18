import { Message, type MessageProps } from "./Message";

/** `onRetry` is a callback, which JSON args cannot carry: the retry affordance only exists when a handler is given. */
export function Retryable({ args }: { args: MessageProps }) {
  return <Message {...args} onRetry={() => undefined} />;
}
