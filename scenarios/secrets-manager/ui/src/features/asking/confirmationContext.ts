import { createContext, useContext } from "react";
export type Confirm = (action: string) => Promise<string>;
export const Confirmation = createContext<Confirm>(async () => "");
export const useConfirmation = () => useContext(Confirmation);

export type ApprovalBinding = { operation: string; digest: string };
export type Answer = { phrase: string } | { token: string };
type ConfirmApproval = (action: string, binding?: ApprovalBinding) => Promise<Answer>;
export const Approval = createContext<ConfirmApproval>(async () => {
  throw new Error("Approval unavailable.");
});
export const useApproval = () => useContext(Approval);
