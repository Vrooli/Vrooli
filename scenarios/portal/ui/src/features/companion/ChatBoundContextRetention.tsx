import type { ReactNode } from "react";
import { useActiveChatAccount } from "../chat/ChatAccount";
import { ContextRetentionProvider } from "./ContextRetention";

/** Shares the exact active actor selected by ChatAccountProvider. */
export function ChatBoundContextRetention({ children }: { children: ReactNode }) {
  const account = useActiveChatAccount();
  return <ContextRetentionProvider account={account}>{children}</ContextRetentionProvider>;
}
