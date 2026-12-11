import { AlertDialog, type AlertDialogProps } from "./AlertDialog";

/** Supplies the two required callbacks, which story args cannot carry. */
export function Decidable({ args }: { args: Omit<AlertDialogProps, "onConfirm" | "onCancel"> }) {
  return <AlertDialog {...args} onConfirm={() => undefined} onCancel={() => undefined} />;
}
